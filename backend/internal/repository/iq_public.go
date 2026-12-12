package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Only timer samples are eligible. "Run now" also uses trigger_source=scheduled
// but never reserves an iq_due_at. Apply every visibility gate before ranking.
const iqPublicEligible = `
 SELECT r.id,r.group_id,r.requested_model,r.prompt_id,r.finished_at
 FROM iq_test_runs r
 JOIN groups g ON g.id=r.group_id AND g.deleted_at IS NULL AND g.status='active'
 JOIN iq_test_prompts p ON p.id=r.prompt_id AND p.enabled AND p.allow_public
 JOIN iq_test_schedules s ON s.id=r.schedule_id AND s.publish_to_public
   AND s.group_id=r.group_id AND s.model_id=r.requested_model AND s.prompt_id=r.prompt_id
 WHERE r.group_id=ANY($1::bigint[]) AND r.is_public AND r.status='success' AND r.finished_at IS NOT NULL
 AND r.trigger_source='scheduled' AND r.target_type='group' AND r.iq_due_at IS NOT NULL
 AND r.prompt_snapshot @> '{"allow_public":true}'::jsonb`

// A scheduled protection policy alone is not evidence that an account was
// actually removed. Check the same live flags used by dispatch. Never project
// another group's quarantine, account identity or the internal cause.
const iqPublicBlock = `
 CASE WHEN q.status IN ('active','paused','manual') AND a.deleted_at IS NULL
  AND ((q.scope='account' AND a.iq_quarantined) OR
       (q.scope='group' AND a.iq_quarantined_group_ids @> jsonb_build_array(q.group_id)))
  THEN CASE WHEN q.status='active' AND q.active_run_id IS NOT NULL AND q.lease_until>NOW()
    THEN 'retesting' ELSE 'isolated' END
 END`

func (r *IQTestRepository) ReadIQPublic(ctx context.Context, ids []int64, f service.IQPublicFilter) ([]service.IQPublicRow, error) {
	if len(ids) == 0 {
		return []service.IQPublicRow{}, nil
	}
	args := []any{pq.Array(ids)}
	pick := "SELECT DISTINCT ON (group_id,requested_model,prompt_id) * FROM eligible ORDER BY group_id,requested_model,prompt_id,finished_at DESC,id DESC"
	eligible := iqPublicEligible
	seriesJoin, seriesBlock := "", ""
	switch {
	case f.RunID > 0:
		eligible += " AND r.id=$2"
		args = append(args, f.RunID)
		pick = "SELECT * FROM eligible"
	case f.GroupID > 0:
		eligible += " AND r.group_id=$2 AND r.requested_model=$3 AND r.prompt_id=$4"
		args = append(args, f.GroupID, f.Model, f.PromptID, min(max(f.Limit, 1), 24))
		pick = "SELECT * FROM eligible ORDER BY finished_at DESC,id DESC LIMIT $5"
	default:
		// An unrelated successful sample must not make an active protection vanish.
		// An unprotected new finding must never borrow a previous sample's shield.
		seriesJoin = ` LEFT JOIN (
   SELECT e.group_id,e.requested_model,e.prompt_id,MAX(` + iqPublicBlock + `) AS protection
   FROM eligible e JOIN iq_test_quarantines q ON q.source_run_id=e.id AND q.group_id=e.group_id
   JOIN accounts a ON a.id=q.account_id WHERE q.status IN ('active','paused','manual')
   GROUP BY e.group_id,e.requested_model,e.prompt_id
  ) active ON active.group_id=k.group_id AND active.requested_model=k.requested_model AND active.prompt_id=k.prompt_id `
		seriesBlock = `CASE WHEN COALESCE(NULLIF(r.admin_verdict,''),r.auto_verdict) IN ('normal','excellent') THEN active.protection END,`
	}
	// Project raw answers only for one authorized detail. No admin notes,
	// thinking, judge reasoning, account details or system prompt enter the DTO.
	detail := "false"
	if f.RunID > 0 {
		detail = "true"
	}
	query := `WITH eligible AS (` + eligible + `), picked AS (` + pick + `)
 SELECT r.id,r.group_id,r.prompt_id,r.requested_model,r.finished_at,r.iq_due_at,s.cron_expression,s.enabled,
 r.prompt_snapshot,r.format_valid,r.auto_score,COALESCE(r.auto_verdict,''),COALESCE(r.admin_verdict,''),r.judge_status,
 CASE WHEN r.iq_context->>'JudgeID'=r.account_id::text THEN NULL ELSE r.judge_score END,
 COALESCE(` + iqPublicBlock + `,` + seriesBlock + `
   CASE WHEN q.status='released' AND q.reason='auto_released' THEN 'recovered'
        WHEN q.status='released' AND q.reason='manual_released' THEN 'released'
        WHEN s.enabled AND s.quarantine_policy->>'mode'='auto' AND q.id IS NULL THEN 'enabled'
        WHEN s.enabled AND COALESCE(s.quarantine_policy->>'mode','off') IN ('observe','off') THEN 'monitoring'
        ELSE 'none' END),
 p.public_show_prompt,p.public_show_response,p.public_show_artifact,p.public_show_explanation,
 CASE WHEN ` + detail + ` AND p.public_show_response AND r.prompt_snapshot @> '{"public_show_response":true}' THEN r.response_text ELSE '' END,
 CASE WHEN ` + detail + ` AND p.public_show_artifact AND r.prompt_snapshot @> '{"public_show_artifact":true}' THEN r.extracted_artifact ELSE '' END,
 r.artifact_mime
 FROM picked k JOIN iq_test_runs r ON r.id=k.id
 JOIN iq_test_prompts p ON p.id=r.prompt_id
 JOIN iq_test_schedules s ON s.id=r.schedule_id
 LEFT JOIN iq_test_quarantines q ON q.source_run_id=r.id AND q.group_id=r.group_id AND q.account_id=r.account_id
 LEFT JOIN accounts a ON a.id=q.account_id ` + seriesJoin + `
 ORDER BY r.finished_at DESC,r.id DESC`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.IQPublicRow{}
	for rows.Next() {
		var x service.IQPublicRow
		var snapshot []byte
		if err := rows.Scan(&x.ID, &x.GroupID, &x.PromptID, &x.Model, &x.FinishedAt, &x.Due, &x.Cron, &x.ScheduleEnabled,
			&snapshot, &x.FormatValid, &x.Score, &x.AutoVerdict, &x.AdminVerdict, &x.JudgeStatus, &x.JudgeScore, &x.Protection,
			&x.ShowPrompt, &x.ShowResponse, &x.ShowArtifact, &x.ShowExplanation, &x.Response, &x.Artifact, &x.ArtifactMIME); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(snapshot, &x.Prompt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
