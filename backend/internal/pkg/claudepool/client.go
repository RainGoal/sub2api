package claudepool

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 6 << 20

type Client struct {
	baseURL string
	ak      string
	reqAEAD cipher.AEAD
	resAEAD cipher.AEAD
	http    *http.Client
}

// New derives direction-specific AEAD keys from the supplied credentials.
func New(baseURL, ak, sk string, injected *http.Client) (*Client, error) {
	origin, err := NormalizeOrigin(baseURL)
	if err != nil {
		return nil, err
	}
	if err := ValidateAccessKey(ak); err != nil {
		return nil, err
	}
	secret, err := decodeSecretKey(sk)
	if err != nil {
		return nil, err
	}
	defer clear(secret)

	reqAEAD, err := deriveAEAD(secret, ak, "gw-open/v1/req")
	if err != nil {
		return nil, err
	}
	resAEAD, err := deriveAEAD(secret, ak, "gw-open/v1/resp")
	if err != nil {
		return nil, err
	}
	hc := &http.Client{}
	if injected != nil {
		*hc = *injected
	}
	hc.Timeout = 12 * time.Second
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{baseURL: origin, ak: ak, reqAEAD: reqAEAD, resAEAD: resAEAD, http: hc}, nil
}

func deriveAEAD(secret []byte, ak, info string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, secret, []byte(ak), info, 32)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return newAEAD(key)
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (c *Client) Balance(ctx context.Context) (json.RawMessage, error) {
	data, requestID, err := c.call(ctx, "/open/v1/balance/query", struct{}{})
	if err != nil {
		return nil, err
	}
	if err := ValidateBalance(data); err != nil {
		return nil, responseError(err, requestID)
	}
	return data, nil
}

func (c *Client) Nodes(ctx context.Context, page, size int) (NodePage, error) {
	data, requestID, err := c.call(ctx, "/open/v1/nodes/query", struct {
		Page     int `json:"page"`
		PageSize int `json:"page_size"`
	}{page, size})
	if err != nil {
		return NodePage{}, err
	}
	var result struct {
		Total *int              `json:"total"`
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &result); err != nil || result.Total == nil || *result.Total < 0 || result.Items == nil {
		return NodePage{}, responseError(invalidData(), requestID)
	}
	for _, node := range result.Items {
		if err := ValidateNode(node); err != nil {
			return NodePage{}, responseError(err, requestID)
		}
	}
	return NodePage{Total: *result.Total, Items: result.Items}, nil
}

func (c *Client) Logs(ctx context.Context, query LogQuery) (json.RawMessage, error) {
	if err := ValidateLogQuery(&query); err != nil {
		return nil, err
	}
	data, requestID, err := c.call(ctx, "/open/v1/logs/query", query)
	if err != nil {
		return nil, err
	}
	if err := ValidateLogs(data); err != nil {
		return nil, responseError(err, requestID)
	}
	return data, nil
}

func (c *Client) Bans(ctx context.Context, session string) (json.RawMessage, error) {
	if err := ValidateBanSession(session); err != nil {
		return nil, err
	}
	data, requestID, err := c.call(ctx, "/open/v1/bans/query", struct {
		Session string `json:"session_id"`
	}{session})
	if err != nil {
		return nil, err
	}
	if err := ValidateBans(data, session); err != nil {
		return nil, responseError(err, requestID)
	}
	return data, nil
}

// responseError attaches the gateway's diagnostic ID to a local validation error.
func responseError(err error, requestID string) error {
	if failure, ok := err.(*Error); ok {
		result := *failure
		result.RequestID = requestID
		return &result
	}
	return err
}

