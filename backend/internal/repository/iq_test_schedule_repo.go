package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const iqTestScheduleColumns = `id,name,group_id,prompt_id,model_id,cron_expression,enabled,publish_to_public,
	max_results,last_run_at,next_run_at,COALESCE(last_status,''),created_by,created_at,updated_at,
	quarantine_policy,policy_revision,(SELECT COUNT(*) FROM iq_test_quarantines q
		WHERE q.schedule_id=iq_test_schedules.id AND q.status IN ('active','paused','manual'))`

func scanIQTestSchedule(row iqTestScanner) (domain.IQTestSchedule, error) {
	var s domain.IQTestSchedule
	var policy []byte
	err := row.Scan(&s.ID, &s.Name, &s.GroupID, &s.PromptID, &s.ModelID, &s.CronExpression,
		&s.Enabled, &s.PublishToPublic, &s.MaxResults, &s.LastRunAt, &s.NextRunAt, &s.LastStatus,
		&s.CreatedBy, &s.CreatedAt, &s.UpdatedAt, &policy, &s.Revision, &s.ActiveQuarantines)
	if err == nil && len(policy) != 0 {
		err = json.Unmarshal(policy, &s.Quarantine)
	}
	return s, iqTestRepoError(err)
}

func (r *IQTestRepository) ListSchedules(ctx context.Context, filter domain.IQTestScheduleFilter) ([]domain.IQTestSchedule, error) {
	where := " WHERE TRUE"
	args := make([]any, 0, 2)
	if filter.GroupID > 0 {
		args = append(args, filter.GroupID)
		where += " AND group_id=$1"
	}
	if filter.Enabled != nil {
		args = append(args, *filter.Enabled)
		where += fmt.Sprintf(" AND enabled=$%d", len(args))
	}
	return r.listIQTestSchedules(ctx, where+" ORDER BY id DESC", args...)
}

func (r *IQTestRepository) ListDueSchedules(ctx context.Context, now time.Time) ([]domain.IQTestSchedule, error) {
	return r.listIQTestSchedules(ctx,
		" WHERE enabled=TRUE AND next_run_at IS NOT NULL AND next_run_at <= $1 ORDER BY next_run_at,id", now)
}

func (r *IQTestRepository) listIQTestSchedules(ctx context.Context, clause string, args ...any) ([]domain.IQTestSchedule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+iqTestScheduleColumns+` FROM iq_test_schedules`+clause, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.IQTestSchedule{}
	for rows.Next() {
		schedule, err := scanIQTestSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, schedule)
	}
	return out, rows.Err()
}

func (r *IQTestRepository) GetSchedule(ctx context.Context, id int64) (*domain.IQTestSchedule, error) {
	s, err := scanIQTestSchedule(r.db.QueryRowContext(ctx,
		`SELECT `+iqTestScheduleColumns+` FROM iq_test_schedules WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *IQTestRepository) CreateSchedule(ctx context.Context, s *domain.IQTestSchedule) error {
	policy, err := json.Marshal(s.Quarantine)
	if err != nil {
		return err
	}
	err = r.db.QueryRowContext(ctx, `INSERT INTO iq_test_schedules
		(name,group_id,prompt_id,model_id,cron_expression,enabled,publish_to_public,max_results,next_run_at,created_by,quarantine_policy)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb)
		RETURNING id,created_at,updated_at`, s.Name, s.GroupID, s.PromptID, s.ModelID,
		s.CronExpression, s.Enabled, s.PublishToPublic, s.MaxResults, s.NextRunAt, s.CreatedBy, string(policy)).
		Scan(&s.ID, &s.CreatedAt, &s.UpdatedAt)
	return iqTestRepoError(err)
}

func (r *IQTestRepository) UpdateSchedule(ctx context.Context, s *domain.IQTestSchedule) error {
	policy, err := json.Marshal(s.Quarantine)
	if err != nil {
		return err
	}
	err = r.db.QueryRowContext(ctx, `UPDATE iq_test_schedules SET
		name=$2,group_id=$3,prompt_id=$4,model_id=$5,cron_expression=$6,enabled=$7,
		publish_to_public=$8,max_results=$9,next_run_at=$10,updated_at=NOW(),policy_revision=policy_revision+1,
		quarantine_policy=COALESCE(NULLIF($11::jsonb,'null'::jsonb), quarantine_policy)
		WHERE id=$1 RETURNING last_run_at,COALESCE(last_status,''),created_by,created_at,updated_at`,
		s.ID, s.Name, s.GroupID, s.PromptID, s.ModelID, s.CronExpression, s.Enabled,
		s.PublishToPublic, s.MaxResults, s.NextRunAt, string(policy)).
		Scan(&s.LastRunAt, &s.LastStatus, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt)
	return iqTestRepoError(err)
}

func (r *IQTestRepository) DeleteSchedule(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM iq_test_schedules WHERE id=$1`, id)
	return iqTestRowsAffected(res, err, domain.ErrIQTestNotFound)
}

func (r *IQTestRepository) UpdateScheduleAfterRun(ctx context.Context, id int64, lastRunAt time.Time, nextRunAt *time.Time, lastStatus string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE iq_test_schedules SET
		last_run_at=$2,next_run_at=$3,last_status=$4,updated_at=NOW() WHERE id=$1`,
		id, lastRunAt, nextRunAt, lastStatus)
	return iqTestRowsAffected(res, err, domain.ErrIQTestNotFound)
}

func (r *IQTestRepository) PruneScheduleRuns(ctx context.Context, scheduleID int64, keepCount int) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM iq_test_runs
		WHERE schedule_id=$1 AND id IN (SELECT id FROM iq_test_runs WHERE schedule_id=$1
			ORDER BY created_at DESC,id DESC OFFSET $2)
			AND (iq_context IS NULL OR iq_processed_at IS NOT NULL)
			AND NOT EXISTS (SELECT 1 FROM iq_test_quarantines q WHERE q.source_run_id=iq_test_runs.id AND q.status IN ('active','paused','manual'))`, scheduleID, keepCount)
	return iqTestRepoError(err)
}
