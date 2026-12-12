package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/lib/pq"
)

type IQTestRepository struct{ db *sql.DB }

func NewIQTestRepository(db *sql.DB) *IQTestRepository {
	return &IQTestRepository{db: db}
}

const iqTestPromptColumns = `id,slug,name,description,category,render_mode,system_prompt,user_prompt,
	max_tokens,temperature,COALESCE(reasoning_effort,''),timeout_seconds,validation_rules,is_builtin,
	allow_public,enabled,sort_order,created_by,created_at,updated_at,judge_enabled,judge_rubric,pass_score,excellent_score,
	public_show_prompt,public_show_response,public_show_artifact,public_show_explanation`

type iqTestScanner interface{ Scan(...any) error }

func scanIQTestPrompt(row iqTestScanner) (domain.IQTestPrompt, error) {
	var p domain.IQTestPrompt
	err := row.Scan(&p.ID, &p.Slug, &p.Name, &p.Description, &p.Category, &p.RenderMode, &p.SystemPrompt,
		&p.UserPrompt, &p.MaxTokens, &p.Temperature, &p.ReasoningEffort, &p.TimeoutSeconds, &p.ValidationRules,
		&p.IsBuiltin, &p.AllowPublic, &p.Enabled, &p.SortOrder, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
		&p.JudgeEnabled, &p.JudgeRubric, &p.PassScore, &p.ExcellentScore,
		&p.PublicShowPrompt, &p.PublicShowResponse, &p.PublicShowArtifact, &p.PublicShowExplanation)
	return p, iqTestRepoError(err)
}

func (r *IQTestRepository) ListPrompts(ctx context.Context) ([]domain.IQTestPrompt, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+iqTestPromptColumns+` FROM iq_test_prompts ORDER BY sort_order,id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.IQTestPrompt{}
	for rows.Next() {
		p, err := scanIQTestPrompt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *IQTestRepository) GetPrompt(ctx context.Context, id int64) (*domain.IQTestPrompt, error) {
	p, err := scanIQTestPrompt(r.db.QueryRowContext(ctx, `SELECT `+iqTestPromptColumns+` FROM iq_test_prompts WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *IQTestRepository) CreatePrompt(ctx context.Context, p *domain.IQTestPrompt) error {
	err := r.db.QueryRowContext(ctx, `INSERT INTO iq_test_prompts
		(slug,name,description,category,render_mode,system_prompt,user_prompt,max_tokens,temperature,reasoning_effort,
		 timeout_seconds,validation_rules,allow_public,enabled,sort_order,created_by,judge_enabled,judge_rubric,pass_score,excellent_score,
		 public_show_prompt,public_show_response,public_show_artifact,public_show_explanation)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11,$12::jsonb,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)
		RETURNING id,is_builtin,created_at,updated_at`, p.Slug, p.Name, p.Description, p.Category, p.RenderMode,
		p.SystemPrompt, p.UserPrompt, p.MaxTokens, p.Temperature, p.ReasoningEffort, p.TimeoutSeconds,
		iqTestJSONObject(p.ValidationRules), p.AllowPublic, p.Enabled, p.SortOrder, p.CreatedBy,
		p.JudgeEnabled, p.JudgeRubric, p.PassScore, p.ExcellentScore,
		p.PublicShowPrompt, p.PublicShowResponse, p.PublicShowArtifact, p.PublicShowExplanation).
		Scan(&p.ID, &p.IsBuiltin, &p.CreatedAt, &p.UpdatedAt)
	return iqTestRepoError(err)
}

