package repository

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func newIQTestMockRepository(t *testing.T) (*IQTestRepository, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	return NewIQTestRepository(db), mock
}

func TestIQTestRepositoryPromptConflicts(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	slug := "existing"
	mock.ExpectQuery("INSERT INTO iq_test_prompts").
		WithArgs(slug, "Prompt", "", "custom", "text", "", "Hello", 4096, nil, "", 120, "{}", false, true, 0, nil, false, "", 60.0, 85.0).
		WillReturnError(&pq.Error{Code: "23505"})
	require.ErrorIs(t, repo.CreatePrompt(ctx, &domain.IQTestPrompt{
		Slug: &slug, Name: "Prompt", Category: "custom", RenderMode: "text", UserPrompt: "Hello",
		MaxTokens: 4096, TimeoutSeconds: 120, Enabled: true, PassScore: 60, ExcellentScore: 85,
	}), domain.ErrIQTestConflict)

	mock.ExpectExec(`DELETE FROM iq_test_prompts WHERE id=\$1`).
		WithArgs(1).WillReturnError(&pq.Error{Code: "23503"})
	require.ErrorIs(t, repo.DeletePrompt(ctx, 1), domain.ErrIQTestConflict)
	mock.ExpectExec(`DELETE FROM iq_test_prompts WHERE id=\$1`).
		WithArgs(2).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, repo.DeletePrompt(ctx, 2), domain.ErrIQTestNotFound)
}

func TestIQTestRepositoryPersistsLifecycle(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	now := time.Now()
	accountID := int64(12)
	run := domain.IQTestRun{AccountID: &accountID, TargetType: "account", TriggerSource: "manual_account",
		RequestedModel: "model", PromptSnapshot: json.RawMessage(`{"name":"prompt"}`)}
	mock.ExpectQuery("INSERT INTO iq_test_runs").
		WithArgs(nil, "manual_account", nil, nil, `{"name":"prompt"}`, "account", nil, accountID, "model").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "started_at", "created_at"}).AddRow(7, "running", now, now))
	require.NoError(t, repo.CreateRun(ctx, &run))
	require.Equal(t, int64(7), run.ID)
	require.Equal(t, "running", run.Status)
	require.Equal(t, domain.IQTestJudgeSkipped, run.JudgeStatus)

	run.Status = "success"
	run.ResolvedModel = "actual"
	run.ResponseText = "hello"
	run.FormatValid = true
	run.OutputChars = 5
	run.RuleScore, run.AutoScore = new(80.0), new(80.0)
	run.RuleDetails = []domain.IQTestRuleDetail{{Rule: "min_output_chars", Passed: true, Detail: "5"}}
	run.AutoVerdict, run.JudgeStatus = "normal", domain.IQTestJudgePending
	finish := mock.ExpectQuery(`UPDATE iq_test_runs SET.*WHERE id=\$1 AND status='running' AND \$4 IN`)
	finish.WithArgs(run.ID, accountID, "actual", "success", "hello", "", "", "", true, nil, nil, 5, "", nil,
		80.0, `[{"rule":"min_output_chars","passed":true,"detail":"5"}]`, 80.0, "normal", "pending", nil, nil, "").
		WillReturnRows(sqlmock.NewRows([]string{"finished_at"}).AddRow(now))
	require.NoError(t, repo.FinishRun(ctx, &run))
	require.Equal(t, now, *run.FinishedAt)

	mock.ExpectQuery(`UPDATE iq_test_runs SET.*WHERE id=\$1 AND status='running' AND \$4 IN`).
		WillReturnRows(sqlmock.NewRows([]string{"finished_at"}))
	require.ErrorIs(t, repo.FinishRun(ctx, &run), domain.ErrIQTestConflict)
}

