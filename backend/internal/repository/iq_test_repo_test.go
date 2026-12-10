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
		WithArgs(slug, "Prompt", "", "custom", "text", "", "Hello", 4096, nil, "", 120, "{}", false, true, 0, nil).
		WillReturnError(&pq.Error{Code: "23505"})
	require.ErrorIs(t, repo.CreatePrompt(ctx, &domain.IQTestPrompt{
		Slug: &slug, Name: "Prompt", Category: "custom", RenderMode: "text", UserPrompt: "Hello",
		MaxTokens: 4096, TimeoutSeconds: 120, Enabled: true,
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

	run.Status = "success"
	run.ResolvedModel = "actual"
	run.ResponseText = "hello"
	run.FormatValid = true
	run.OutputChars = 5
	finish := mock.ExpectQuery(`UPDATE iq_test_runs SET.*WHERE id=\$1 AND status='running' AND \$4 IN`)
	finish.WithArgs(run.ID, accountID, "actual", "success", "hello", "", "", "", true, nil, nil, 5, "", nil).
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
		AdminVerdict: "normal", Page: 2, PageSize: 10}
	where := `FROM iq_test_runs WHERE TRUE AND group_id=\$1 AND account_id=\$2 AND prompt_id=\$3 AND requested_model=\$4 AND status=\$5 AND admin_verdict=\$6`
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT COUNT\(\*\) `+where).
		WithArgs(1, 2, 3, "m", "success", "normal").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))
	mock.ExpectQuery(`SELECT id,.*`+where+` ORDER BY created_at DESC,id DESC LIMIT \$7 OFFSET \$8`).
		WithArgs(1, 2, 3, "m", "success", "normal", 10, 10).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectCommit()
	runs, total, err := repo.ListRuns(context.Background(), filter)
	require.NoError(t, err)
	require.Empty(t, runs)
	require.Equal(t, int64(4), total)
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
	for _, field := range strings.Fields("account_id account_name error_message resolved_model thinking_text response_text admin_note prompt_snapshot") {
		require.NotContains(t, string(data), `"`+field+`"`)
	}
	require.Contains(t, string(data), `"requested_model":"public-model"`)
}
