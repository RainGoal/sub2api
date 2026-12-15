package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/robfig/cron/v3"
)

func timeoutFirstProbe(p service.TimeoutPolicy, started time.Time) (*time.Time, error) {
	sched, err := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(p.RecoveryCron)
	if err != nil {
		return nil, service.ErrTimeoutInvalid
	}
	after := started.Add(time.Duration(p.CooldownMinutes) * time.Minute)
	if now := time.Now(); after.Before(now) {
		after = now
	}
	next := sched.Next(after.In(time.Local).Add(-time.Nanosecond))
	if next.IsZero() {
		return nil, service.ErrTimeoutInvalid
	}
	return &next, nil
}

func timeoutTransition(ctx context.Context, tx *sql.Tx, c *service.TimeoutCase, rev int64, kind string, actor int64) error {
	e := service.TimeoutEvent{GroupID: c.GroupID, AccountID: c.AccountID, Revision: rev, Kind: kind,
		Model: c.Model, Effort: c.Effort, Reason: c.Reason}
	_, err := insertTimeoutEvent(ctx, tx, e, c.ID, actor, false)
	return err
}

// All transitions invalidate the current lease, including an operator editing
// policy while a probe is running. They never update account-wide restrictions.
func writeTimeoutCase(ctx context.Context, tx *sql.Tx, c *service.TimeoutCase, p service.TimeoutPolicy, kind string, actor int64) error {
	if c.Status != "active" {
		c.NextAt = nil
	}
	err := tx.QueryRowContext(ctx, `UPDATE group_timeout_cases SET status=$2,reason=$3,passes=$4,probes=$5,
        next_at=$6,last_ms=$7,required_passes=$8,lease_until=NULL,version=version+1,
        released_at=CASE WHEN $2='released' THEN clock_timestamp() END,
        deadline=CASE WHEN $2='active' THEN started_at+$9::int*interval '1 minute' END
        WHERE id=$1 RETURNING version,released_at`, c.ID, c.Status, c.Reason, c.Passes, c.Probes,
		c.NextAt, c.LastMS, c.RequiredPasses, p.MaxMinutes).Scan(&c.Version, &c.ReleasedAt)
	if err != nil || kind == "" {
		return err
	}
	return timeoutTransition(ctx, tx, c, p.Revision, kind, actor)
}

type timeoutMutation func(*sql.Tx, *service.TimeoutCase, service.TimeoutPolicy, time.Time, bool) error

func (r *timeoutStore) change(ctx context.Context, id int64, apply timeoutMutation) (*service.TimeoutCase, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var groupID int64
	err = tx.QueryRowContext(ctx, `SELECT group_id FROM group_timeout_cases WHERE id=$1`, id).Scan(&groupID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrTimeoutNotFound
	}
	if err != nil {
		return nil, err
	}
	p, err := timeoutPolicy(ctx, tx, groupID, " FOR SHARE")
	if err != nil {
		return nil, err
	}
	c, err := scanTimeoutCase(tx.QueryRowContext(ctx, timeoutSelect+" WHERE c.id=$1 FOR UPDATE OF c", id))
	if err != nil {
		return nil, err
	}
	if c.ReleasedAt != nil || !p.Allows(c.AccountID) {
		return nil, service.ErrTimeoutConflict
	}
	var now time.Time
	var leased bool
	err = tx.QueryRowContext(ctx, `SELECT statement_timestamp(),COALESCE(lease_until>statement_timestamp(),false)
        FROM group_timeout_cases WHERE id=$1`, id).Scan(&now, &leased)
	if err != nil {
		return nil, err
	}
	if err = apply(tx, &c, p, now, leased); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *timeoutStore) Action(ctx context.Context, id int64, action string, actor int64) (*service.TimeoutCase, error) {
	return r.change(ctx, id, func(tx *sql.Tx, c *service.TimeoutCase, p service.TimeoutPolicy, now time.Time, _ bool) error {
		var kind string
		switch action {
		case "release":
			c.Status, c.Reason, kind = "released", "manual_release", "released"
		case "pause":
			if c.Status != "active" {
				return service.ErrTimeoutConflict
			}
			c.Status, c.Reason, kind = "paused", "paused", "paused"
		case "resume":
			if c.Status != "paused" || p.RecoveryMode != "auto" {
				return service.ErrTimeoutConflict
			}
			c.Status, c.Reason, kind = "active", "resumed", "resumed"
			next, err := timeoutFirstProbe(p, c.StartedAt)
			if err != nil {
				return err
			}
			c.NextAt = next
			if timeoutRecoveryExhausted(c, p, now) {
				c.Status, c.Reason, kind = "manual", "recovery_limit", "manual"
			}
		default:
			return service.ErrTimeoutInvalid
		}
		return writeTimeoutCase(ctx, tx, c, p, kind, actor)
	})
}

