package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const timeoutSelect = `SELECT c.id,c.group_id,c.account_id,g.name,a.name,c.model,c.effort,c.status,c.reason,
    c.failures,c.passes,c.required_passes,c.probes,c.started_at,c.next_at,c.released_at,c.last_ms,c.version
    FROM group_timeout_cases c JOIN groups g ON g.id=c.group_id JOIN accounts a ON a.id=c.account_id`

func scanTimeoutCase(row rowScanner) (service.TimeoutCase, error) {
	var c service.TimeoutCase
	err := row.Scan(&c.ID, &c.GroupID, &c.AccountID, &c.GroupName, &c.AccountName, &c.Model, &c.Effort, &c.Status, &c.Reason,
		&c.Failures, &c.Passes, &c.RequiredPasses, &c.Probes, &c.StartedAt, &c.NextAt, &c.ReleasedAt, &c.LastMS, &c.Version)
	if errors.Is(err, sql.ErrNoRows) {
		err = service.ErrTimeoutNotFound
	}
	return c, err
}

func timeoutCases(ctx context.Context, db dbExec, where string, args ...any) ([]service.TimeoutCase, error) {
	rows, err := db.QueryContext(ctx, timeoutSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cases := []service.TimeoutCase{}
	for rows.Next() {
		c, err := scanTimeoutCase(rows)
		if err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, rows.Err()
}

// Statistics cover the selected bindings, independent of case status and page.
// Denied bindings and switches below the threshold have no case to join against.
func (r *timeoutStore) List(ctx context.Context, f service.TimeoutFilter) ([]service.TimeoutCase, int64, service.TimeoutStats, error) {
	var stats service.TimeoutStats
	var total int64
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, stats, err
	}
	defer func() { _ = tx.Rollback() }()
	const filter = ` WHERE ($1::bigint=0 OR c.group_id=$1) AND ($2::bigint=0 OR c.account_id=$2)`
	err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE $3::text='' OR status=$3),
        count(*) FILTER(WHERE released_at IS NULL),count(*) FILTER(WHERE reason='recovered'),
        count(*) FILTER(WHERE relapse) FROM group_timeout_cases c`+filter, f.GroupID, f.AccountID, f.Status).
		Scan(&total, &stats.Isolated, &stats.Recovered, &stats.Relapses)
	if err != nil {
		return nil, 0, stats, err
	}
	err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE kind='timeout'),count(*) FILTER(WHERE kind='switch'),
        count(*) FILTER(WHERE kind='saved'),
        count(*) FILTER(WHERE kind='isolation_skipped' AND reason='min_available'),
        count(*) FILTER(WHERE kind='isolation_skipped' AND reason='capacity_unknown'),COALESCE(sum(cost) FILTER(WHERE kind IN ('probe_pass','probe_fail')),0)
        FROM group_timeout_events c`+filter, f.GroupID, f.AccountID).
		Scan(&stats.Timeouts, &stats.Switches, &stats.Saved, &stats.ProtectedCount, &stats.CapacityUnknownCount, &stats.ProbeCost)
	if err != nil {
		return nil, 0, stats, err
	}
	if f.PageSize <= 0 {
		f.PageSize = 20
	}
	cases, err := timeoutCases(ctx, tx, filter+` AND ($3::text='' OR c.status=$3)
        ORDER BY (c.released_at IS NULL) DESC,c.id DESC LIMIT $4 OFFSET $5`,
		f.GroupID, f.AccountID, f.Status, f.PageSize, (max(1, f.Page)-1)*f.PageSize)
	if err != nil {
		return nil, 0, stats, err
	}
	return cases, total, stats, tx.Commit()
}

func (r *timeoutStore) Get(ctx context.Context, id int64) (*service.TimeoutCase, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := scanTimeoutCase(tx.QueryRowContext(ctx, timeoutSelect+" WHERE c.id=$1", id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT group_id,account_id,revision,attempt_id,next_account_id,request_id,
        kind,model,effort,phase,reason,elapsed_ms,cost,at FROM group_timeout_events
        WHERE case_id=$1 OR id=(SELECT followup_event_id FROM group_timeout_cases WHERE id=$1)
        ORDER BY at,id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var e service.TimeoutEvent
		if err = rows.Scan(&e.GroupID, &e.AccountID, &e.Revision, &e.AttemptID, &e.NextAccountID, &e.RequestID,
			&e.Kind, &e.Model, &e.Effort, &e.Phase, &e.Reason, &e.ElapsedMS, &e.Cost, &e.At); err != nil {
			return nil, err
		}
		c.Events = append(c.Events, e)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return &c, tx.Commit()
}

func (r *timeoutStore) Due(ctx context.Context, limit int) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM group_timeout_cases
        WHERE status='active' AND LEAST(next_at,deadline)<=NOW()
          AND (lease_until IS NULL OR lease_until<=NOW())
        ORDER BY LEAST(next_at,deadline),id LIMIT $1`, limit)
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
