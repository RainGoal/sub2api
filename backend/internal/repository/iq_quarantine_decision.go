package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type iqLockedAccount struct {
	id                           int64
	name                         string
	quarantined, manual, enabled bool
	overrideAt                   *time.Time
}

func lockIQAccount(ctx context.Context, tx *sql.Tx, id int64) (iqLockedAccount, error) {
	a := iqLockedAccount{id: id}
	err := tx.QueryRowContext(ctx, `SELECT name,iq_quarantined,iq_manual_override,schedulable AND status='active',iq_override_at
 FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&a.name, &a.quarantined, &a.manual, &a.enabled, &a.overrideAt)
	return a, iqTestRepoError(err)
}

func iqSetBlock(ctx context.Context, tx *sql.Tx, id int64, blocked bool, fence func(context.Context, int64) error) error {
	if fence != nil {
		if err := fence(ctx, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET iq_quarantined=$2 WHERE id=$1", id, blocked); err != nil {
		return err
	}
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil)
}

func (r *IQTestRepository) ApplyIQDecision(ctx context.Context, d *domain.IQQuarantineDecision, fence func(context.Context, int64) error) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	run := d.Run
	var overridden bool
	err = tx.QueryRowContext(ctx, "UPDATE iq_test_runs SET iq_processed_at=NOW() WHERE id=$1 AND "+iqFinal+
		" RETURNING iq_rejudged OR COALESCE(admin_verdict,'')<>'' OR started_at<NOW()-INTERVAL '20 minutes'", run.ID).Scan(&overridden)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if run.AccountID == nil || run.Decision == nil {
		return false, tx.Commit()
	}
	recovery := run.Decision.QuarantineID > 0
	if !recovery && !overridden && run.BaselineScore != nil {
		// Persist a baseline recovered after a transient scoring-time read error.
		if _, err = tx.ExecContext(ctx, `UPDATE iq_test_runs SET baseline_score=$2,baseline_delta=$3,auto_verdict=$4,degradation_reason=$5
 WHERE id=$1 AND baseline_score IS NULL`, run.ID, run.BaselineScore, run.BaselineDelta, run.AutoVerdict, run.DegradationReason); err != nil {
			return false, err
		}
	}
	if !recovery && (overridden || d.Reason == "" || run.ScheduleID == nil) {
		return false, tx.Commit()
	}
	if !recovery {
		// Serialize capacity checks with overlapping groups. No network/model request runs under this lock.
		if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(270,1)`); err != nil {
			return false, err
		}
		var enabled bool
		err = tx.QueryRowContext(ctx, `SELECT enabled AND policy_revision=$2 FROM iq_test_schedules WHERE id=$1 FOR SHARE`,
			run.ScheduleID, run.Decision.Revision).Scan(&enabled)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !enabled {
			return false, tx.Commit()
		}
		if err != nil {
			return false, err
		}
	}
	account, err := lockIQAccount(ctx, tx, *run.AccountID)
	if errors.Is(err, domain.ErrIQTestNotFound) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	stale := account.overrideAt != nil && (!run.StartedAt.After(*account.overrideAt) || run.Decision.DueAt != nil && !run.Decision.DueAt.After(*account.overrideAt))
	var changed bool
	if recovery {
		changed, err = finishIQRecovery(ctx, tx, account, d, overridden || stale || !account.enabled || account.manual, fence)
	} else if !stale {
		changed, err = openIQQuarantine(ctx, tx, account, d, fence)
	}
	if err != nil {
		return false, err
	}
	return changed, tx.Commit()
}

