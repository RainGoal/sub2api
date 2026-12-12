package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type iqPublicTestRepo struct {
	IQTestRepository
	requested []int64
}

func (r *iqPublicTestRepo) ReadIQPublic(_ context.Context, ids []int64, _ IQPublicFilter) ([]IQPublicRow, error) {
	r.requested = ids
	row := IQPublicRow{GroupID: 1, ID: 2, Model: "allowed", Prompt: domain.IQTestPrompt{AllowPublic: true}}
	hiddenModel, hiddenPrompt, hiddenGroup := row, row, row
	hiddenModel.Model, hiddenPrompt.Prompt.AllowPublic, hiddenGroup.GroupID = "private", false, 3
	return []IQPublicRow{row, hiddenModel, hiddenPrompt, hiddenGroup}, nil
}

func TestIQPublicResultsRecheckVisibility(t *testing.T) {
	repo := &iqPublicTestRepo{}
	s := &IQTestService{IQTestRepository: repo, scheduleLocation: time.UTC}
	groups := []Group{
		{ID: 1, Status: "active", Name: "Visible", ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"allowed"}}},
		{ID: 3, Status: "inactive"},
	}
	for _, filter := range []IQPublicFilter{{}, {RunID: 2}, {GroupID: 1, Model: "allowed", PromptID: 7}} {
		results, err := s.PublicIQResults(t.Context(), groups, filter, "en")
		require.NoError(t, err)
		require.Equal(t, []int64{1}, repo.requested)
		require.Len(t, results, 1)
		require.Equal(t, "Visible", results[0].GroupName)
		require.Equal(t, "allowed", results[0].Model)
	}
	repo.requested = nil
	rows, err := s.PublicIQResults(t.Context(), groups, IQPublicFilter{GroupID: 3}, "en")
	require.NoError(t, err)
	require.Empty(t, rows)
	require.Nil(t, repo.requested)
}

func TestIQPublicSample(t *testing.T) {
	now := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	p := domain.IQTestPrompt{AllowPublic: true, UserPrompt: "question", SystemPrompt: "system-private", RenderMode: "svg", ValidationRules: json.RawMessage(`{"must_contain_all":["expected"]}`), PassScore: 60}
	x := IQPublicRow{ID: 8, GroupID: 4, Model: "gpt", Prompt: p, Score: new(0.0), AutoVerdict: "degraded", JudgeStatus: "skipped", FormatValid: true, Protection: "isolated", Due: now, Cron: "*/5 * * * *", FinishedAt: now, Response: "model-private", Artifact: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle r="4"/></svg>`, ArtifactMIME: "image/svg+xml", ShowPrompt: true, ShowResponse: true, ShowArtifact: true, ShowExplanation: true}
	x.ScheduleEnabled = true
	get := func() IQPublicSample { return projectIQSample(&x, now, time.UTC, true) }
	require.False(t, get().Stale)
	v := get()
	require.Equal(t, "suspected", v.Verdict)
	require.Equal(t, "isolated", v.Protection)
	require.Empty(t, v.UserPrompt)
	require.Empty(t, v.ResponseText)
	require.Empty(t, v.Artifact)
	require.Empty(t, v.Explanation)
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	for _, secret := range []string{"score", "expected", "model-private", "system-private", "account_id", "judge", "baseline", "artifact"} {
		require.NotContains(t, string(raw), secret)
	}
	x.Prompt.PublicShowPrompt, x.Prompt.PublicShowResponse, x.Prompt.PublicShowArtifact, x.Prompt.PublicShowExplanation = true, true, true, true
	v = get()
	require.Equal(t, "question", v.UserPrompt)
	require.Equal(t, "model-private", v.ResponseText)
	require.NotEmpty(t, v.Artifact)
	require.Equal(t, "below_standard", v.Explanation)
	x.ShowResponse = false
	require.Empty(t, get().ResponseText)
	x.Prompt.JudgeEnabled = true
	require.Equal(t, "unknown", get().Verdict)
	x.JudgeStatus = "completed"
	x.JudgeScore = new(0.0)
	require.Equal(t, "suspected", get().Verdict)
	x.AdminVerdict = "normal"
	require.Equal(t, "normal", get().Verdict)
	require.Equal(t, "reviewed", get().Explanation)
	x.AdminVerdict = ""
	x.FormatValid = false
	require.Equal(t, "unknown", get().Verdict)
	require.Equal(t, "invalid_format", get().Explanation)
	now = now.Add(10 * time.Minute)
	require.True(t, get().Stale)
	require.Empty(t, projectIQSample(&x, now, time.UTC, false).UserPrompt)
}