func (r *IQTestRepository) UpdatePrompt(ctx context.Context, p *domain.IQTestPrompt) error {
	err := r.db.QueryRowContext(ctx, `UPDATE iq_test_prompts SET
		slug=$2,name=$3,description=$4,category=$5,render_mode=$6,system_prompt=$7,user_prompt=$8,max_tokens=$9,
		temperature=$10,reasoning_effort=NULLIF($11,''),timeout_seconds=$12,validation_rules=$13::jsonb,
		allow_public=$14,enabled=$15,sort_order=$16,updated_at=NOW(),
		judge_enabled=$17,judge_rubric=$18,pass_score=$19,excellent_score=$20,
		public_show_prompt=$21,public_show_response=$22,public_show_artifact=$23,public_show_explanation=$24
		WHERE id=$1 RETURNING is_builtin,created_by,created_at,updated_at`, p.ID, p.Slug, p.Name, p.Description,
		p.Category, p.RenderMode, p.SystemPrompt, p.UserPrompt, p.MaxTokens, p.Temperature, p.ReasoningEffort,
		p.TimeoutSeconds, iqTestJSONObject(p.ValidationRules), p.AllowPublic, p.Enabled, p.SortOrder,
		p.JudgeEnabled, p.JudgeRubric, p.PassScore, p.ExcellentScore,
		p.PublicShowPrompt, p.PublicShowResponse, p.PublicShowArtifact, p.PublicShowExplanation).
		Scan(&p.IsBuiltin, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	return iqTestRepoError(err)
}

func (r *IQTestRepository) DeletePrompt(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM iq_test_prompts WHERE id=$1`, id)
	return iqTestRowsAffected(res, err, domain.ErrIQTestNotFound)
}

const iqTestRunColumns = `id,batch_id,trigger_source,schedule_id,prompt_id,prompt_snapshot,target_type,group_id,
	account_id,requested_model,resolved_model,status,response_text,thinking_text,extracted_artifact,artifact_mime,
	format_valid,latency_ms,first_token_ms,output_chars,error_message,COALESCE(admin_verdict,''),admin_note,
	judge_score,judge_summary,judge_model,is_public,started_at,finished_at,created_at,
	rule_score,rule_details,auto_score,COALESCE(auto_verdict,''),judge_status,judge_dimensions,judge_error,
	baseline_score,baseline_delta,degradation_reason`

func scanIQTestRun(row iqTestScanner) (domain.IQTestRun, error) {
	var run domain.IQTestRun
	var ruleDetails, judgeDimensions []byte
	err := row.Scan(&run.ID, &run.BatchID, &run.TriggerSource, &run.ScheduleID, &run.PromptID, &run.PromptSnapshot,
		&run.TargetType, &run.GroupID, &run.AccountID, &run.RequestedModel, &run.ResolvedModel, &run.Status,
		&run.ResponseText, &run.ThinkingText, &run.ExtractedArtifact, &run.ArtifactMIME, &run.FormatValid,
		&run.LatencyMS, &run.FirstTokenMS, &run.OutputChars, &run.ErrorMessage, &run.AdminVerdict, &run.AdminNote,
		&run.JudgeScore, &run.JudgeSummary, &run.JudgeModel, &run.IsPublic, &run.StartedAt, &run.FinishedAt, &run.CreatedAt,
		&run.RuleScore, &ruleDetails, &run.AutoScore, &run.AutoVerdict, &run.JudgeStatus, &judgeDimensions, &run.JudgeError,
		&run.BaselineScore, &run.BaselineDelta, &run.DegradationReason)
	if err != nil {
		return run, iqTestRepoError(err)
	}
	if err := json.Unmarshal(ruleDetails, &run.RuleDetails); err != nil {
		return run, fmt.Errorf("decode IQ benchmark rule details: %w", err)
	}
	if err := json.Unmarshal(judgeDimensions, &run.JudgeDimensions); err != nil {
		return run, fmt.Errorf("decode IQ benchmark judge dimensions: %w", err)
	}
	return run, nil
}

func (r *IQTestRepository) CreateRun(ctx context.Context, run *domain.IQTestRun) error {
	return createIQTestRun(ctx, r.db, run)
}

func (r *IQTestRepository) CreateBatchRuns(ctx context.Context, runs []domain.IQTestRun) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i := range runs {
		if err := createIQTestRun(ctx, tx, &runs[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type iqTestRunInserter interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func createIQTestRun(ctx context.Context, db iqTestRunInserter, run *domain.IQTestRun) error {
	cols, values := "", ""
	args := []any{
		run.BatchID, run.TriggerSource, run.ScheduleID, run.PromptID, iqTestJSONObject(run.PromptSnapshot),
		run.TargetType, run.GroupID, run.AccountID, run.RequestedModel}
	if d := run.Decision; d != nil {
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		cols, values = ",iq_context,iq_due_at,quarantine_id", ",$10::jsonb,$11,NULLIF($12::bigint,0)"
		args = append(args, string(raw), d.DueAt, d.QuarantineID)
	} else if run.ScheduledAt != nil {
		cols, values = ",iq_due_at", ",$10"
		args = append(args, run.ScheduledAt)
	}
	err := db.QueryRowContext(ctx, `INSERT INTO iq_test_runs
		(batch_id,trigger_source,schedule_id,prompt_id,prompt_snapshot,target_type,group_id,account_id,requested_model`+cols+`)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7,$8,$9`+values+`)
		RETURNING id,status,started_at,created_at`, args...).
		Scan(&run.ID, &run.Status, &run.StartedAt, &run.CreatedAt)
	if err == nil {
		run.JudgeStatus = domain.IQTestJudgeSkipped
		run.RuleDetails = []domain.IQTestRuleDetail{}
		run.JudgeDimensions = map[string]float64{}
	}
	return iqTestRepoError(err)
}

func (r *IQTestRepository) FinishRun(ctx context.Context, run *domain.IQTestRun) error {
	ruleDetails, err := iqTestRuleDetailsJSON(run.RuleDetails)
	if err != nil {
		return err
	}
	err = r.db.QueryRowContext(ctx, `UPDATE iq_test_runs SET
		account_id=$2,resolved_model=$3,status=$4,response_text=$5,thinking_text=$6,extracted_artifact=$7,
		artifact_mime=$8,format_valid=$9,latency_ms=$10,first_token_ms=$11,output_chars=$12,error_message=$13,
		finished_at=COALESCE($14,NOW()),rule_score=$15,rule_details=$16::jsonb,auto_score=$17,auto_verdict=NULLIF($18,''),
		judge_status=COALESCE(NULLIF($19,''),'skipped'),baseline_score=$20,baseline_delta=$21,degradation_reason=$22
		WHERE id=$1 AND status='running' AND $4 IN ('success','failed','timeout') RETURNING finished_at`,
		run.ID, run.AccountID, run.ResolvedModel, run.Status, run.ResponseText, run.ThinkingText,
		run.ExtractedArtifact, run.ArtifactMIME, run.FormatValid, run.LatencyMS, run.FirstTokenMS,
		run.OutputChars, run.ErrorMessage, run.FinishedAt, run.RuleScore, ruleDetails, run.AutoScore, run.AutoVerdict,
		run.JudgeStatus, run.BaselineScore, run.BaselineDelta, run.DegradationReason).Scan(&run.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrIQTestConflict
	}
	return iqTestRepoError(err)
}

func (r *IQTestRepository) GetRun(ctx context.Context, id int64) (*domain.IQTestRun, error) {
	run, err := scanIQTestRun(r.db.QueryRowContext(ctx, `SELECT `+iqTestRunColumns+` FROM iq_test_runs WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *IQTestRepository) ListRuns(ctx context.Context, f domain.IQTestRunFilter) ([]domain.IQTestRun, int64, error) {
	page := min(max(f.Page, 1), 1_000_000)
	size := min(f.PageSize, 100)
	if size < 1 {
		size = 20
	}
	where := ` FROM iq_test_runs WHERE TRUE`
	args := make([]any, 0, 10)
	add := func(column string, value any) {
		args = append(args, value)
		where += fmt.Sprintf(" AND %s=$%d", column, len(args))
	}
	if f.GroupID > 0 {
		add("group_id", f.GroupID)
	}
	if f.AccountID > 0 {
		add("account_id", f.AccountID)
	}
	if f.PromptID > 0 {
		add("prompt_id", f.PromptID)
	}
	if f.Model != "" {
		add("requested_model", f.Model)
	}
	if f.Status != "" {
		add("status", f.Status)
	}
	if f.AdminVerdict != "" {
		add("admin_verdict", f.AdminVerdict)
	}
	if f.AutoVerdict != "" {
		add("auto_verdict", f.AutoVerdict)
	}
	if f.ScheduleID > 0 {
		add("schedule_id", f.ScheduleID)
	}
	if f.QuarantineID > 0 {
		add("quarantine_id", f.QuarantineID)
	}
	if f.BatchID != "" {
		add("batch_id", f.BatchID)
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var total int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * size
	query := `SELECT ` + iqTestRunColumns + where +
		fmt.Sprintf(" ORDER BY created_at DESC,id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	rows, err := tx.QueryContext(ctx, query, append(args, size, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.IQTestRun, 0, size)
	for rows.Next() {
		run, err := scanIQTestRun(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (r *IQTestRepository) ListRunsByBatch(ctx context.Context, batchID string) ([]domain.IQTestRun, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+iqTestRunColumns+`
		FROM iq_test_runs WHERE batch_id=$1 ORDER BY created_at,id`, batchID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.IQTestRun, 0, 6)
	for rows.Next() {
		run, err := scanIQTestRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (r *IQTestRepository) ReviewRun(ctx context.Context, id int64, review domain.IQTestReview) (*domain.IQTestRun, error) {
	run, err := scanIQTestRun(r.db.QueryRowContext(ctx, `UPDATE iq_test_runs AS r SET
		admin_verdict=CASE WHEN $2::text IS NULL THEN admin_verdict ELSE NULLIF($2,'') END,
		admin_note=COALESCE($3,admin_note),is_public=COALESCE($4,is_public)
		WHERE id=$1 AND (NOT COALESCE($4::boolean,FALSE) OR (
			r.target_type='group' AND r.status='success' AND r.finished_at IS NOT NULL
			AND EXISTS (SELECT 1 FROM groups g WHERE g.id=r.group_id AND g.deleted_at IS NULL)
			AND EXISTS (SELECT 1 FROM iq_test_prompts p WHERE p.id=r.prompt_id AND p.allow_public=TRUE)
		)) RETURNING `+iqTestRunColumns, id, review.AdminVerdict, review.AdminNote, review.IsPublic))
	if errors.Is(err, domain.ErrIQTestNotFound) && review.IsPublic != nil && *review.IsPublic {
		var exists bool
		if err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM iq_test_runs WHERE id=$1)`, id).Scan(&exists); err != nil {
			return nil, err
		}
		if exists {
			return nil, domain.ErrIQTestNotPublishable
		}
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *IQTestRepository) DeleteRun(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM iq_test_runs WHERE id=$1`, id)
	return iqTestRowsAffected(res, err, domain.ErrIQTestNotFound)
}

// ListPublicGroupRuns checks both current and at-run consent before projecting artwork.
// The caller must still enforce feature switches and requester access to the group.
func (r *IQTestRepository) ListPublicGroupRuns(ctx context.Context, groupID int64, model string, promptID int64, limit int) ([]domain.IQTestPublicRun, error) {
	const showArtifact = `p.public_show_artifact AND r.prompt_snapshot @> '{"public_show_artifact":true}'::jsonb
		AND r.format_valid AND r.artifact_mime IN ('image/svg+xml','text/html')`
	rows, err := r.db.QueryContext(ctx, `WITH eligible AS (`+iqPublicEligible+`
		AND r.requested_model=$2 AND r.prompt_id=$3)
		SELECT r.id,r.group_id,r.prompt_id,p.name,r.requested_model,
		CASE WHEN `+showArtifact+` THEN r.extracted_artifact ELSE '' END,
		CASE WHEN `+showArtifact+` THEN r.artifact_mime ELSE '' END,r.format_valid,r.latency_ms,r.first_token_ms,r.output_chars,
		COALESCE(r.admin_verdict,''),r.finished_at
		FROM eligible k JOIN iq_test_runs r ON r.id=k.id
		JOIN iq_test_prompts p ON p.id=r.prompt_id
		ORDER BY r.finished_at DESC,r.id DESC LIMIT $4`, pq.Array([]int64{groupID}), model, promptID, min(max(limit, 1), 100))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.IQTestPublicRun{}
	for rows.Next() {
		var run domain.IQTestPublicRun
		if err := rows.Scan(&run.ID, &run.GroupID, &run.PromptID, &run.PromptName, &run.RequestedModel,
			&run.ExtractedArtifact, &run.ArtifactMIME, &run.FormatValid, &run.LatencyMS, &run.FirstTokenMS,
			&run.OutputChars, &run.AdminVerdict, &run.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func iqTestJSONObject(data []byte) string {
	if len(data) == 0 {
		return "{}"
	}
	return string(data)
}

func iqTestRowsAffected(res sql.Result, err, emptyErr error) error {
	if err != nil {
		return iqTestRepoError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return emptyErr
	}
	return nil
}

func iqTestRepoError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrIQTestNotFound
	}
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23505") {
		return domain.ErrIQTestConflict
	}
	return err
}
