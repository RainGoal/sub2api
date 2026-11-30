package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claudepool"
	"github.com/stretchr/testify/require"
)

const (
	testClaudePoolAK = "gwak_0123456789ABCDEF01234567"
	testClaudePoolSK = "gwsk_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

type claudePoolSettingsRepoStub struct {
	SettingRepository
	mu            sync.Mutex
	value         string
	setErr        error
	beforeCompare func()
}

func (r *claudePoolSettingsRepoStub) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key != SettingKeyClaudePoolSettings || r.value == "" {
		return "", ErrSettingNotFound
	}
	return r.value, nil
}

func (r *claudePoolSettingsRepoStub) Set(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key != SettingKeyClaudePoolSettings {
		return errors.New("unexpected setting key")
	}
	if r.setErr != nil {
		return r.setErr
	}
	r.value = value
	return nil
}

func (r *claudePoolSettingsRepoStub) CompareAndSwapClaudePoolSettings(_ context.Context, expected *string, value string) (bool, error) {
	r.mu.Lock()
	beforeCompare := r.beforeCompare
	r.beforeCompare = nil
	r.mu.Unlock()
	if beforeCompare != nil {
		beforeCompare()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.setErr != nil {
		return false, r.setErr
	}
	if (expected == nil && r.value != "") || (expected != nil && *expected != r.value) {
		return false, nil
	}
	r.value = value
	return true, nil
}

type claudePoolTestCipher struct{ cipher.AEAD }

func (c claudePoolTestCipher) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, c.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(c.Seal(nonce, nonce, []byte(plaintext), nil)), nil
}

func (c claudePoolTestCipher) Decrypt(ciphertext string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	nonceSize := c.NonceSize()
	if len(b) < nonceSize {
		return "", errors.New("ciphertext is missing its nonce")
	}
	plain, err := c.Open(nil, b[:nonceSize], b[nonceSize:], nil)
	return string(plain), err
}

func newClaudePoolTestCipher(t *testing.T) claudePoolTestCipher {
	t.Helper()
	block, err := aes.NewCipher(make([]byte, 32))
	require.NoError(t, err)
	aead, err := cipher.NewGCM(block)
	require.NoError(t, err)
	return claudePoolTestCipher{aead}
}

func testClaudePoolInput(enabled bool) ClaudePoolSettingsInput {
	return ClaudePoolSettingsInput{
		Enabled: enabled, APIURL: claudePoolDefaultURL, AccessKey: testClaudePoolAK,
		SecretKey: testClaudePoolSK,
	}
}

func testClaudePoolTTL(value int) *int { return &value }

