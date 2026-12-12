package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const iqQColumns = `q.id,q.cycle_id,q.scope,q.account_id,a.name,q.group_id,q.schedule_id,q.source_run_id,q.snapshot,q.status,
 q.reason,q.consecutive_passes,q.next_run_at,q.last_run_id,q.last_score,q.created_at,q.released_at,
 a.iq_manual_override,a.schedulable,q.deadline,q.active_run_id,
 COALESCE((SELECT CASE WHEN m.status='sending' THEN 'pending' ELSE m.status END FROM iq_quarantine_mail m
 WHERE m.cycle_id=q.cycle_id AND m.status<>'cancelled'
 ORDER BY (m.event='released') DESC, CASE m.status WHEN 'failed' THEN 0 WHEN 'unknown' THEN 1 WHEN 'retry' THEN 2 WHEN 'sent' THEN 4 ELSE 3 END,m.id DESC LIMIT 1),'')`
const iqQFrom = ` FROM iq_test_quarantines q JOIN accounts a ON a.id=q.account_id WHERE a.deleted_at IS NULL`
const iqLive = `status IN ('active','paused','manual')`

func scanIQQuarantine(row iqTestScanner) (domain.IQQuarantine, error) {
	var q domain.IQQuarantine
	var raw []byte
	err := row.Scan(&q.ID, &q.CycleID, &q.Scope, &q.AccountID, &q.AccountName, &q.GroupID, &q.ScheduleID, &q.SourceRunID, &raw, &q.Status,
		&q.Reason, &q.ConsecutivePasses, &q.NextRunAt, &q.LastRunID, &q.LastScore, &q.CreatedAt, &q.ReleasedAt, &q.ManualOverride, &q.Schedulable, &q.Deadline, &q.ActiveRunID, &q.MailStatus)
	if err != nil {
		return q, iqTestRepoError(err)
	}
	if err = json.Unmarshal(raw, &q.Snapshot); err != nil {
		return q, err
	}
	x := q.Snapshot
	q.ScheduleName, q.GroupName, q.ModelID = x.ScheduleName, x.GroupName, x.ModelID
	q.PromptName, q.PromptID = x.Prompt.Name, x.Prompt.ID
	q.Score, q.BaselineScore = x.Score, x.BaselineScore
	q.SpareCount = x.SpareCount
	q.RecoveryPasses, q.RecoveryCron = x.Policy.RecoveryPasses, x.Policy.RecoveryCron
	return q, nil
}

func (r *IQTestRepository) GetIQQuarantine(ctx context.Context, id int64) (*domain.IQQuarantine, error) {
	q, err := scanIQQuarantine(r.db.QueryRowContext(ctx, "SELECT "+iqQColumns+iqQFrom+" AND q.id=$1", id))
	return &q, err
}

func (r *IQTestRepository) ListIQQuarantines(ctx context.Context, f domain.IQQuarantineFilter) ([]domain.IQQuarantine, int64, error) {
	where := iqQFrom + ` AND ($1::bigint=0 OR q.account_id=$1) AND ($2::bigint=0 OR q.group_id=$2) AND ($3::text='' OR q.status=$3)`
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+where, f.AccountID, f.GroupID, f.Status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+iqQColumns+where+`
 ORDER BY (q.status IN ('active','paused','manual')) DESC,q.id DESC LIMIT $4 OFFSET $5`, f.AccountID, f.GroupID, f.Status, f.PageSize, (f.Page-1)*f.PageSize)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []domain.IQQuarantine{}
	for rows.Next() {
		q, err := scanIQQuarantine(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, q)
	}
	return items, total, rows.Err()
}

func iqRowIDs(ctx context.Context, db *sql.DB, query string) ([]int64, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

const iqFinal = `iq_context IS NOT NULL AND iq_processed_at IS NULL AND status<>'running' AND judge_status NOT IN ('running','pending')`

func (r *IQTestRepository) IQPendingDecisions(ctx context.Context) ([]int64, error) {
	// Reconcile jobs orphaned during shutdown. Never infer a usable score from them.
	if _, err := r.db.ExecContext(ctx, `UPDATE iq_test_runs SET
  status=CASE WHEN status='running' THEN 'timeout' ELSE status END,
  finished_at=COALESCE(finished_at,NOW()),
  judge_status=CASE WHEN judge_status IN ('pending','running') THEN 'failed' ELSE judge_status END
  WHERE iq_context IS NOT NULL AND iq_processed_at IS NULL AND started_at<NOW()-INTERVAL '20 minutes'
  AND (status='running' OR judge_status IN ('pending','running'))`); err != nil {
		return nil, err
	}
	return iqRowIDs(ctx, r.db, "SELECT id FROM iq_test_runs WHERE "+iqFinal+" ORDER BY id LIMIT 100")
}

func (r *IQTestRepository) IQDecisionContext(ctx context.Context, id int64) (*domain.IQDecisionContext, error) {
	var data []byte
	if err := r.db.QueryRowContext(ctx, "SELECT iq_context FROM iq_test_runs WHERE id=$1 AND "+iqFinal, id).Scan(&data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var d domain.IQDecisionContext
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("read IQ decision: %w", err)
	}
	return &d, nil
}

func (r *IQTestRepository) IQBaselineComparable(ctx context.Context, run *domain.IQTestRun) (bool, error) {
	// Use the very history used by L3. Older rows without a verified judge profile cannot justify a relative drop.
	// Disclosure preferences and an edit timestamp never affect scoring.
	const displayFields = `ARRAY['updated_at','allow_public','public_show_prompt','public_show_response',
 'public_show_artifact','public_show_explanation']::text[]`
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*)>=3 AND COALESCE(bool_and(
 (prompt_snapshot - `+displayFields+`) = ($6::jsonb - `+displayFields+`) AND resolved_model=$7 AND NOT iq_rejudged
 AND CASE WHEN $8::bigint>0 THEN judge_status='completed'
 AND COALESCE(iq_context->>'JudgeID','')=$8::bigint::text AND COALESCE(iq_context->>'JudgeModel','')=$9
 AND COALESCE(iq_context->>'JudgeEffort','')=$10 ELSE judge_status='skipped' END),FALSE)
 FROM (SELECT * FROM iq_test_runs WHERE target_type='group' AND status='success' AND auto_score IS NOT NULL
 AND group_id=$1 AND requested_model=$2 AND prompt_id=$3 AND (finished_at,id)<($4,$5)
 ORDER BY finished_at DESC,id DESC LIMIT 7) hist`, run.GroupID, run.RequestedModel, run.PromptID, run.FinishedAt, run.ID, string(run.PromptSnapshot), run.ResolvedModel, run.Decision.JudgeID, run.Decision.JudgeModel, run.Decision.JudgeEffort).Scan(&ok)
	return ok, err
}

func (r *IQTestRepository) IQDueRecoveries(ctx context.Context) ([]int64, error) {
	return iqRowIDs(ctx, r.db, `SELECT q.id FROM iq_test_quarantines q JOIN accounts a ON a.id=q.account_id
 WHERE q.status='active' AND a.deleted_at IS NULL AND NOT a.iq_manual_override
 AND ((q.scope='account' AND a.iq_quarantined)
   OR (q.scope='group' AND a.iq_quarantined_group_ids @> jsonb_build_array(q.group_id)))
 AND (q.next_run_at<=NOW() OR q.deadline<=NOW()) AND (q.lease_until IS NULL OR q.lease_until<=NOW())
 ORDER BY q.next_run_at,q.id LIMIT 50`)
}