func TestIQTestRepositoryFiltersAndPaginatesRuns(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	filter := domain.IQTestRunFilter{GroupID: 1, AccountID: 2, PromptID: 3, Model: "m", Status: "success",
		AdminVerdict: "normal", AutoVerdict: "degraded", ScheduleID: 4, BatchID: "batch", Page: 2, PageSize: 10}
	where := `FROM iq_test_runs WHERE TRUE AND group_id=\$1 AND account_id=\$2 AND prompt_id=\$3 AND requested_model=\$4 AND status=\$5 AND admin_verdict=\$6 AND auto_verdict=\$7 AND schedule_id=\$8 AND batch_id=\$9`
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT COUNT\(\*\) `+where).
		WithArgs(1, 2, 3, "m", "success", "normal", "degraded", 4, "batch").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))
	mock.ExpectQuery(`SELECT id,.*`+where+` ORDER BY created_at DESC,id DESC LIMIT \$10 OFFSET \$11`).
		WithArgs(1, 2, 3, "m", "success", "normal", "degraded", 4, "batch", 10, 10).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectCommit()
	runs, total, err := repo.ListRuns(context.Background(), filter)
	require.NoError(t, err)
	require.Empty(t, runs)
	require.Equal(t, int64(4), total)
}

func TestIQTestRepositoryScheduleLifecycle(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	now := time.Now().UTC()
	cron := "0 9 * * *"
	s := domain.IQTestSchedule{Name: "daily", GroupID: 2, PromptID: 3, ModelID: "model",
		CronExpression: cron, Enabled: true, MaxResults: 30, NextRunAt: &now}
	mock.ExpectQuery("INSERT INTO iq_test_schedules").
		WithArgs("daily", 2, 3, "model", cron, true, false, 30, now, nil, "null").
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(4, now, now))
	require.NoError(t, repo.CreateSchedule(ctx, &s))
	require.Equal(t, int64(4), s.ID)

	scheduleRow := func() *sqlmock.Rows {
		return sqlmock.NewRows(strings.Fields("id name group_id prompt_id model_id cron_expression enabled publish_to_public max_results last_run_at next_run_at last_status created_by created_at updated_at quarantine_policy policy_revision active_quarantines")).
			AddRow(4, "daily", 2, 3, "model", cron, true, false, 30, nil, now, "", nil, now, now, nil, 0, 0)
	}
	mock.ExpectQuery(`FROM iq_test_schedules WHERE id=\$1`).WithArgs(4).WillReturnRows(scheduleRow())
	got, err := repo.GetSchedule(ctx, 4)
	require.NoError(t, err)
	require.Equal(t, s, *got)
	enabled := true
	mock.ExpectQuery(`FROM iq_test_schedules WHERE TRUE AND group_id=\$1 AND enabled=\$2 ORDER BY id DESC`).
		WithArgs(2, true).WillReturnRows(scheduleRow())
	list, err := repo.ListSchedules(ctx, domain.IQTestScheduleFilter{GroupID: 2, Enabled: &enabled})
	require.NoError(t, err)
	require.Equal(t, []domain.IQTestSchedule{s}, list)
	mock.ExpectQuery(`WHERE enabled=TRUE AND next_run_at IS NOT NULL AND next_run_at <= \$1 ORDER BY next_run_at,id`).
		WithArgs(now).WillReturnRows(scheduleRow())
	due, err := repo.ListDueSchedules(ctx, now)
	require.NoError(t, err)
	require.Equal(t, []domain.IQTestSchedule{s}, due)

	s.Enabled, s.NextRunAt = false, nil
	mock.ExpectQuery(`UPDATE iq_test_schedules SET name=\$2,.*WHERE id=\$1 RETURNING last_run_at`).
		WithArgs(4, "daily", 2, 3, "model", cron, false, false, 30, nil, "null").
		WillReturnRows(sqlmock.NewRows([]string{"last_run_at", "last_status", "created_by", "created_at", "updated_at"}).AddRow(now, "success", nil, now, now))
	require.NoError(t, repo.UpdateSchedule(ctx, &s))
	require.Equal(t, "success", s.LastStatus)
	mock.ExpectExec(`UPDATE iq_test_schedules SET last_run_at=\$2,next_run_at=\$3,last_status=\$4,updated_at=NOW\(\) WHERE id=\$1`).
		WithArgs(4, now, nil, "failed").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.UpdateScheduleAfterRun(ctx, 4, now, nil, "failed"))
	mock.ExpectExec(`DELETE FROM iq_test_runs WHERE schedule_id=\$1 AND id IN \(SELECT id FROM iq_test_runs WHERE schedule_id=\$1 ORDER BY created_at DESC,id DESC OFFSET \$2\)`).
		WithArgs(4, 30).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.PruneScheduleRuns(ctx, 4, 30))
	mock.ExpectExec(`DELETE FROM iq_test_schedules WHERE id=\$1`).WithArgs(4).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.DeleteSchedule(ctx, 4))
	mock.ExpectExec(`DELETE FROM iq_test_schedules WHERE id=\$1`).WithArgs(4).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, repo.DeleteSchedule(ctx, 4), domain.ErrIQTestNotFound)
}

func TestIQTestRepositoryFetchesOnlyRequestedBatch(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	mock.ExpectQuery(`FROM iq_test_runs WHERE batch_id=\$1 ORDER BY created_at,id`).WithArgs("batch-1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	runs, err := repo.ListRunsByBatch(context.Background(), "batch-1")
	require.NoError(t, err)
	require.Equal(t, []domain.IQTestRun{}, runs)
}

func TestIQTestRepositoryCreatesBatchAtomically(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "commit"
		if fail {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			repo, mock := newIQTestMockRepository(t)
			now := time.Now()
			batchID, groupID := "batch-1", int64(12)
			runs := []domain.IQTestRun{
				{BatchID: &batchID, GroupID: &groupID, AccountID: new(int64(1)), RequestedModel: "model", TargetType: "account", TriggerSource: "manual_batch"},
				{BatchID: &batchID, GroupID: &groupID, AccountID: new(int64(2)), RequestedModel: "model", TargetType: "account", TriggerSource: "manual_batch"},
			}
			mock.ExpectBegin()
			mock.ExpectQuery("INSERT INTO iq_test_runs").
				WithArgs(batchID, "manual_batch", nil, nil, "{}", "account", groupID, 1, "model").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status", "started_at", "created_at"}).AddRow(7, "running", now, now))
			second := mock.ExpectQuery("INSERT INTO iq_test_runs").
				WithArgs(batchID, "manual_batch", nil, nil, "{}", "account", groupID, 2, "model")
			if fail {
				second.WillReturnError(&pq.Error{Code: "23503"})
				mock.ExpectRollback()
				require.ErrorIs(t, repo.CreateBatchRuns(context.Background(), runs), domain.ErrIQTestConflict)
				return
			}
			second.WillReturnRows(sqlmock.NewRows([]string{"id", "status", "started_at", "created_at"}).AddRow(8, "running", now, now))
			mock.ExpectCommit()
			require.NoError(t, repo.CreateBatchRuns(context.Background(), runs))
			require.Equal(t, int64(7), runs[0].ID)
			require.Equal(t, int64(8), runs[1].ID)
			require.Equal(t, domain.IQTestStatusRunning, runs[0].Status)
			require.Equal(t, domain.IQTestStatusRunning, runs[1].Status)
		})
	}
}

func TestIQTestRepositoryEnforcesPublicationAndProjectsPublicFields(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	public := true
	mock.ExpectQuery("UPDATE iq_test_runs AS r.*r.target_type='group' AND r.status='success'.*g.deleted_at IS NULL.*p.allow_public=TRUE").
		WithArgs(4, nil, nil, true).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT EXISTS").WithArgs(4).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	_, err := repo.ReviewRun(ctx, 4, domain.IQTestReview{IsPublic: &public})
	require.ErrorIs(t, err, domain.ErrIQTestNotPublishable)

	mock.ExpectQuery("SELECT r.id,r.group_id,r.prompt_id,p.name,r.requested_model,.*JOIN iq_test_prompts p ON p.id=r.prompt_id AND p.allow_public=TRUE.*r.target_type='group'.*r.is_public=TRUE AND r.status='success'").
		WithArgs(3, "public-model", 2, 10).
		WillReturnRows(sqlmock.NewRows([]string{"id", "group_id", "prompt_id", "name", "requested_model",
			"extracted_artifact", "artifact_mime", "format_valid", "latency_ms", "first_token_ms", "output_chars",
			"admin_verdict", "finished_at"}).
			AddRow(4, 3, 2, "prompt", "public-model", "<svg/>", "image/svg+xml", true, 12, 3, 6, "normal", time.Now()))
	runs, err := repo.ListPublicGroupRuns(ctx, 3, "public-model", 2, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	data, err := json.Marshal(runs[0])
	require.NoError(t, err)
	for _, field := range strings.Fields("judge_account_id account_id account_name error_message judge_error resolved_model thinking_text response_text admin_note prompt_snapshot") {
		require.NotContains(t, string(data), `"`+field+`"`)
	}
	require.Contains(t, string(data), `"requested_model":"public-model"`)
}