func TestClaudePoolSettingsRoundTrip(t *testing.T) {
	ctx := t.Context()
	repo := &claudePoolSettingsRepoStub{}
	encryptor := newClaudePoolTestCipher(t)
	svc := NewClaudePoolService(repo, encryptor)
	peer := NewClaudePoolService(repo, encryptor)

	defaults, err := svc.GetSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, ClaudePoolSettingsView{APIURL: claudePoolDefaultURL, CacheTTLSeconds: 30}, defaults)
	require.Equal(t, "CLAUDE_POOL_DISABLED", claudePoolErrorDetail(peer.AccessStatus(ctx)).Code)

	input := testClaudePoolInput(true)
	input.APIURL = " \thttps://op.privapi.cc/\r\n"
	input.AccessKey = " " + testClaudePoolAK + "\t"
	input.SecretKey = "\t" + testClaudePoolSK + "\r\n"
	view, err := svc.UpdateSettings(ctx, input)
	require.NoError(t, err)
	require.Equal(t, claudePoolDefaultURL, view.APIURL)
	require.Equal(t, testClaudePoolAK, view.AccessKey)
	require.True(t, view.SecretKeyConfigured)
	require.Equal(t, "********", view.SecretKeyMasked)
	raw, err := repo.GetValue(ctx, SettingKeyClaudePoolSettings)
	require.NoError(t, err)
	require.NotContains(t, raw, testClaudePoolSK)
	var stored claudePoolSettings
	require.NoError(t, json.Unmarshal([]byte(raw), &stored))
	require.Equal(t, claudePoolDefaultURL, stored.APIURL)
	require.Equal(t, testClaudePoolAK, stored.AccessKey)
	decrypted, err := encryptor.Decrypt(stored.SecretKeyEncrypted)
	require.NoError(t, err)
	require.Equal(t, testClaudePoolSK, decrypted)
	serializedView, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(serializedView), stored.SecretKeyEncrypted)
	require.NotContains(t, string(serializedView), testClaudePoolSK)
	require.NoError(t, peer.AccessStatus(ctx))

	input.SecretKey = " \t\r\n"
	input.CacheTTLSeconds = testClaudePoolTTL(75)
	previousRuntime, err := svc.currentRuntime(ctx)
	require.NoError(t, err)
	view, err = svc.UpdateSettings(ctx, input)
	require.NoError(t, err)
	require.True(t, view.SecretKeyConfigured)
	require.Equal(t, 75, view.CacheTTLSeconds)
	nextRuntime, err := svc.currentRuntime(ctx)
	require.NoError(t, err)
	require.NotSame(t, previousRuntime.cache, nextRuntime.cache)
	raw, err = repo.GetValue(ctx, SettingKeyClaudePoolSettings)
	require.NoError(t, err)
	retained, err := parseClaudePoolSettings(raw)
	require.NoError(t, err)
	require.Equal(t, stored.SecretKeyEncrypted, retained.SecretKeyEncrypted)

	input.ClearSecretKey = true
	_, err = svc.UpdateSettings(ctx, input)
	require.Equal(t, "CLAUDE_POOL_INVALID_SETTINGS", claudePoolErrorDetail(err).Code)
	require.NoError(t, svc.AccessStatus(ctx))
	input.Enabled = false
	view, err = svc.UpdateSettings(ctx, input)
	require.NoError(t, err)
	require.False(t, view.SecretKeyConfigured)
	require.Empty(t, view.SecretKeyMasked)
	require.Equal(t, "CLAUDE_POOL_DISABLED", claudePoolErrorDetail(peer.AccessStatus(ctx)).Code)
}

func TestClaudePoolSettingsValidationAndWriteFailure(t *testing.T) {
	ctx := t.Context()
	repo := &claudePoolSettingsRepoStub{}
	svc := NewClaudePoolService(repo, newClaudePoolTestCipher(t))
	valid := testClaudePoolInput(true)
	for _, invalid := range []ClaudePoolSettingsInput{
		{Enabled: true, APIURL: claudePoolDefaultURL},
		{Enabled: false, APIURL: "http://example.test"},
		{Enabled: false, APIURL: "https://example.test/open"},
		{Enabled: false, APIURL: "https://example.test//"},
		{Enabled: false, APIURL: "https://example.test?"},
		{Enabled: false, APIURL: "https://example.test", AccessKey: "invalid"},
		{Enabled: false, APIURL: "https://example.test", SecretKey: "invalid"},
		{Enabled: false, APIURL: "https://example.test", CacheTTLSeconds: testClaudePoolTTL(0)},
		{Enabled: false, APIURL: "https://example.test", CacheTTLSeconds: testClaudePoolTTL(29)},
		{Enabled: false, APIURL: "https://example.test", CacheTTLSeconds: testClaudePoolTTL(301)},
	} {
		_, err := svc.UpdateSettings(ctx, invalid)
		require.Equal(t, http.StatusBadRequest, claudePoolErrorDetail(err).Status)
	}
	_, err := svc.UpdateSettings(ctx, valid)
	require.NoError(t, err)
	before, err := svc.currentRuntime(ctx)
	require.NoError(t, err)
	repo.setErr = errors.New(testClaudePoolSK)
	_, err = svc.UpdateSettings(ctx, ClaudePoolSettingsInput{ClearSecretKey: true})
	require.Error(t, err)
	require.NotContains(t, err.Error(), testClaudePoolSK)
	after, err := svc.currentRuntime(ctx)
	require.NoError(t, err)
	require.Same(t, before, after)

	repo.setErr = nil
	require.NoError(t, repo.Set(ctx, SettingKeyClaudePoolSettings, `{"enabled":true,"access_key":"`+testClaudePoolAK+`","secret_key_encrypted":"invalid"}`))
	require.Equal(t, "CLAUDE_POOL_UNAVAILABLE", claudePoolErrorDetail(svc.AccessStatus(ctx)).Code)
}