func timeoutRecoveryExhausted(c *service.TimeoutCase, p service.TimeoutPolicy, now time.Time) bool {
	return c.Probes >= p.MaxProbes || !now.Before(c.StartedAt.Add(time.Duration(p.MaxMinutes)*time.Minute))
}

func (r *timeoutStore) Claim(ctx context.Context, id int64, manual bool) (*service.TimeoutCase, error) {
	return r.change(ctx, id, func(tx *sql.Tx, c *service.TimeoutCase, p service.TimeoutPolicy, now time.Time, leased bool) error {
		if leased {
			return service.ErrTimeoutConflict
		}
		if !manual {
			if c.Status != "active" || p.RecoveryMode != "auto" {
				return service.ErrTimeoutConflict
			}
			if timeoutRecoveryExhausted(c, p, now) {
				c.Status, c.Reason = "manual", "recovery_limit"
				return writeTimeoutCase(ctx, tx, c, p, "manual", 0)
			}
			if c.NextAt == nil || c.NextAt.After(now) {
				return service.ErrTimeoutConflict
			}
		}
		// Allow the first-output budget, stream completion and settlement.
		seconds := int64(p.Limit(c.Effort)/time.Second) + 60
		return tx.QueryRowContext(ctx, `UPDATE group_timeout_cases SET
            lease_until=clock_timestamp()+$2::bigint*interval '1 second',version=version+1
            WHERE id=$1 RETURNING version`, c.ID, seconds).Scan(&c.Version)
	})
}

func (r *timeoutStore) Finish(ctx context.Context, claim service.TimeoutCase, e service.TimeoutEvent, next time.Time) (*service.TimeoutCase, error) {
	return r.change(ctx, claim.ID, func(tx *sql.Tx, c *service.TimeoutCase, p service.TimeoutPolicy, now time.Time, leased bool) error {
		if !leased || c.Version != claim.Version || c.GroupID != claim.GroupID || c.AccountID != claim.AccountID ||
			e.GroupID != 0 && e.GroupID != c.GroupID || e.AccountID != 0 && e.AccountID != c.AccountID ||
			e.Revision != 0 && e.Revision != p.Revision {
			return service.ErrTimeoutConflict
		}
		e.GroupID, e.AccountID, e.Revision = c.GroupID, c.AccountID, p.Revision
		if e.Model == "" {
			e.Model = c.Model
		}
		if e.Effort == "" {
			e.Effort = c.Effort
		}
		kind, err := applyTimeoutResult(c, p, e, next, now)
		if err != nil {
			return err
		}
		if _, err = insertTimeoutEvent(ctx, tx, e, c.ID, 0, false); err != nil {
			return err
		}
		return writeTimeoutCase(ctx, tx, c, p, kind, 0)
	})
}

func applyTimeoutResult(c *service.TimeoutCase, p service.TimeoutPolicy, e service.TimeoutEvent, next, now time.Time) (string, error) {
	c.Reason = e.Reason
	if c.Reason == "" {
		c.Reason = e.Kind
	}
	switch e.Kind {
	case "probe_pass", "probe_fail":
		c.Probes++
		c.LastMS = e.ElapsedMS
		if e.Kind == "probe_pass" {
			c.Passes++
		} else {
			c.Passes = 0
		}
		if c.Passes >= c.RequiredPasses {
			c.Status, c.Reason = "released", "recovered"
			return "released", nil
		}
	case "blocked":
		// No upstream request was sent. Keep the streak and budget intact.
	case "manual":
		c.Status = "manual"
		return "", nil
	default:
		return "", service.ErrTimeoutInvalid
	}
	if c.Status == "active" {
		if timeoutRecoveryExhausted(c, p, now) {
			c.Status, c.Reason = "manual", "recovery_limit"
			return "manual", nil
		}
		if next.IsZero() {
			n, err := timeoutFirstProbe(p, c.StartedAt)
			if err != nil {
				return "", err
			}
			next = *n
		}
		c.NextAt = &next
	}
	return "", nil
}
