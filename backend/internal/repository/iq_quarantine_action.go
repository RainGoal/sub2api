package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/lib/pq"
)

func iqAudit(ctx context.Context, tx *sql.Tx, id, qid, actor int64, action, oldState, newState string, groupID *int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO iq_test_quarantine_actions(account_id,quarantine_id,admin_id,action,previous_state,new_state,group_id,created_at)
 VALUES($1,NULLIF($2::bigint,0),$3,$4,$5,$6,$7,clock_timestamp())`, id, qid, actor, action, oldState, newState, groupID)
	return err
}

func (r *IQTestRepository) OverrideIQAccount(ctx context.Context, id, actor int64, action string, groupID *int64, fence func(context.Context, int64) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	a, err := lockIQAccount(ctx, tx, id)
	if err != nil {
		return err
	}
	previous := "auto"
	if a.manual {
		previous = "hold"
	}
	blocked := a.quarantined || len(a.blockedGroups) > 0
	if blocked {
		previous = "quarantined"
	}
	if action == "auto" && !a.manual {
		return tx.Commit()
	}
	if action == "hold" && a.manual || action == "release" && !blocked {
		return tx.Commit()
	}
	var cycle int64
	if blocked {
		var cycles []int64
		err = tx.QueryRowContext(ctx, `WITH changed AS (
 UPDATE iq_test_quarantines SET status='released',released_at=NOW(),reason='manual_released',
 active_run_id=NULL,lease_until=NULL,next_run_at=NULL WHERE account_id=$1
 AND ($2::bigint IS NULL OR (scope='group' AND group_id=$2)) AND `+iqLive+` RETURNING cycle_id)
 SELECT ARRAY(SELECT DISTINCT cycle_id FROM changed ORDER BY cycle_id)`, id, groupID).Scan(pq.Array(&cycles))
		if err != nil {
			return err
		}
		if len(cycles) == 0 {
			return tx.Commit()
		}
		if err = syncIQBlocks(ctx, tx, a.id, fence); err != nil {
			return err
		}
		if len(cycles) == 1 {
			cycle = cycles[0]
		}
		for _, c := range cycles {
			if err = enqueueIQRelease(ctx, tx, a, c, true); err != nil {
				return err
			}
		}
	}
	if groupID == nil {
		_, err = tx.ExecContext(ctx, `UPDATE accounts SET iq_manual_override=$2,iq_override_at=clock_timestamp() WHERE id=$1`, id, action == "hold")
		if err != nil {
			return err
		}
	}
	after := "auto"
	if action == "hold" {
		after = "hold"
	}
	if err = iqAudit(ctx, tx, id, cycle, actor, action, previous, after, groupID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *IQTestRepository) ChangeIQQuarantine(ctx context.Context, id, actor int64, action string) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var accountID int64
	if err = tx.QueryRowContext(ctx, "SELECT account_id FROM iq_test_quarantines WHERE id=$1", id).Scan(&accountID); err != nil {
		return 0, iqTestRepoError(err)
	}
	if _, err = lockIQAccount(ctx, tx, accountID); err != nil {
		return 0, err
	}
	var old string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM iq_test_quarantines WHERE id=$1 AND "+iqLive+" FOR UPDATE", id).Scan(&old); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, domain.ErrIQTestConflict
		}
		return 0, err
	}
	status, reason := "paused", "paused"
	if action == "resume" {
		status, reason = "active", "degraded"
	}
	if old == status {
		return accountID, tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `UPDATE iq_test_quarantines SET status=$2,reason=$3,active_run_id=NULL,lease_until=NULL,consecutive_passes=0,
 next_run_at=CASE WHEN $2='active' THEN NOW() END,deadline=CASE WHEN $2='active' THEN NOW()+INTERVAL '24 hours' ELSE deadline END
 WHERE id=$1`, id, status, reason)
	if err != nil {
		return 0, err
	}
	if err = iqAudit(ctx, tx, accountID, id, actor, action, old, status, nil); err != nil {
		return 0, err
	}
	return accountID, tx.Commit()
}

// Claim and insert one account-only run atomically. An overlapping plan may not test this account in parallel.
func (r *IQTestRepository) ClaimIQRecovery(ctx context.Context, q *domain.IQQuarantine, run *domain.IQTestRun, manual bool, next *time.Time, blocked string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	a, err := lockIQAccount(ctx, tx, q.AccountID)
	if err != nil {
		return err
	}
	if !a.blocked(q) || a.manual {
		return domain.ErrIQTestConflict
	}
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM iq_test_quarantines WHERE id=$1 AND account_id=$2
  AND status=$3 AND status IN ('active','paused','manual') AND ($4 OR status='active' AND (next_run_at<=NOW() OR deadline<=NOW()))
  AND next_run_at IS NOT DISTINCT FROM $5::timestamptz)
 AND NOT EXISTS (SELECT 1 FROM iq_test_quarantines WHERE account_id=$2 AND active_run_id IS NOT NULL AND lease_until>NOW())`,
		q.ID, q.AccountID, q.Status, manual, q.NextRunAt).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return domain.ErrIQTestConflict
	}
	if !manual && !q.Deadline.After(time.Now()) {
		_, err = tx.ExecContext(ctx, `UPDATE iq_test_quarantines SET status='manual',reason='timeout',next_run_at=NULL,active_run_id=NULL,lease_until=NULL WHERE id=$1`, q.ID)
	} else if blocked != "" || !a.enabled {
		if manual {
			return domain.ErrIQTestConflict
		}
		if blocked == "" {
			blocked = "blocked"
		}
		_, err = tx.ExecContext(ctx, `UPDATE iq_test_quarantines SET reason=$2,next_run_at=$3,consecutive_passes=0,active_run_id=NULL,lease_until=NULL WHERE id=$1`, q.ID, blocked, next)
	} else {
		if run == nil || run.AccountID == nil || *run.AccountID != a.id || run.Decision == nil || run.Decision.QuarantineID != q.ID {
			return domain.ErrIQTestConflict
		}
		if err = createIQTestRun(ctx, tx, run); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE iq_test_quarantines SET active_run_id=$2,lease_until=NOW()+INTERVAL '20 minutes',
   next_run_at=CASE WHEN status='active' THEN $3::timestamptz ELSE NULL END WHERE id=$1`, q.ID, run.ID, next)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