func iqCheckCapacity(ctx context.Context, tx *sql.Tx, d *domain.IQQuarantineDecision) (bool, error) {
	var groups []int64
	err := tx.QueryRowContext(ctx, `SELECT ARRAY(SELECT ag.group_id FROM account_groups ag JOIN groups g ON g.id=ag.group_id
 WHERE ag.account_id=$1 AND g.deleted_at IS NULL ORDER BY ag.group_id)`, d.Run.AccountID).Scan(pq.Array(&groups))
	if err != nil {
		return false, err
	}
	if len(groups) == 0 || len(groups) != len(d.Candidates) || len(groups) > 1 && !d.Snapshot.Policy.AllowShared {
		return false, nil
	}
	for _, id := range groups {
		if len(d.Candidates[id]) == 0 {
			return false, nil
		}
		var remaining []int64
		if err = tx.QueryRowContext(ctx, `SELECT ARRAY(SELECT a.id FROM account_groups ag JOIN accounts a ON ag.account_id=a.id
   WHERE ag.group_id=$1 AND a.id<>$2 AND a.deleted_at IS NULL AND a.schedulable
   AND a.status='active' AND NOT a.iq_quarantined AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>NOW())
   AND (a.overload_until IS NULL OR a.overload_until<=NOW()) AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until<=NOW())
   AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at<=NOW()) FOR SHARE OF a,ag)`, id, d.Run.AccountID).Scan(pq.Array(&remaining)); err != nil {
			return false, err
		}
		live := make(map[int64]bool, len(remaining))
		for _, accountID := range remaining {
			live[accountID] = true
		}
		for _, model := range d.Candidates[id] {
			count := 0
			for _, accountID := range model {
				if live[accountID] {
					count++
				}
			}
			if d.Snapshot.SpareCount == nil || count < *d.Snapshot.SpareCount {
				d.Snapshot.SpareCount = &count
			}
			if count < d.Snapshot.Policy.MinAvailable {
				return false, nil
			}
		}
	}
	return true, nil
}

