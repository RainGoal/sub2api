package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const timeoutBaseAvailableSQL = groupAccountAvailableSQL + `
 AND (a.proxy_id IS NULL OR EXISTS(SELECT 1 FROM proxies p WHERE p.id=a.proxy_id AND p.deleted_at IS NULL AND p.status='active'))
 AND NOT EXISTS (SELECT 1 FROM group_timeout_cases c WHERE c.group_id=ag.group_id AND c.account_id=a.id AND c.released_at IS NULL)`

func (r *timeoutStore) BaseAvailable(ctx context.Context, groupID int64) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM account_groups ag JOIN accounts a ON a.id=ag.account_id
 WHERE ag.group_id=g.id AND `+timeoutBaseAvailableSQL+`) FROM groups g WHERE g.id=$1 AND g.deleted_at IS NULL`, groupID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrTimeoutNotFound
	}
	return n, err
}

func (r *timeoutStore) MonitorScopes(ctx context.Context, groupID int64) ([]service.TimeoutScope, error) {
	return timeoutMonitorScopes(ctx, r.db, groupID)
}

func timeoutMonitorScopes(ctx context.Context, db dbExec, groupID int64) ([]service.TimeoutScope, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT m.model, CASE WHEN c.provider='openai' THEN c.api_mode ELSE '' END
 FROM channel_monitors c CROSS JOIN LATERAL jsonb_array_elements_text(jsonb_build_array(c.primary_model)||c.extra_models) m(model)
 WHERE c.group_id=$1 AND c.enabled AND c.check_mode IN ('probe','quota_probe') ORDER BY 1,2`, groupID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var scopes []service.TimeoutScope
	for rows.Next() {
		var m service.TimeoutScope
		if err = rows.Scan(&m.Model, &m.Endpoint); err != nil {
			return nil, err
		}
		scopes = append(scopes, m)
	}
	return scopes, rows.Err()
}

