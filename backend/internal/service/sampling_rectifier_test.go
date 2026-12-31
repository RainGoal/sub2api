package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSamplingRectifierMatchAndCacheInvalidation(t *testing.T) {
	s := NewSettingService(&openAIFastPolicyRepoStub{}, nil)
	const original = `{"model":"claude-opus-5-6","temperature":0,"top_p":0.7,"top_k":30,"metadata":{"temperature":0.1},"messages":[]}`
	body := []byte(original)
	settings := &RectifierSettings{Enabled: true, SamplingEnabled: true, SamplingRules: []SamplingRule{
		{Model: "claude-opus-*", GroupIDs: []int64{1, 2}, Remove: []string{"temperature", "top_k"}},
		{Model: "claude-opus-5-6", GroupIDs: []int64{2}, Remove: []string{"temperature", "top_p"}},
	}}
	check := func(group int64, want string) {
		t.Helper()
		_, got, err := s.RectifySampling(t.Context(), group, body)
		require.NoError(t, err)
		require.Equal(t, want, string(got))
		require.Equal(t, original, string(body))
	}
	check(1, original)
	require.NoError(t, s.SetRectifierSettings(t.Context(), settings))
	check(1, `{"model":"claude-opus-5-6","top_p":0.7,"metadata":{"temperature":0.1},"messages":[]}`)
	check(2, `{"model":"claude-opus-5-6","metadata":{"temperature":0.1},"messages":[]}`)
	check(3, original)
	check(0, original)
	ctx, release := httputil.WithRequestBodyMemoryBudget(t.Context(), httputil.NewBodyMemoryBudget(1))
	defer release()
	_, _, err := s.RectifySampling(ctx, 1, body)
	require.ErrorIs(t, err, httputil.ErrRequestBodyMemoryBudget)
	settings.Enabled = false
	require.NoError(t, s.SetRectifierSettings(t.Context(), settings))
	check(1, original)
	settings.Enabled, settings.SamplingEnabled = true, false
	require.NoError(t, s.SetRectifierSettings(t.Context(), settings))
	check(1, original)
}

func TestSamplingRectifierBeforeClaudeValidationAndOAuth(t *testing.T) {
	s := NewSettingService(&openAIFastPolicyRepoStub{}, nil)
	require.NoError(t, s.SetRectifierSettings(t.Context(), &RectifierSettings{Enabled: true, SamplingEnabled: true, SamplingRules: []SamplingRule{
		{Model: "claude-haiku-5-5", Remove: []string{"temperature", "top_p", "top_k"}},
		{Model: "claude-opus-5-6", Remove: []string{"temperature"}},
	}}))
	haiku := []byte(`{"model":"claude-haiku-5-5","temperature":0.5,"top_p":0.2,"top_k":3}`)
	require.ErrorContains(t, validateClaude55Request(haiku, "claude-haiku-5-5"), "non-default temperature")
	_, filtered, err := s.RectifySampling(t.Context(), 0, haiku)
	require.NoError(t, err)
	require.NoError(t, validateClaude55Request(filtered, "claude-haiku-5-5"))
	for _, tc := range []struct {
		body            string
		wantTemperature bool
	}{
		{`{"model":"claude-opus-5-6","messages":[],"temperature":0.7}`, false},
		{`{"model":"claude-opus-5-6","messages":[]}`, false},
		{`{"model":"claude-opus-5-6-preview","messages":[]}`, true},
	} {
		ctx, filtered, err := s.RectifySampling(context.Background(), 7, []byte(tc.body))
		require.NoError(t, err)
		result, _ := normalizeClaudeOAuthRequestBody(filtered, gjson.GetBytes(filtered, "model").String(), claudeOAuthOptionsForContext(ctx))
		require.Equal(t, tc.wantTemperature, gjson.GetBytes(result, "temperature").Exists(), tc.body)
	}
}
