package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func insertTimeoutEvent(ctx context.Context, tx *sql.Tx, e service.TimeoutEvent, caseID, actor int64, counted bool) (int64, error) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO group_timeout_events
        (group_id,account_id,revision,kind,model,effort,phase,reason,elapsed_ms,cost,at,
         request_id,attempt_id,next_account_id,case_id,actor,counted)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULLIF($15::bigint,0),$16,$17)
        ON CONFLICT DO NOTHING RETURNING id`, e.GroupID, e.AccountID, e.Revision, e.Kind, e.Model, e.Effort,
		e.Phase, e.Reason, e.ElapsedMS, e.Cost, e.At, e.RequestID, e.AttemptID, e.NextAccountID, caseID, actor, counted).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (r *timeoutStore) Record(ctx context.Context, e service.TimeoutEvent) (*service.TimeoutRecord, error) {
	if e.RequestID == "" {
		return nil, service.ErrTimeoutInvalid
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	switch e.Kind {
	case "success":
		// A single indexed read for ordinary traffic. The transaction below
		// rechecks the first real response under the same lock as timeouts.
		var pending bool
		err := r.db.QueryRowContext(ctx, `SELECT released_at IS NOT NULL AND followup_event_id IS NULL
            AND reason IN ('recovered','manual_release') FROM group_timeout_cases
            WHERE group_id=$1 AND account_id=$2 ORDER BY id DESC LIMIT 1`, e.GroupID, e.AccountID).Scan(&pending)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil || !pending {
			return nil, err
		}
	case "timeout", "switch", "saved", "blocked":
	default:
		return nil, service.ErrTimeoutInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Serialize only attempts for the same actual binding, including the
	// very first timeout when no case row exists yet.
	var accountID int64
	err = tx.QueryRowContext(ctx, `SELECT account_id FROM account_groups
        WHERE group_id=$1 AND account_id=$2 FOR UPDATE`, e.GroupID, e.AccountID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := timeoutPolicy(ctx, tx, e.GroupID, " FOR SHARE")
	if err != nil || !p.Enabled || e.Revision != p.Revision {
		return nil, err
	}
	if e.Kind != "timeout" && e.Kind != "success" {
		var caseID int64
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(case_id,0) FROM group_timeout_events
            WHERE group_id=$1 AND account_id=$2 AND request_id=$3 AND kind='timeout'`,
			e.GroupID, e.AccountID, e.RequestID).Scan(&caseID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if _, err = insertTimeoutEvent(ctx, tx, e, caseID, 0, false); err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}
	c, err := recordTimeoutResult(ctx, tx, p, e)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return c, nil
}

// At is the upstream attempt's start, not the time its result was persisted.
// Late results cannot contribute to another round or become its first success.
func recordTimeoutResult(ctx context.Context, tx *sql.Tx, p service.TimeoutPolicy, e service.TimeoutEvent) (*service.TimeoutRecord, error) {
	var latest int64
	var released *time.Time
	var followup, recovered bool
	err := tx.QueryRowContext(ctx, `SELECT id,released_at,followup_event_id IS NULL AND reason IN ('recovered','manual_release'),
        reason='recovered' FROM group_timeout_cases WHERE group_id=$1 AND account_id=$2
        ORDER BY id DESC LIMIT 1 FOR UPDATE`, e.GroupID, e.AccountID).Scan(&latest, &released, &followup, &recovered)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if released != nil && !e.At.After(*released) {
		return nil, nil
	}
	if e.Kind == "success" && !followup {
		return nil, nil
	}
	count := e.Kind == "timeout" && p.Allows(e.AccountID) && (latest == 0 || released != nil)
	id, err := insertTimeoutEvent(ctx, tx, e, 0, 0, count)
	if err != nil || id == 0 {
		return nil, err
	}
	if followup {
		_, err = tx.ExecContext(ctx, `UPDATE group_timeout_cases SET followup_event_id=$2 WHERE id=$1`, latest, id)
		if err != nil {
			return nil, err
		}
	}
	if !count {
		return nil, nil
	}
	// Start times gate stale work. The sliding window measures when each
	// timeout actually occurred, even for limits longer than the window.
	var failures int
	var since time.Time
	err = tx.QueryRowContext(ctx, `SELECT count(*),statement_timestamp()-$3::int*interval '1 minute'
        FROM group_timeout_events WHERE group_id=$1 AND account_id=$2 AND counted AND case_id IS NULL
        AND at+elapsed_ms*interval '1 millisecond'>=statement_timestamp()-$3::int*interval '1 minute'`,
		e.GroupID, e.AccountID, p.WindowMinutes).Scan(&failures, &since)
	if err != nil || failures < p.Threshold {
		return nil, err
	}
	if p.MinAvailable > 0 {
		return &service.TimeoutRecord{Review: &service.TimeoutReview{Event: e, EventID: id, LatestCase: latest}}, nil
	}
	c, err := startTimeoutCase(ctx, tx, p, e, failures, since, recovered)
	if err != nil {
		return nil, err
	}
	return &service.TimeoutRecord{Case: c}, nil
}

func startTimeoutCase(ctx context.Context, tx *sql.Tx, p service.TimeoutPolicy, e service.TimeoutEvent, failures int, since time.Time, relapse bool) (*service.TimeoutCase, error) {
	status, reason := "active", "threshold"
	if p.RecoveryMode == "manual" {
		status, reason = "manual", "manual_mode"
	}
	var id int64
	var started time.Time
	err := tx.QueryRowContext(ctx, `INSERT INTO group_timeout_cases
        (group_id,account_id,model,effort,status,reason,failures,required_passes,relapse)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id,started_at`,
		e.GroupID, e.AccountID, e.Model, e.Effort, status, reason, failures, max(1, p.Passes), relapse).Scan(&id, &started)
	if err != nil {
		return nil, err
	}
	if status == "active" {
		next, err := timeoutFirstProbe(p, started)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE group_timeout_cases SET next_at=$2,
            deadline=started_at+$3::int*interval '1 minute' WHERE id=$1`, id, next, p.MaxMinutes)
		if err != nil {
			return nil, err
		}
	}
	// Associate all triggering requests, including any switches that already
	// completed. Later switch outcomes look up the same request's timeout.
	_, err = tx.ExecContext(ctx, `WITH triggers AS (
        UPDATE group_timeout_events SET counted=false,
            case_id=CASE WHEN at+elapsed_ms*interval '1 millisecond'>=$4 THEN $3::bigint END
        WHERE group_id=$1 AND account_id=$2 AND counted AND case_id IS NULL RETURNING request_id,case_id
    ) UPDATE group_timeout_events e SET case_id=$3 FROM triggers t
        WHERE t.case_id=$3 AND e.group_id=$1 AND e.account_id=$2 AND e.request_id=t.request_id
        AND e.kind IN ('switch','saved','blocked') AND e.case_id IS NULL`, e.GroupID, e.AccountID, id, since)
	if err != nil {
		return nil, err
	}
	c, err := scanTimeoutCase(tx.QueryRowContext(ctx, timeoutSelect+" WHERE c.id=$1", id))
	if err != nil {
		return nil, err
	}
	if err = timeoutTransition(ctx, tx, &c, p.Revision, "isolated", 0); err != nil {
		return nil, err
	}
	return &c, nil
}
