package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claudepool"
)

const (
	SettingKeyClaudePoolSettings = "claude_pool_settings"
	claudePoolDefaultURL         = "https://op.privapi.cc"
	claudePoolDefaultTTL         = 30
	claudePoolMaxTTL             = 300
	claudePoolRefreshTimeout     = 25 * time.Second
	claudePoolMode               = "live"
)

type claudePoolSettings struct {
	Enabled            bool   `json:"enabled"`
	APIURL             string `json:"api_url"`
	AccessKey          string `json:"access_key"`
	SecretKeyEncrypted string `json:"secret_key_encrypted"`
	CacheTTLSeconds    int    `json:"cache_ttl_seconds"`
}

type ClaudePoolSettingsInput struct {
	Enabled         bool   `json:"enabled"`
	APIURL          string `json:"api_url"`
	AccessKey       string `json:"access_key"`
	SecretKey       string `json:"secret_key"`
	ClearSecretKey  bool   `json:"clear_secret_key"`
	CacheTTLSeconds *int   `json:"cache_ttl_seconds"`
}

type ClaudePoolSettingsView struct {
	Enabled             bool   `json:"enabled"`
	APIURL              string `json:"api_url"`
	AccessKey           string `json:"access_key"`
	SecretKeyConfigured bool   `json:"secret_key_configured"`
	SecretKeyMasked     string `json:"secret_key_masked"`
	CacheTTLSeconds     int    `json:"cache_ttl_seconds"`
}