// The binding serializes attempts on one account. The policy row serializes
// decisions on different accounts, including writers in other gateway replicas.
// Never upgrade a shared lock or acquire another binding lock under the policy.
func (r *timeoutStore) DecideIsolation(ctx context.Context, review service.TimeoutReview, capacity *service.TimeoutCapacity) (*service.TimeoutCase, error) {
	e := review.Event
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var binding int64
	err = tx.QueryRowContext(ctx, `SELECT account_id FROM account_groups WHERE group_id=$1 AND account_id=$2 FOR UPDATE`, e.GroupID, e.AccountID).Scan(&binding)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := timeoutPolicy(ctx, tx, e.GroupID, " FOR NO KEY UPDATE")
	if err != nil || p.Revision != e.Revision || p.MinAvailable <= 0 || !p.Allows(e.AccountID) {
		return nil, err
	}
	var latest int64
	var released *time.Time
	var recovered bool
	err = tx.QueryRowContext(ctx, `SELECT id,released_at,reason='recovered' FROM group_timeout_cases
 WHERE group_id=$1 AND account_id=$2 ORDER BY id DESC LIMIT 1 FOR UPDATE`, e.GroupID, e.AccountID).Scan(&latest, &released, &recovered)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if latest != review.LatestCase || latest != 0 && (released == nil || !e.At.After(*released)) {
		return nil, nil
	}
	var since time.Time
	var failures int
	var trigger bool
	err = tx.QueryRowContext(ctx, `SELECT count(*),coalesce(bool_or(id=$4 AND request_id=$5 AND revision=$6),false),
 statement_timestamp()-$3::int*interval '1 minute' FROM group_timeout_events
 WHERE group_id=$1 AND account_id=$2 AND counted AND case_id IS NULL AND id<=$4
 AND at+elapsed_ms*interval '1 millisecond'>=statement_timestamp()-$3::int*interval '1 minute'
 AND NOT EXISTS (SELECT 1 FROM group_timeout_events d WHERE d.group_id=$1 AND d.account_id=$2
 AND d.request_id=$5 AND d.kind='isolation_skipped')`,
		e.GroupID, e.AccountID, p.WindowMinutes, review.EventID, e.RequestID, e.Revision).Scan(&failures, &trigger, &since)
	if err != nil || !trigger || failures < p.Threshold {
		return nil, err
	}
	detail := service.TimeoutProtectionDetail{Minimum: p.MinAvailable, TriggerID: review.EventID}
	reason := "capacity_unknown"
	if capacity != nil && len(capacity.Candidates) > 0 {
		// This SELECT must start after waiting for the policy lock. READ COMMITTED
		// then includes the preceding decision even if both saw the same snapshot.
		live, err := timeoutLiveCapacity(ctx, tx, e, capacity)
		if err != nil {
			return nil, err
		}
		for scope, ids := range capacity.Candidates {
			spare := make(map[int64]struct{}, len(ids))
			for _, id := range ids {
				if id != e.AccountID && live[id] {
					spare[id] = struct{}{}
				}
			}
			n := len(spare)
			if detail.Remaining == nil || n < *detail.Remaining || n == *detail.Remaining && (scope.Model < detail.LimitedModel || scope.Model == detail.LimitedModel && scope.Endpoint < detail.Endpoint) {
				detail.Remaining = &n
				detail.LimitedModel = scope.Model
				detail.Endpoint = scope.Endpoint
			}
		}
		if detail.Remaining != nil && *detail.Remaining >= p.MinAvailable {
			c, err := startTimeoutCase(ctx, tx, p, e, failures, since, recovered)
			if err != nil {
				return nil, err
			}
			return c, tx.Commit()
		}
		reason = "min_available"
		// Consume only this round. A later timeout can start a new window.
		_, err = tx.ExecContext(ctx, `UPDATE group_timeout_events SET counted=false
    WHERE group_id=$1 AND account_id=$2 AND counted AND case_id IS NULL AND id<=$3`, e.GroupID, e.AccountID, review.EventID)
		if err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(detail)
	if err != nil {
		return nil, err
	}
	model := e.PublicModel
	if model == "" {
		model = e.Model
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO group_timeout_events(group_id,account_id,revision,kind,request_id,attempt_id,model,effort,reason,decision,at)
 VALUES($1,$2,$3,'isolation_skipped',$4,$5,$6,$7,$8,$9,statement_timestamp())`, e.GroupID, e.AccountID, p.Revision, e.RequestID, e.AttemptID, model, e.Effort, reason, string(data))
	if err != nil {
		return nil, err
	}
	return nil, tx.Commit()
}

func verifyTimeoutRoutes(ctx context.Context, tx *sql.Tx, groupID int64, versions map[int64]time.Time) error {
	if versions == nil {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, updated_at FROM composite_model_routes WHERE group_id=$1 AND enabled AND deleted_at IS NULL`, groupID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var n int
	for rows.Next() {
		var id int64
		var updated time.Time
		if err = rows.Scan(&id, &updated); err != nil {
			return err
		}
		if !versions[id].Equal(updated) {
			return service.ErrTimeoutCapacityChanged
		}
		n++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if n != len(versions) {
		return service.ErrTimeoutCapacityChanged
	}
	return nil
}

func timeoutLiveCapacity(ctx context.Context, tx *sql.Tx, e service.TimeoutEvent, capacity *service.TimeoutCapacity) (map[int64]bool, error) {
	if err := verifyTimeoutRoutes(ctx, tx, e.GroupID, capacity.RouteVersions); err != nil {
		return nil, err
	}
	monitors, err := timeoutMonitorScopes(ctx, tx, e.GroupID)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(monitors, capacity.Monitors) {
		return nil, service.ErrTimeoutCapacityChanged
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.updated_at,`+timeoutBaseAvailableSQL+`
 FROM account_groups ag JOIN accounts a ON a.id=ag.account_id JOIN groups g ON g.id=ag.group_id
 LEFT JOIN channel_groups cg ON cg.group_id=g.id LEFT JOIN channels ch ON ch.id=cg.channel_id AND ch.status='active'
 WHERE ag.group_id=$1 AND a.deleted_at IS NULL AND g.deleted_at IS NULL AND g.status='active' AND g.updated_at=$2
 AND coalesce(ch.id,0)=$3 AND (ch.id IS NULL OR ch.updated_at=$4)`,
		e.GroupID, capacity.GroupVersion, capacity.ChannelID, capacity.ChannelVersion)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	live := map[int64]bool{}
	for rows.Next() {
		var id int64
		var version time.Time
		var available bool
		if err = rows.Scan(&id, &version, &available); err != nil {
			return nil, err
		}
		expected, ok := capacity.Versions[id]
		if !ok {
			continue
		}
		if !expected.Equal(version) && (available || id == e.AccountID) {
			return nil, service.ErrTimeoutCapacityChanged
		}
		live[id] = available
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if _, found := live[e.AccountID]; !found {
		return nil, service.ErrTimeoutCapacityChanged
	}
	return live, nil
}

func (r *timeoutStore) ProtectionEvents(ctx context.Context, f service.TimeoutFilter, reason string) ([]service.TimeoutProtectionEvent, int64, error) {
	const filter = ` FROM group_timeout_events e WHERE e.kind='isolation_skipped'
 AND ($1::bigint=0 OR e.group_id=$1) AND ($2::bigint=0 OR e.account_id=$2) AND ($3::text='' OR e.reason=$3)`
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var total int64
	if err = tx.QueryRowContext(ctx, "SELECT count(*)"+filter, f.GroupID, f.AccountID, reason).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT q.id,q.group_id,q.account_id,g.name,a.name,q.model,q.reason,q.at,q.revision,q.decision
 FROM (SELECT e.*`+filter+` ORDER BY e.at DESC,e.id DESC LIMIT $4 OFFSET $5) q
 JOIN groups g ON g.id=q.group_id JOIN accounts a ON a.id=q.account_id ORDER BY q.at DESC,q.id DESC`,
		f.GroupID, f.AccountID, reason, f.PageSize, (max(1, f.Page)-1)*f.PageSize)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	events := []service.TimeoutProtectionEvent{}
	for rows.Next() {
		var item service.TimeoutProtectionEvent
		var data []byte
		if err = rows.Scan(&item.ID, &item.GroupID, &item.AccountID, &item.GroupName, &item.AccountName, &item.Model, &item.Reason, &item.At, &item.Revision, &data); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(data, &item.TimeoutProtectionDetail); err != nil {
			return nil, 0, err
		}
		events = append(events, item)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	return events, total, tx.Commit()
}
