package claudepool

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	testAK = "gwak_0123456789abcdef01234567"
	testSK = "gwsk_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

func TestClientEncryptedBalance(t *testing.T) {
	newTestAEAD := func(info string) cipher.AEAD {
		key, err := hkdf.Key(sha256.New, make([]byte, 32), []byte(testAK), info, 32)
		if err != nil {
			t.Fatal(err)
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			t.Fatal(err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			t.Fatal(err)
		}
		return aead
	}
	decryptRequest := newTestAEAD("gw-open/v1/req")
	encryptResponse := newTestAEAD("gw-open/v1/resp")

	for _, tt := range []struct {
		name        string
		wrongNonce  bool
		malformed   bool
		missingPage bool
	}{
		{name: "valid"},
		{name: "wrong response nonce", wrongNonce: true},
		{name: "malformed validated value", malformed: true},
		{name: "missing node total", missingPage: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := "/open/v1/balance/query"
				expectedBody := "{}"
				if tt.missingPage {
					path = "/open/v1/nodes/query"
					expectedBody = "{\"page\":1,\"page_size\":200}"
				}
				if r.Method != http.MethodPost || r.URL.Path != path || r.Header.Get("X-Gw-Access-Key") != testAK {
					t.Error("unexpected gateway request metadata")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				now, err := strconv.ParseInt(r.Header.Get("X-Gw-Timestamp"), 10, 64)
				if err != nil || time.Since(time.Unix(now, 0)).Abs() > 5*time.Second {
					t.Error("unexpected timestamp")
				}
				nonce := r.Header.Get("X-Gw-Nonce")
				nonceBytes, err := hex.DecodeString(nonce)
				if err != nil || len(nonceBytes) != 16 {
					t.Error("unexpected nonce")
				}
				var body struct{ Payload string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("invalid request envelope: %v", err)
					return
				}
				packed, err := base64.StdEncoding.DecodeString(body.Payload)
				if err != nil || len(packed) < 12 {
					t.Error("invalid packed request")
					return
				}
				requestAAD := "GW1-REQ\nPOST\n" + path + "\n" + testAK + "\n" + r.Header.Get("X-Gw-Timestamp") + "\n" + nonce
				plain, err := decryptRequest.Open(nil, packed[:12], packed[12:], []byte(requestAAD))
				if err != nil || string(plain) != expectedBody {
					t.Errorf("request authentication failed: %v, payload %s", err, plain)
					return
				}
				data := balanceJSON
				if tt.malformed {
					data = "{}"
				}
				if tt.missingPage {
					data = "{\"items\":[]}"
				}
				if tt.wrongNonce {
					nonce = strings.Repeat("0", 32)
				}
				responseAAD := "GW1-RESP\n" + testAK + "\n" + nonce
				response := "{\"code\":\"OK\",\"data\":" + data + "}"
				iv := make([]byte, 12)
				iv[0] = 1
				payload := encryptResponse.Seal(iv, iv, []byte(response), []byte(responseAAD))
				_ = json.NewEncoder(w).Encode(map[string]string{"payload": base64.StdEncoding.EncodeToString(payload), "request_id": "diag-1"})
			}))
			defer server.Close()
			client, err := New(server.URL+"/", testAK, testSK, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			if client.http.Timeout != 12*time.Second {
				t.Errorf("gateway timeout = %s", client.http.Timeout)
			}
			if tt.missingPage {
				_, err := client.Nodes(context.Background(), 1, 200)
				wantError(t, err, "INVALID_RESPONSE", http.StatusBadGateway, "diag-1", 0)
				return
			}
			data, err := client.Balance(context.Background())
			if tt.wrongNonce || tt.malformed {
				wantError(t, err, "INVALID_RESPONSE", http.StatusBadGateway, "diag-1", 0)
				if data != nil {
					t.Error("invalid payload was returned")
				}
			} else if err != nil || string(data) != balanceJSON {
				t.Fatalf("Balance() = %s, %v", data, err)
			}
		})
	}
}

func TestClientTransportErrors(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect destination was reached")
	}))
	defer server.Close()

	for _, tt := range []struct {
		name    string
		respond http.HandlerFunc
		code    string
		status  int
		id      string
		retry   int
	}{
		{
			name: "upstream rate limit",
			respond: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "17")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]string{"code": "RATE_LIMITED", "request_id": "diag-rate", "message": testSK})
			},
			code: "RATE_LIMITED", status: http.StatusTooManyRequests, id: "diag-rate", retry: 17,
		},
		{
			name: "credential in diagnostic ID",
			respond: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "7200")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]string{"code": "SCOPE_DENIED", "request_id": testAK})
			},
			code: "SCOPE_DENIED", status: http.StatusForbidden,
		},
		{
			name: "does not follow redirect",
			respond: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, server.URL, http.StatusTemporaryRedirect)
			},
			code: "INVALID_RESPONSE", status: http.StatusBadGateway,
		},
		{
			name: "rejects plaintext success",
			respond: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "{\"code\":\"OK\",\"data\":"+balanceJSON+"}")
			},
			code: "INVALID_RESPONSE", status: http.StatusBadGateway,
		},
		{
			name: "limits response size",
			respond: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, strings.Repeat(" ", maxResponseBytes+1))
			},
			code: "INVALID_RESPONSE", status: http.StatusBadGateway,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			upstream := httptest.NewTLSServer(tt.respond)
			defer upstream.Close()
			client, err := New(upstream.URL, testAK, testSK, upstream.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Balance(context.Background())
			wantError(t, err, tt.code, tt.status, tt.id, tt.retry)
		})
	}
}

func wantError(t *testing.T, err error, code string, status int, id string, retry int) {
	t.Helper()
	failure, ok := err.(*Error)
	if !ok || failure.Code != code || failure.Status != status || failure.RequestID != id || failure.RetryAfter != retry {
		t.Fatalf("unexpected gateway error: %#v", err)
	}
	if failure.Message == "" || strings.Contains(failure.Message, testAK) || strings.Contains(failure.Message, testSK) {
		t.Fatal("gateway error message is missing or includes credentials")
	}
}