type ClaudePoolCheckResult struct {
	Scope      string `json:"scope"`
	OK         bool   `json:"ok"`
	DurationMS int64  `json:"duration_ms"`
	NodeCount  *int   `json:"node_count,omitempty"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

type ClaudePoolQueryResponse struct {
	Data json.RawMessage `json:"data"`
	Meta ClaudePoolMeta  `json:"meta"`
}

type claudePoolRuntime struct {
	encoded  string
	enabled  bool
	provider claudepool.Provider
	cache    *poolCache
}

type ClaudePoolService struct {
	repo        SettingRepository
	encryptor   SecretEncryptor
	newProvider func(apiURL, accessKey, secretKey string) (claudepool.Provider, error)
	mu          sync.RWMutex
	runtime     *claudePoolRuntime
}

func NewClaudePoolService(repo SettingRepository, encryptor SecretEncryptor) *ClaudePoolService {
	return &ClaudePoolService{
		repo:      repo,
		encryptor: encryptor,
		newProvider: func(apiURL, accessKey, secretKey string) (claudepool.Provider, error) {
			return claudepool.New(apiURL, accessKey, secretKey, nil)
		},
	}
}

func (s *ClaudePoolService) readSettings(ctx context.Context) (string, bool, error) {
	raw, err := s.repo.GetValue(ctx, SettingKeyClaudePoolSettings)
	if errors.Is(err, ErrSettingNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Claude Pool settings are unavailable.", http.StatusServiceUnavailable)
	}
	return raw, true, nil
}

func parseClaudePoolSettings(raw string) (claudePoolSettings, error) {
	cfg := claudePoolSettings{APIURL: claudePoolDefaultURL, CacheTTLSeconds: claudePoolDefaultTTL}
	if raw != "" && json.Unmarshal([]byte(raw), &cfg) != nil {
		return cfg, claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Claude Pool settings are unavailable.", http.StatusServiceUnavailable)
	}
	return cfg, nil
}

func (cfg claudePoolSettings) view() ClaudePoolSettingsView {
	configured := cfg.SecretKeyEncrypted != ""
	mask := ""
	if configured {
		mask = "********"
	}
	return ClaudePoolSettingsView{
		Enabled: cfg.Enabled, APIURL: cfg.APIURL, AccessKey: cfg.AccessKey,
		SecretKeyConfigured: configured, SecretKeyMasked: mask, CacheTTLSeconds: cfg.CacheTTLSeconds,
	}
}

func (s *ClaudePoolService) GetSettings(ctx context.Context) (ClaudePoolSettingsView, error) {
	raw, _, err := s.readSettings(ctx)
	if err != nil {
		return ClaudePoolSettingsView{}, err
	}
	cfg, err := parseClaudePoolSettings(raw)
	if err != nil {
		return ClaudePoolSettingsView{}, err
	}
	return cfg.view(), nil
}

// normalizeAndValidate accepts settings that may be saved before enabling the integration.
func (cfg *claudePoolSettings) normalizeAndValidate() error {
	origin, err := claudepool.NormalizeOrigin(cfg.APIURL)
	if err != nil {
		return claudepool.Failure("CLAUDE_POOL_INVALID_SETTINGS", "API URL must be an HTTPS origin.", http.StatusBadRequest)
	}
	cfg.APIURL = origin
	if cfg.AccessKey != "" && claudepool.ValidateAccessKey(cfg.AccessKey) != nil {
		return claudepool.Failure("CLAUDE_POOL_INVALID_SETTINGS", "Access Key has an invalid format.", http.StatusBadRequest)
	}
	if cfg.CacheTTLSeconds < claudePoolDefaultTTL || cfg.CacheTTLSeconds > claudePoolMaxTTL {
		return claudepool.Failure("CLAUDE_POOL_INVALID_SETTINGS", "Cache TTL must be between 30 and 300 seconds.", http.StatusBadRequest)
	}
	return nil
}

func (s *ClaudePoolService) buildRuntime(raw string, cfg claudePoolSettings) *claudePoolRuntime {
	runtime := &claudePoolRuntime{encoded: raw, enabled: cfg.Enabled}
	if cfg.normalizeAndValidate() != nil || cfg.AccessKey == "" || cfg.SecretKeyEncrypted == "" {
		return runtime
	}
	secret, err := s.encryptor.Decrypt(cfg.SecretKeyEncrypted)
	if err != nil || claudepool.ValidateSecretKey(secret) != nil {
		return runtime
	}
	provider, err := s.newProvider(cfg.APIURL, cfg.AccessKey, secret)
	if err == nil {
		runtime.provider = provider
		runtime.cache = &poolCache{
			provider: provider,
			ttl:      time.Duration(cfg.CacheTTLSeconds) * time.Second,
		}
	}
	return runtime
}

func (s *ClaudePoolService) UpdateSettings(ctx context.Context, input ClaudePoolSettingsInput) (ClaudePoolSettingsView, error) {
	cfg := claudePoolSettings{
		Enabled: input.Enabled, APIURL: strings.TrimSpace(input.APIURL),
		AccessKey: strings.TrimSpace(input.AccessKey), CacheTTLSeconds: claudePoolDefaultTTL,
	}
	input.SecretKey = strings.TrimSpace(input.SecretKey)
	if !cfg.Enabled && cfg.APIURL == "" {
		cfg.APIURL = claudePoolDefaultURL
	}
	if input.CacheTTLSeconds != nil {
		cfg.CacheTTLSeconds = *input.CacheTTLSeconds
	}
	if err := cfg.normalizeAndValidate(); err != nil {
		return ClaudePoolSettingsView{}, err
	}
	if input.SecretKey != "" && (input.ClearSecretKey || claudepool.ValidateSecretKey(input.SecretKey) != nil) {
		return ClaudePoolSettingsView{}, claudepool.Failure("CLAUDE_POOL_INVALID_SETTINGS", "Provide a valid Secret Key or clear the saved key.", http.StatusBadRequest)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if input.SecretKey != "" {
		encrypted, err := s.encryptor.Encrypt(input.SecretKey)
		if err != nil || encrypted == "" {
			return ClaudePoolSettingsView{}, claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Could not encrypt the Secret Key.", http.StatusServiceUnavailable)
		}
		cfg.SecretKeyEncrypted = encrypted
	}
	if input.SecretKey != "" || input.ClearSecretKey {
		view, _, err := s.saveSettings(cfg, func(value string) (bool, error) {
			err := s.repo.Set(ctx, SettingKeyClaudePoolSettings, value)
			return err == nil, err
		})
		return view, err
	}
	return s.saveRetainingSecret(ctx, cfg)
}

func (s *ClaudePoolService) saveRetainingSecret(ctx context.Context, cfg claudePoolSettings) (ClaudePoolSettingsView, error) {
	writer, ok := s.repo.(interface {
		CompareAndSwapClaudePoolSettings(context.Context, *string, string) (bool, error)
	})
	if !ok {
		return ClaudePoolSettingsView{}, claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Could not save Claude Pool settings.", http.StatusServiceUnavailable)
	}
	for range 3 {
		raw, found, err := s.readSettings(ctx)
		if err != nil {
			return ClaudePoolSettingsView{}, err
		}
		previous, err := parseClaudePoolSettings(raw)
		if err != nil {
			return ClaudePoolSettingsView{}, err
		}
		cfg.SecretKeyEncrypted = previous.SecretKeyEncrypted
		var expected *string
		if found {
			expected = &raw
		}
		view, saved, err := s.saveSettings(cfg, func(value string) (bool, error) {
			return writer.CompareAndSwapClaudePoolSettings(ctx, expected, value)
		})
		if err != nil || saved {
			return view, err
		}
	}
	return ClaudePoolSettingsView{}, claudepool.Failure("CLAUDE_POOL_SETTINGS_CONFLICT", "Claude Pool settings changed concurrently. Please retry.", http.StatusConflict)
}

func (s *ClaudePoolService) saveSettings(cfg claudePoolSettings, store func(string) (bool, error)) (ClaudePoolSettingsView, bool, error) {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return ClaudePoolSettingsView{}, false, claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Could not encode Claude Pool settings.", http.StatusInternalServerError)
	}
	raw := string(encoded)
	runtime := s.buildRuntime(raw, cfg)
	if cfg.Enabled && runtime.provider == nil {
		return ClaudePoolSettingsView{}, false, claudepool.Failure("CLAUDE_POOL_INVALID_SETTINGS", "Valid gateway credentials are required to enable Claude Pool.", http.StatusBadRequest)
	}
	saved, err := store(raw)
	if err != nil {
		return ClaudePoolSettingsView{}, false, claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Could not save Claude Pool settings.", http.StatusServiceUnavailable)
	}
	if saved {
		s.runtime = runtime
	}
	return cfg.view(), saved, nil
}

func (s *ClaudePoolService) currentRuntime(ctx context.Context) (*claudePoolRuntime, error) {
	// Check the stored value so updates made on other instances take effect on
	// the next request. Reuse the derived keys and cache while it is unchanged.
	s.mu.RLock()
	raw, _, err := s.readSettings(ctx)
	runtime := s.runtime
	s.mu.RUnlock()
	if err != nil || (runtime != nil && runtime.encoded == raw) {
		return runtime, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// A local writer may have committed since the read lock was released.
	raw, _, err = s.readSettings(ctx)
	if err != nil {
		return nil, err
	}
	if s.runtime != nil && s.runtime.encoded == raw {
		return s.runtime, nil
	}
	cfg, err := parseClaudePoolSettings(raw)
	if err != nil {
		return nil, err
	}
	s.runtime = s.buildRuntime(raw, cfg)
	return s.runtime, nil
}

func (s *ClaudePoolService) enabledRuntime(ctx context.Context) (*claudePoolRuntime, error) {
	runtime, err := s.currentRuntime(ctx)
	if err != nil {
		return nil, err
	}
	if !runtime.enabled {
		return nil, claudepool.Failure("CLAUDE_POOL_DISABLED", "Claude Pool is disabled.", http.StatusServiceUnavailable)
	}
	if runtime.provider == nil {
		return nil, claudePoolNotConfigured()
	}
	return runtime, nil
}

func claudePoolNotConfigured() *claudepool.Error {
	return claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Claude Pool gateway credentials are unavailable.", http.StatusServiceUnavailable)
}

func (s *ClaudePoolService) AccessStatus(ctx context.Context) error {
	_, err := s.enabledRuntime(ctx)
	return err
}

func (s *ClaudePoolService) Pool(ctx context.Context, includeBalance bool) (ClaudePoolResponse, error) {
	runtime, err := s.enabledRuntime(ctx)
	if err != nil {
		return ClaudePoolResponse{}, err
	}
	return runtime.cache.get(ctx, includeBalance)
}

func (s *ClaudePoolService) QueryRequests(ctx context.Context, query claudepool.LogQuery) (ClaudePoolQueryResponse, error) {
	runtime, err := s.enabledRuntime(ctx)
	if err != nil {
		return ClaudePoolQueryResponse{}, err
	}
	data, err := runtime.provider.Logs(ctx, query)
	return claudePoolQueryResult(data, err)
}

func (s *ClaudePoolService) QueryBans(ctx context.Context, sessionID string) (ClaudePoolQueryResponse, error) {
	runtime, err := s.enabledRuntime(ctx)
	if err != nil {
		return ClaudePoolQueryResponse{}, err
	}
	data, err := runtime.provider.Bans(ctx, sessionID)
	return claudePoolQueryResult(data, err)
}

func claudePoolQueryResult(data json.RawMessage, err error) (ClaudePoolQueryResponse, error) {
	if err != nil {
		return ClaudePoolQueryResponse{}, err
	}
	return ClaudePoolQueryResponse{Data: data, Meta: ClaudePoolMeta{
		FetchedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Mode:      claudePoolMode,
	}}, nil
}

// Check uses saved credentials even when the feature is disabled so an admin
// can verify the connection before granting users access.
func (s *ClaudePoolService) Check(ctx context.Context, scope string) (ClaudePoolCheckResult, error) {
	if scope != "balance" && scope != "nodes" {
		return ClaudePoolCheckResult{}, claudepool.Failure("INVALID_PARAMS", "Scope must be balance or nodes.", http.StatusBadRequest)
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, claudePoolRefreshTimeout)
	defer cancel()

	result := ClaudePoolCheckResult{Scope: scope}
	runtime, err := s.currentRuntime(ctx)
	if err == nil && runtime.provider == nil {
		err = claudePoolNotConfigured()
	}
	if err == nil {
		if scope == "balance" {
			_, err = runtime.provider.Balance(ctx)
		} else {
			nodes, nodeErr := allClaudePoolNodes(ctx, runtime.provider)
			err = nodeErr
			if err == nil {
				count := len(nodes)
				result.NodeCount = &count
			}
		}
	}

	result.DurationMS = time.Since(start).Milliseconds()
	result.OK = err == nil
	if err != nil {
		detail := claudePoolErrorDetail(err)
		result.Code = detail.Code
		result.Message = detail.Message
		result.RequestID = detail.RequestID
		result.RetryAfter = detail.RetryAfter
	}
	return result, nil
}

func claudePoolErrorDetail(err error) *claudepool.Error {
	var detail *claudepool.Error
	if errors.As(err, &detail) && detail != nil {
		return detail
	}
	return claudepool.Failure("SERVICE_UNAVAILABLE", "Claude Pool query failed. Please try again.", http.StatusServiceUnavailable)
}
