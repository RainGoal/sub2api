package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type iqBaselineTestRepo struct {
	IQTestRepository
	scores  []float64
	runs    []domain.IQTestOverviewRun
	queried int64
}

func (r *iqBaselineTestRepo) ListBaselineScores(_ context.Context, run *domain.IQTestRun) ([]float64, error) {
	r.queried = run.ID
	return r.scores, nil
}

func (r *iqBaselineTestRepo) ListOverviewRuns(context.Context) ([]domain.IQTestOverviewRun, error) {
	return r.runs, nil
}

func TestIQTestBaselineColdStartAndSlidingMean(t *testing.T) {
	repo := &iqBaselineTestRepo{scores: []float64{100, 100}}
	svc := &IQTestService{IQTestRepository: repo}
	groupID, promptID := int64(4), int64(2)
	score := 70.0
	finishedAt := time.Now()
	run := domain.IQTestRun{
		ID: 17, GroupID: &groupID, PromptID: &promptID, TargetType: domain.IQTestTargetGroup, RequestedModel: "model",
		Status: domain.IQTestStatusSuccess, FormatValid: true, AutoScore: &score, FinishedAt: &finishedAt,
		AdminVerdict: "excellent", AdminNote: "operator review",
	}
	prompt := &domain.IQTestPrompt{PassScore: 60, ExcellentScore: 85}
	require.NoError(t, svc.applyIQBaseline(t.Context(), &run, prompt))
	require.EqualValues(t, 17, repo.queried)
	require.Nil(t, run.BaselineScore)
	require.Nil(t, run.BaselineDelta)
	require.Equal(t, "normal", run.AutoVerdict)

	repo.scores = []float64{94, 92, 90, 88, 86, 84, 96}
	require.NoError(t, svc.applyIQBaseline(t.Context(), &run, prompt))
	require.Equal(t, 90.0, *run.BaselineScore)
	require.Equal(t, -20.0, *run.BaselineDelta)
	require.Equal(t, "degraded", run.AutoVerdict)
	require.Contains(t, run.DegradationReason, "20.0")
	require.Equal(t, "excellent", run.AdminVerdict)
	require.Equal(t, "operator review", run.AdminNote)

	score = 86
	require.NoError(t, svc.applyIQBaseline(t.Context(), &run, prompt))
	require.Equal(t, "excellent", run.AutoVerdict)
	require.Equal(t, -4.0, *run.BaselineDelta)
	require.Empty(t, run.DegradationReason)
}

func TestIQTestAutoVerdictPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, status, want string
		valid              bool
		score, delta       float64
	}{
		{"failed", "failed", "abnormal", true, 90, -30},
		{"invalid format", "success", "abnormal", false, 90, -30},
		{"zero with valid answer", "success", "degraded", true, 0, 0},
		{"very low", "success", "degraded", true, 29, -25},
		{"zero with invalid format", "success", "abnormal", false, 0, -90},
		{"negative score", "success", "abnormal", true, -1, -90},
		{"out of range", "success", "abnormal", true, 101, 0},
		{"timeout", "timeout", "abnormal", false, 0, -90},
		{"below pass", "success", "degraded", true, 59, -30},
		{"baseline drop", "success", "degraded", true, 70, -20},
		{"at pass line", "success", "normal", true, 60, -19.9},
		{"at excellent line", "success", "excellent", true, 85, -15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := &domain.IQTestRun{Status: tc.status, FormatValid: tc.valid, AutoScore: &tc.score, BaselineDelta: &tc.delta}
			setIQAutoVerdict(run, &domain.IQTestPrompt{PassScore: 60, ExcellentScore: 85})
			require.Equal(t, tc.want, run.AutoVerdict)
			if tc.name == "below pass" {
				require.Contains(t, run.DegradationReason, "及格线")
			}
		})
	}
}

func TestIQTestOverviewAggregatesRecentRunsAndHonorsManualReview(t *testing.T) {
	latest, promptID, secondPromptID := time.Now(), int64(2), int64(3)
	var runs []domain.IQTestOverviewRun
	for i := range 10 {
		score := 40.0 + float64(i)*5
		runs = append(runs, domain.IQTestOverviewRun{
			GroupID: 5, RequestedModel: "model", PromptID: &promptID, PromptName: "Question",
			ID: int64(10 - i), AutoScore: &score, AutoVerdict: "degraded", FinishedAt: latest.Add(-time.Duration(i) * time.Hour),
		})
	}
	runs[0].AutoVerdict = "abnormal"
	runs[2].AdminVerdict = "normal"
	negative := -25.0
	runs[0].BaselineDelta = &negative
	next := runs[0]
	next.PromptID, next.PromptName, next.ID, next.AdminVerdict = &secondPromptID, "Next question", 99, "excellent"
	runs = append(runs, next)
	svc := &IQTestService{IQTestRepository: &iqBaselineTestRepo{runs: runs}}
	items, err := svc.GetOverview(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.EqualValues(t, 10, items[0].LatestRunID)
	require.Equal(t, "abnormal", items[0].EffectiveVerdict)
	require.Equal(t, 55.0, *items[0].AverageScore)
	require.Equal(t, -25.0, *items[0].BaselineDelta)
	require.EqualValues(t, 2, items[0].ConsecutiveDegraded)
	require.True(t, items[0].Alert)
	require.Len(t, items[0].Scores, 10)
	require.Equal(t, latest, items[0].Scores[9].FinishedAt)
	require.Equal(t, "excellent", items[1].EffectiveVerdict)
	require.Zero(t, items[1].ConsecutiveDegraded)
	require.False(t, items[1].Alert)
}
