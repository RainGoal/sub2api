package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIQTestRepositoryJudgingTransitions(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	now := time.Now().UTC()
	queue := `UPDATE iq_test_runs SET judge_status='pending',judge_error='',iq_rejudged=true WHERE id=\$1 AND status='success' AND judge_status NOT IN \('pending','running'\)`
	columns := strings.Fields("id batch_id trigger_source schedule_id prompt_id prompt_snapshot target_type group_id account_id requested_model resolved_model status response_text thinking_text extracted_artifact artifact_mime format_valid latency_ms first_token_ms output_chars error_message admin_verdict admin_note judge_score judge_summary judge_model is_public started_at finished_at created_at rule_score rule_details auto_score auto_verdict judge_status judge_dimensions judge_error baseline_score baseline_delta degradation_reason")
	mock.ExpectQuery(queue).WithArgs(4).WillReturnRows(sqlmock.NewRows(columns).AddRow(
		4, nil, "manual_group", nil, 6, []byte(`{"name":"Challenge"}`), "group", 2, 8, "model", "model", "success", "hi", "", "", "", true,
		100, 80, 2, "", "normal", "manual review", 94.0, "prior judgment", "judge", false, now, now, now,
		60.0, `[{"rule":"exact_text","passed":true,"detail":"match"}]`, 83.8, "normal", "pending", `{"style":91}`, "", 90.0, -6.2, "",
	))
	run, err := repo.QueueJudge(ctx, 4)
	require.NoError(t, err)
	require.Equal(t, domain.IQTestJudgePending, run.JudgeStatus)
	require.Equal(t, 83.8, *run.AutoScore)
	require.Equal(t, []domain.IQTestRuleDetail{{Rule: "exact_text", Passed: true, Detail: "match"}}, run.RuleDetails)
	require.Equal(t, map[string]float64{"style": 91}, run.JudgeDimensions)
	require.Equal(t, "normal", run.AdminVerdict)

	for _, tc := range []struct {
		status string
		want   error
	}{
		{"success", domain.ErrIQTestConflict},
		{"failed", domain.ErrIQTestNotSuccessful},
		{"", domain.ErrIQTestNotFound},
	} {
		mock.ExpectQuery(queue).WithArgs(4).WillReturnRows(sqlmock.NewRows(columns))
		row := sqlmock.NewRows([]string{"status"})
		if tc.status != "" {
			row.AddRow(tc.status)
		}
		mock.ExpectQuery(`SELECT status FROM iq_test_runs WHERE id=\$1`).WithArgs(4).WillReturnRows(row)
		_, err := repo.QueueJudge(ctx, 4)
		require.ErrorIs(t, err, tc.want)
	}

	start := `UPDATE iq_test_runs SET judge_status='running' WHERE id=\$1 AND status='success' AND judge_status='pending'`
	mock.ExpectExec(start).WithArgs(4).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.StartJudge(ctx, 4))
	mock.ExpectExec(start).WithArgs(4).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, repo.StartJudge(ctx, 4), domain.ErrIQTestConflict)

	run.JudgeStatus, run.JudgeError = domain.IQTestJudgeFailed, "request canceled"
	mock.ExpectExec(`UPDATE iq_test_runs SET judge_status='failed',judge_error=\$2 WHERE id=\$1 AND status='success' AND judge_status IN \('pending','running'\)`).
		WithArgs(4, "request canceled").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.FinishJudge(ctx, run))

	run.JudgeStatus, run.JudgeScore = domain.IQTestJudgeCompleted, new(98.0)
	mock.ExpectExec(`UPDATE iq_test_runs SET judge_status='completed',judge_error='', judge_score=\$2,.*WHERE id=\$1 AND status='success' AND judge_status='running'`).
		WithArgs(4, 98.0, "prior judgment", "judge", `{"style":91}`, 60.0,
			`[{"rule":"exact_text","passed":true,"detail":"match"}]`, 83.8, "normal", 90.0, -6.2, "").
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.FinishJudge(ctx, run))
}

func TestIQTestRepositoryUsesOnlyEarlierScoresForBaseline(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	run := domain.IQTestRun{
		ID: 9, TargetType: domain.IQTestTargetGroup, GroupID: new(int64(3)), PromptID: new(int64(2)),
		RequestedModel: "model", FinishedAt: new(time.Now().UTC()),
	}
	mock.ExpectQuery(`SELECT auto_score FROM iq_test_runs WHERE target_type='group' AND status='success' AND auto_score IS NOT NULL AND group_id=\$1 AND requested_model=\$2 AND prompt_id=\$3 AND \(finished_at,id\)<\(\$4,\$5\) AND id<>\$5 ORDER BY finished_at DESC,id DESC LIMIT 7`).
		WithArgs(3, "model", 2, *run.FinishedAt, 9).
		WillReturnRows(sqlmock.NewRows([]string{"auto_score"}).AddRow(80).AddRow(90).AddRow(95))
	scores, err := repo.ListBaselineScores(ctx, &run)
	require.NoError(t, err)
	require.Equal(t, []float64{80, 90, 95}, scores)

	run.PromptID = nil
	scores, err = repo.ListBaselineScores(ctx, &run)
	require.NoError(t, err)
	require.Empty(t, scores)
}

func TestIQTestRepositoryOverviewProjectsTenSuccessfulRunsPerPrompt(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	now := time.Now().UTC()
	projection := strings.Fields("group_id requested_model prompt_id prompt_name id auto_score admin_verdict auto_verdict baseline_delta finished_at")
	mock.ExpectQuery(`ROW_NUMBER\(\) OVER \(PARTITION BY group_id,requested_model,prompt_id ORDER BY finished_at DESC,id DESC\).*WHERE target_type='group' AND group_id IS NOT NULL AND prompt_id IS NOT NULL AND status='success' AND finished_at IS NOT NULL.*WHERE rank<=10 ORDER BY group_id,requested_model,prompt_id,rank`).
		WillReturnRows(sqlmock.NewRows(projection).
			AddRow(3, "model", 2, "Challenge", 10, 62.5, "normal", "degraded", -26.5, now).
			AddRow(3, "model", 2, "Challenge", 9, nil, "", "", nil, now.Add(-time.Minute)))
	runs, err := repo.ListOverviewRuns(context.Background())
	require.NoError(t, err)
	require.Equal(t, []domain.IQTestOverviewRun{
		{GroupID: 3, RequestedModel: "model", PromptID: new(int64(2)), PromptName: "Challenge", ID: 10,
			AutoScore: new(62.5), AdminVerdict: "normal", AutoVerdict: "degraded", BaselineDelta: new(-26.5), FinishedAt: now},
		{GroupID: 3, RequestedModel: "model", PromptID: new(int64(2)), PromptName: "Challenge", ID: 9, FinishedAt: now.Add(-time.Minute)},
	}, runs)
}