func (c *Client) call(ctx context.Context, path string, params any) (json.RawMessage, string, error) {
	plain, err := json.Marshal(params)
	if err != nil {
		return nil, "", Failure("INVALID_PARAMS", "查询参数无效。", http.StatusBadRequest)
	}
	nonceBytes := make([]byte, 16)
	iv := make([]byte, c.reqAEAD.NonceSize())
	if _, err = rand.Read(nonceBytes); err != nil {
		return nil, "", Failure("INTERNAL_ERROR", "暂时无法创建查询。", 500)
	}
	if _, err = rand.Read(iv); err != nil {
		return nil, "", Failure("INTERNAL_ERROR", "暂时无法创建查询。", 500)
	}
	nonce := hex.EncodeToString(nonceBytes)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	aad := strings.Join([]string{"GW1-REQ", "POST", path, c.ak, timestamp, nonce}, "\n")
	sealed := c.reqAEAD.Seal(iv, iv, plain, []byte(aad))
	body, _ := json.Marshal(struct {
		Payload string `json:"payload"`
	}{base64.StdEncoding.EncodeToString(sealed)})
	if len(body) > 32<<10 {
		return nil, "", Failure("INVALID_PARAMS", "查询参数过长。", 400)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, "", Failure("SERVICE_UNAVAILABLE", "服务暂时不可用。", 502)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gw-Access-Key", c.ak)
	req.Header.Set("X-Gw-Timestamp", timestamp)
	req.Header.Set("X-Gw-Nonce", nonce)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", Failure("SERVICE_UNAVAILABLE", "暂时无法连接号池服务，请稍后重试。", 502)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes {
		return nil, "", Failure("INVALID_RESPONSE", "服务响应不完整或超过大小限制。", 502)
	}
	var envelope struct {
		Payload   *string `json:"payload"`
		Code      string  `json:"code"`
		RequestID string  `json:"request_id"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return nil, "", Failure("INVALID_RESPONSE", "服务返回了无法识别的响应。", 502)
	}
	requestID := safeRequestID(envelope.RequestID)
	var result struct {
		Code string          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if envelope.Payload != nil {
		packed, err := base64.StdEncoding.DecodeString(*envelope.Payload)
		if err != nil || len(packed) < c.resAEAD.NonceSize()+c.resAEAD.Overhead() {
			return nil, "", responseError(Failure("INVALID_RESPONSE", "服务响应校验失败。", 502), requestID)
		}
		respAAD := []byte("GW1-RESP\n" + c.ak + "\n" + nonce)
		decoded, err := c.resAEAD.Open(nil, packed[:c.resAEAD.NonceSize()], packed[c.resAEAD.NonceSize():], respAAD)
		if err != nil {
			return nil, "", responseError(Failure("INVALID_RESPONSE", "服务响应校验失败。", 502), requestID)
		}
		if err = json.Unmarshal(decoded, &result); err != nil {
			return nil, "", responseError(Failure("INVALID_RESPONSE", "服务返回了无法识别的数据。", 502), requestID)
		}
	} else {
		result.Code = envelope.Code
	}
	if result.Code != "OK" || resp.StatusCode != http.StatusOK {
		return nil, "", mappedError(result.Code, requestID, resp.Header.Get("Retry-After"))
	}
	if envelope.Payload == nil || len(result.Data) == 0 || bytes.Equal(result.Data, []byte("null")) || result.Data[0] != '{' {
		return nil, "", responseError(Failure("INVALID_RESPONSE", "服务返回了空数据。", 502), requestID)
	}
	return result.Data, requestID, nil
}

func safeRequestID(value string) string {
	if len(value) > 128 || strings.Contains(value, "gwak_") || strings.Contains(value, "gwsk_") {
		return ""
	}
	for _, r := range value {
		if r < ' ' || r > 126 {
			return ""
		}
	}
	return value
}

func mappedError(code, requestID, retry string) *Error {
	messages := map[string]string{
		"INVALID_REQUEST": "服务请求格式有误，请联系管理员。", "TIMESTAMP_EXPIRED": "服务时间校验失败，请管理员检查服务器时间。",
		"INVALID_ACCESS_KEY": "号池访问凭证不可用，请联系管理员。", "AUTH_FAILED": "号池认证失败，请联系管理员检查凭证。",
		"NONCE_REPLAYED": "查询校验未通过，请重新查询。", "IP_NOT_ALLOWED": "当前服务器地址尚未获得访问许可。",
		"RATE_LIMITED": "查询过于频繁，请稍后重试。", "NOT_FOUND": "服务接口不存在。", "SCOPE_DENIED": "当前凭证没有此功能的访问权限。",
		"INVALID_PARAMS": "查询参数无效，请检查后重试。", "SESSION_NOT_FOUND": "未找到可查询的会话记录。", "UNAVAILABLE": "号池服务暂时不可用，请稍后重试。",
	}
	message, ok := messages[code]
	if !ok {
		return &Error{Code: "INVALID_RESPONSE", Message: "服务返回了无法识别的状态。", RequestID: requestID, Status: http.StatusBadGateway}
	}
	status := http.StatusBadGateway
	switch code {
	case "SCOPE_DENIED", "IP_NOT_ALLOWED":
		status = 403
	case "INVALID_PARAMS":
		status = 400
	case "SESSION_NOT_FOUND":
		status = 404
	case "RATE_LIMITED":
		status = 429
	case "UNAVAILABLE":
		status = 503
	}
	retryAfter, _ := strconv.Atoi(retry)
	if retryAfter < 0 || retryAfter > 3600 {
		retryAfter = 0
	}
	return &Error{Code: code, Message: message, RequestID: requestID, RetryAfter: retryAfter, Status: status}
}