func openIQQuarantine(ctx context.Context, tx *sql.Tx, a iqLockedAccount, d *domain.IQQuarantineDecision, fence func(context.Context, int64) error) (bool, error) {
	x, run := d.Snapshot, d.Run
	status := "observed"
	if a.manual {
		d.Reason = "override"
	}
	if !a.enabled {
		d.Reason = "unavailable"
	}
	if d.Reason == "degraded" && x.Policy.Mode == "auto" && d.NextRunAt != nil {
		enough, err := iqCheckCapacity(ctx, tx, d)
		x.SpareCount = d.Snapshot.SpareCount
		if err != nil {
			return false, err
		}
		if enough {
			status = "active"
		} else {
			d.Reason = "capacity"
		}
	}
	var id, cycle int64
	if err := tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('iq_test_quarantines','id'))`).Scan(&id); err != nil {
		return false, err
	}
	cycle = id
	if status == "observed" {
		d.NextRunAt = nil
	} else if a.quarantined {
		var same bool
		if err := tx.QueryRowContext(ctx, "SELECT MIN(cycle_id),bool_or(schedule_id=$2) FROM iq_test_quarantines WHERE account_id=$1 AND "+iqLive, a.id, run.ScheduleID).Scan(&cycle, &same); err != nil {
			return false, err
		}
		if same {
			return false, nil
		}
	}
	raw, err := json.Marshal(x)
	if err != nil {
		return false, err
	}
	var created time.Time
	err = tx.QueryRowContext(ctx, `INSERT INTO iq_test_quarantines(id,cycle_id,account_id,group_id,schedule_id,source_run_id,snapshot,status,reason,next_run_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10) RETURNING created_at`, id, cycle, a.id, run.GroupID, run.ScheduleID, run.ID, string(raw), status, d.Reason, d.NextRunAt).Scan(&created)
	if err != nil || status == "observed" {
		return false, err
	}
	if !a.quarantined {
		if err = iqSetBlock(ctx, tx, a.id, true, fence); err != nil {
			return false, err
		}
	}
	if x.Policy.NotifyQuarantined {
		m := iqCycleMail(a, cycle, *run.GroupID, run.ID, created, x)
		m.Event, m.NextRunAt, m.Emails = "quarantined", d.NextRunAt, x.Policy.Emails
		if err = enqueueIQQuarantineMail(ctx, tx, m); err != nil {
			return false, err
		}
	}
	return !a.quarantined, nil
}

func iqCycleMail(a iqLockedAccount, cycle, group, source int64, started time.Time, x domain.IQQuarantineSnapshot) domain.IQQuarantineMail {
	return domain.IQQuarantineMail{CycleID: cycle, AccountID: a.id, AccountName: a.name, GroupID: group, GroupName: x.GroupName,
		SourceRunID: source, ModelID: x.ModelID, PromptName: x.Prompt.Name, Score: x.Score, BaselineScore: x.BaselineScore, PassScore: x.Prompt.PassScore, StartedAt: started, RecoveryPasses: x.Policy.RecoveryPasses}
}

func finishIQRecovery(ctx context.Context, tx *sql.Tx, a iqLockedAccount, d *domain.IQQuarantineDecision, stale bool, fence func(context.Context, int64) error) (bool, error) {
	run := d.Run
	q, err := scanIQQuarantine(tx.QueryRowContext(ctx, "SELECT "+iqQColumns+iqQFrom+" AND q.id=$1 AND q.account_id=$2 AND q.active_run_id=$3 FOR UPDATE OF q", run.Decision.QuarantineID, a.id, run.ID))
	if errors.Is(err, domain.ErrIQTestNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stale || q.Status != "active" {
		_, err = tx.ExecContext(ctx, `UPDATE iq_test_quarantines SET active_run_id=NULL,lease_until=NULL,consecutive_passes=0 WHERE id=$1`, q.ID)
		return false, err
	}
	passes := 0
	if d.Recovered {
		passes = q.ConsecutivePasses + 1
	}
	release := passes >= q.RecoveryPasses
	_, err = tx.ExecContext(ctx, `UPDATE iq_test_quarantines SET active_run_id=NULL,lease_until=NULL,consecutive_passes=$2,
 last_score=$3,last_run_id=$4,status=CASE WHEN $5 THEN 'released' ELSE status END,
 released_at=CASE WHEN $5 THEN NOW() END,reason=CASE WHEN $5 THEN 'auto_released' ELSE 'degraded' END,
 next_run_at=CASE WHEN $5 THEN NULL ELSE next_run_at END WHERE id=$1`, q.ID, passes, run.AutoScore, run.ID, release)
	if err != nil || !release {
		return false, err
	}
	return closeIQCycle(ctx, tx, a, q.CycleID, false, fence)
}

func closeIQCycle(ctx context.Context, tx *sql.Tx, a iqLockedAccount, cycle int64, manual bool, fence func(context.Context, int64) error) (bool, error) {
	var remaining bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM iq_test_quarantines WHERE account_id=$1 AND "+iqLive+")", a.id).Scan(&remaining); err != nil || remaining {
		return false, err
	}
	if err := iqSetBlock(ctx, tx, a.id, false, fence); err != nil {
		return false, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+iqQColumns+iqQFrom+" AND q.cycle_id=$1 ORDER BY q.id", cycle)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	var m domain.IQQuarantineMail
	for rows.Next() {
		q, e := scanIQQuarantine(rows)
		if e != nil {
			return false, e
		}
		if m.CycleID == 0 {
			m = iqCycleMail(a, cycle, q.GroupID, q.SourceRunID, q.CreatedAt, q.Snapshot)
			now := time.Now().UTC()
			m.Event, m.ReleasedAt, m.Manual = "released", &now, manual
		}
		if q.Snapshot.Policy.NotifyReleased {
			m.Emails = append(m.Emails, q.Snapshot.Policy.Emails...)
		}
	}
	if err = rows.Err(); err != nil {
		return false, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT ARRAY(SELECT r.auto_score FROM iq_test_runs r JOIN iq_test_quarantines q ON q.id=r.quarantine_id
 WHERE q.cycle_id=$1 AND r.auto_score IS NOT NULL AND r.iq_processed_at IS NOT NULL AND NOT r.iq_rejudged ORDER BY r.id DESC LIMIT $2)`,
		cycle, m.RecoveryPasses).Scan(pq.Array(&m.Scores)); err != nil {
		return false, err
	}
	return true, enqueueIQQuarantineMail(ctx, tx, m)
}
