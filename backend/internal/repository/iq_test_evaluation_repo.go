package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

func iqTestRuleDetailsJSON(details []domain.IQTestRuleDetail) (string, error) {
	if details == nil {
		return "[]", nil
	}
	data, err := json.Marshal(details)
	return string(data), err
}

func (r *IQTestRepository) QueueJudge(ctx context.Context, id int64) (*domain.IQTestRun, error) {
	run, err := scanIQTestRun(r.db.QueryRowContext(ctx, `UPDATE iq_test_runs SET judge_status='pending',judge_error='',iq_rejudged=true
		WHERE id=$1 AND status='success' AND judge_status NOT IN ('pending','running')
		RETURNING `+iqTestRunColumns, id))
	if err == nil {
		return &run, nil
	}
	if !errors.Is(err, domain.ErrIQTestNotFound) {
		return nil, err
	}
	var status string
	if err := r.db.QueryRowContext(ctx, `SELECT status FROM iq_test_runs WHERE id=$1`, id).Scan(&status); err != nil {
		return nil, iqTestRepoError(err)
	}
	if status != domain.IQTestStatusSuccess {
		return nil, domain.ErrIQTestNotSuccessful
	}
	return nil, domain.ErrIQTestConflict
}

func (r *IQTestRepository) StartJudge(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE iq_test_runs SET judge_status='running'
		WHERE id=$1 AND status='success' AND judge_status='pending'`, id)
	return iqTestRowsAffected(res, err, domain.ErrIQTestConflict)
}

func (r *IQTestRepository) FinishJudge(ctx context.Context, run *domain.IQTestRun) error {
	switch run.JudgeStatus {
	case domain.IQTestJudgeFailed:
		res, err := r.db.ExecContext(ctx, `UPDATE iq_test_runs SET judge_status='failed',judge_error=$2
			WHERE id=$1 AND status='success' AND judge_status IN ('pending','running')`, run.ID, run.JudgeError)
		return iqTestRowsAffected(res, err, domain.ErrIQTestConflict)
	case domain.IQTestJudgeCompleted:
		return r.completeJudge(ctx, run)
	default:
		return domain.ErrIQTestConflict
	}
}

func (r *IQTestRepository) completeJudge(ctx context.Context, run *domain.IQTestRun) error {
	ruleDetails, err := iqTestRuleDetailsJSON(run.RuleDetails)
	if err != nil {
		return err
	}
	dimensions := "{}"
	if run.JudgeDimensions != nil {
		encoded, err := json.Marshal(run.JudgeDimensions)
		if err != nil {
			return fmt.Errorf("encode IQ benchmark judge dimensions: %w", err)
		}
		dimensions = string(encoded)
	}
	res, err := r.db.ExecContext(ctx, `UPDATE iq_test_runs SET judge_status='completed',judge_error='',
		judge_score=$2,judge_summary=$3,judge_model=$4,judge_dimensions=$5::jsonb,
		rule_score=$6,rule_details=$7::jsonb,auto_score=$8,auto_verdict=NULLIF($9,''),
		baseline_score=$10,baseline_delta=$11,degradation_reason=$12
		WHERE id=$1 AND status='success' AND judge_status='running'`, run.ID, run.JudgeScore,
		run.JudgeSummary, run.JudgeModel, dimensions, run.RuleScore, ruleDetails, run.AutoScore, run.AutoVerdict,
		run.BaselineScore, run.BaselineDelta, run.DegradationReason)
	return iqTestRowsAffected(res, err, domain.ErrIQTestConflict)
}

func (r *IQTestRepository) ListBaselineScores(ctx context.Context, run *domain.IQTestRun) ([]float64, error) {
	// Without a persistent prompt ID, a run cannot be associated with comparable history.
	if run.TargetType != domain.IQTestTargetGroup || run.GroupID == nil || run.PromptID == nil || run.FinishedAt == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT auto_score FROM iq_test_runs
		WHERE target_type='group' AND status='success' AND auto_score IS NOT NULL
			AND group_id=$1 AND requested_model=$2 AND prompt_id=$3
			AND (finished_at,id)<($4,$5) AND id<>$5
		ORDER BY finished_at DESC,id DESC LIMIT 7`, *run.GroupID, run.RequestedModel, *run.PromptID, *run.FinishedAt, run.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	scores := make([]float64, 0, 7)
	for rows.Next() {
		var score float64
		if err := rows.Scan(&score); err != nil {
			return nil, err
		}
		scores = append(scores, score)
	}
	return scores, rows.Err()
}

func (r *IQTestRepository) ListOverviewRuns(ctx context.Context) ([]domain.IQTestOverviewRun, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT group_id,requested_model,prompt_id,prompt_name,id,auto_score,admin_verdict,
		auto_verdict,baseline_delta,finished_at FROM (
			SELECT group_id,requested_model,prompt_id,COALESCE(prompt_snapshot->>'name','') AS prompt_name,id,auto_score,
				COALESCE(admin_verdict,'') AS admin_verdict,COALESCE(auto_verdict,'') AS auto_verdict,baseline_delta,finished_at,
				ROW_NUMBER() OVER (PARTITION BY group_id,requested_model,prompt_id ORDER BY finished_at DESC,id DESC) AS rank
			FROM iq_test_runs WHERE target_type='group' AND group_id IS NOT NULL AND prompt_id IS NOT NULL
				AND status='success' AND finished_at IS NOT NULL
		) recent WHERE rank<=10 ORDER BY group_id,requested_model,prompt_id,rank`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	runs := []domain.IQTestOverviewRun{}
	for rows.Next() {
		var run domain.IQTestOverviewRun
		if err := rows.Scan(&run.GroupID, &run.RequestedModel, &run.PromptID, &run.PromptName, &run.ID, &run.AutoScore,
			&run.AdminVerdict, &run.AutoVerdict, &run.BaselineDelta, &run.FinishedAt); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}