func TestClaudePoolBlankSecretRetainsConcurrentRotation(t *testing.T) {
	ctx := t.Context()
	repo := &claudePoolSettingsRepoStub{}
	encryptor := newClaudePoolTestCipher(t)
	svc := NewClaudePoolService(repo, encryptor)
	peer := NewClaudePoolService(repo, encryptor)

	view, err := svc.UpdateSettings(ctx, ClaudePoolSettingsInput{})
	require.NoError(t, err)
	require.Equal(t, 30, view.CacheTTLSeconds)
	require.False(t, view.SecretKeyConfigured)
	input := testClaudePoolInput(true)
	_, err = svc.UpdateSettings(ctx, input)
	require.NoError(t, err)

	rotatedBytes := [32]byte{1}
	rotatedSecret := "gwsk_" + base64.RawURLEncoding.EncodeToString(rotatedBytes[:])
	repo.beforeCompare = func() {
		rotation := testClaudePoolInput(true)
		rotation.SecretKey = rotatedSecret
		_, err := peer.UpdateSettings(ctx, rotation)
		require.NoError(t, err)
	}
	input.SecretKey = ""
	input.CacheTTLSeconds = testClaudePoolTTL(40)
	_, err = svc.UpdateSettings(ctx, input)
	require.NoError(t, err)
	raw, err := repo.GetValue(ctx, SettingKeyClaudePoolSettings)
	require.NoError(t, err)
	stored, err := parseClaudePoolSettings(raw)
	require.NoError(t, err)
	require.Equal(t, 40, stored.CacheTTLSeconds)
	secret, err := encryptor.Decrypt(stored.SecretKeyEncrypted)
	require.NoError(t, err)
	require.Equal(t, rotatedSecret, secret)
}

func TestClaudePoolChecksUseSavedCredentialsWhileDisabled(t *testing.T) {
	ctx := t.Context()
	svc := NewClaudePoolService(&claudePoolSettingsRepoStub{}, newClaudePoolTestCipher(t))
	stub := &claudePoolProviderStub{
		nodes: func(context.Context, int, int) (claudepool.NodePage, error) {
			return claudepool.NodePage{Items: []json.RawMessage{}}, nil
		},
		balance: func(context.Context) (json.RawMessage, error) {
			return nil, &claudepool.Error{
				Code: "RATE_LIMITED", Message: "Rate limited.", RequestID: "check-123", RetryAfter: 9, Status: http.StatusTooManyRequests,
			}
		},
	}
	svc.newProvider = func(_, _, _ string) (claudepool.Provider, error) { return stub, nil }
	_, err := svc.UpdateSettings(ctx, testClaudePoolInput(false))
	require.NoError(t, err)
	require.Equal(t, "CLAUDE_POOL_DISABLED", claudePoolErrorDetail(svc.AccessStatus(ctx)).Code)
	nodes, err := svc.Check(ctx, "nodes")
	require.NoError(t, err)
	require.True(t, nodes.OK)
	require.NotNil(t, nodes.NodeCount)
	require.Zero(t, *nodes.NodeCount)
	balance, err := svc.Check(ctx, "balance")
	require.NoError(t, err)
	require.False(t, balance.OK)
	require.Equal(t, "RATE_LIMITED", balance.Code)
	require.Equal(t, "check-123", balance.RequestID)
	require.Equal(t, 9, balance.RetryAfter)
	_, err = svc.Check(ctx, "unknown")
	require.Equal(t, http.StatusBadRequest, claudePoolErrorDetail(err).Status)
}
