package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type timeoutStore struct{ db *sql.DB }

func NewTimeoutStore(db *sql.DB) service.TimeoutStore { return &timeoutStore{db: db} }

func (r *timeoutStore) Blocked(ctx context.Context, groupID, accountID int64) (bool, error) {
	var blocked bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (
        SELECT 1 FROM group_timeout_cases WHERE group_id=$1 AND account_id=$2 AND released_at IS NULL
    )`, groupID, accountID).Scan(&blocked)
	return blocked, err
}

func (r *timeoutStore) BlockedAccounts(ctx context.Context, groupID int64) (map[int64]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT account_id FROM group_timeout_cases
        WHERE group_id=$1 AND released_at IS NULL`, groupID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func (r *timeoutStore) Policy(ctx context.Context, groupID int64) (service.TimeoutPolicy, error) {
	return timeoutPolicy(ctx, r.db, groupID, "")
}

func timeoutPolicy(ctx context.Context, db dbExec, groupID int64, lock string) (service.TimeoutPolicy, error) {
	p := service.DefaultTimeoutPolicy(groupID)
	var raw []byte
	var rev int64
	err := db.QueryRowContext(ctx, `SELECT settings,revision FROM group_timeout_policies WHERE group_id=$1`+lock, groupID).Scan(&raw, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	p.GroupID, p.Revision = groupID, rev
	return p, nil
}

// Writers lock membership first, then policy, then cases. A row replacement in
// BindGroups also locks membership before its deferred cleanup touches policy.
func validateTimeoutBindings(ctx context.Context, tx *sql.Tx, p service.TimeoutPolicy) error {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM groups WHERE id=$1 AND deleted_at IS NULL FOR NO KEY UPDATE`, p.GroupID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrTimeoutNotFound
	}
	if err != nil || len(p.Overrides) == 0 {
		return err
	}
	ids := make([]int64, 0, len(p.Overrides))
	for id, v := range p.Overrides {
		if id <= 0 || (v != "allow" && v != "deny") {
			return service.ErrTimeoutInvalid
		}
		ids = append(ids, id)
	}
	var n int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM (
        SELECT ag.account_id FROM account_groups ag JOIN accounts a ON a.id=ag.account_id
        WHERE ag.group_id=$1 AND a.deleted_at IS NULL AND ag.account_id=ANY($2)
        ORDER BY ag.account_id FOR KEY SHARE OF ag
    ) bindings`, p.GroupID, pq.Array(ids)).Scan(&n)
	if err == nil && n != len(ids) {
		return service.ErrTimeoutInvalid
	}
	return err
}

func (r *timeoutStore) SavePolicy(ctx context.Context, p service.TimeoutPolicy, actor int64) (service.TimeoutPolicy, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = validateTimeoutBindings(ctx, tx, p); err != nil {
		return p, err
	}
	prev, err := timeoutPolicy(ctx, tx, p.GroupID, " FOR UPDATE")
	if err != nil {
		return p, err
	}
	if p.Revision != prev.Revision {
		return p, service.ErrTimeoutConflict
	}
	if p.Overrides == nil {
		p.Overrides = map[int64]string{}
	}
	p.Revision++
	data, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO group_timeout_policies(group_id,revision,settings,updated_by)
        VALUES($1,$2,$3::jsonb - 'revision' - 'group_id',$4)
        ON CONFLICT(group_id) DO UPDATE SET revision=EXCLUDED.revision,settings=EXCLUDED.settings,
            updated_by=EXCLUDED.updated_by,updated_at=clock_timestamp()`, p.GroupID, p.Revision, string(data), actor)
	if err != nil {
		return p, err
	}
	if err = reconcileTimeoutPolicy(ctx, tx, prev, p, actor); err != nil {
		return p, err
	}
	return p, tx.Commit()
}

func reconcileTimeoutPolicy(ctx context.Context, tx *sql.Tx, prev, p service.TimeoutPolicy, actor int64) error {
	// Changing replay eligibility alone must not reschedule a due probe,
	// invalidate its case version or touch isolation history.
	if prev.LargeRequestReplayMode != p.LargeRequestReplayMode {
		same := prev
		same.LargeRequestReplayMode, same.Revision = p.LargeRequestReplayMode, p.Revision
		if reflect.DeepEqual(same, p) {
			return nil
		}
	}
	// Preserve the history used for reporting, including timeouts on denied bindings.
	allow, deny := []int64{}, []int64{}
	for id, v := range p.Overrides {
		if v == "allow" {
			allow = append(allow, id)
		} else {
			deny = append(deny, id)
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE group_timeout_events SET counted=FALSE
        WHERE group_id=$1 AND counted AND case_id IS NULL
        AND NOT ($2 AND (($3 AND NOT account_id=ANY($4)) OR account_id=ANY($5)))`,
		p.GroupID, p.Enabled, p.Isolate, pq.Array(deny), pq.Array(allow))
	if err != nil {
		return err
	}
	live, err := timeoutCases(ctx, tx, ` WHERE c.group_id=$1 AND c.released_at IS NULL ORDER BY c.id FOR UPDATE OF c`, p.GroupID)
	if err != nil {
		return err
	}
	for i := range live {
		c := &live[i]
		var kind string
		switch {
		case !p.Allows(c.AccountID):
			c.Status, c.Reason, kind = "released", "policy_disabled", "released"
		case p.RecoveryMode == "manual" && c.Status == "active":
			c.Status, c.Reason, kind = "manual", "manual_mode", "manual"
		case c.Status == "manual" && c.Reason == "manual_mode" && p.RecoveryMode == "auto":
			c.Status, c.Reason, kind = "active", "resumed", "resumed"
		}
		if p.TimeoutSeconds != prev.TimeoutSeconds || p.HighTimeoutSeconds != prev.HighTimeoutSeconds {
			c.Passes = 0
		}
		c.RequiredPasses = max(1, p.Passes)
		// A claim can still be in flight after this edit invalidates its
		// version. Do not immediately repeat the same due slot.
		if c.Status == "active" && (c.NextAt == nil || !c.NextAt.After(time.Now()) || p.CooldownMinutes != prev.CooldownMinutes || p.RecoveryCron != prev.RecoveryCron) {
			c.NextAt, err = timeoutFirstProbe(p, c.StartedAt)
			if err != nil {
				return err
			}
		}
		if err = writeTimeoutCase(ctx, tx, c, p, kind, actor); err != nil {
			return err
		}
	}
	return nil
}
