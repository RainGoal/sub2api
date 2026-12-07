package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/ent/accountgroup"
	"github.com/Wei-Shaw/sub2api/ent/channelmonitorhistory"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *channelMonitorRepository) ListMonitorDiagnosticAccounts(ctx context.Context, groupID int64) ([]service.Account, error) {
	bindings, err := r.client.AccountGroup.Query().
		Where(accountgroup.GroupIDEQ(groupID), accountgroup.HasAccountWith(account.DeletedAtIsNil())).
		WithAccount().
		Order(accountgroup.ByPriority(), accountgroup.ByAccountID()).
		All(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]service.Account, 0, len(bindings))
	for _, binding := range bindings {
		row := accountEntityToService(binding.Edges.Account)
		if row == nil {
			continue
		}
		row.AccountGroups = []service.AccountGroup{{
			AccountID: row.ID, GroupID: groupID, Priority: binding.Priority,
		}}
		accounts = append(accounts, *row)
	}
	return accounts, nil
}

func (r *channelMonitorRepository) ListMonitorDiagnosticItems(ctx context.Context, query service.MonitorDiagnosticQuery) ([]service.MonitorDiagnosticItem, error) {
	q := r.client.ChannelMonitorHistory.Query().Where(
		channelmonitorhistory.MonitorIDEQ(query.MonitorID),
		channelmonitorhistory.ModelEQ(query.Model),
		channelmonitorhistory.CheckedAtGTE(query.Since),
		channelmonitorhistory.CheckedAtLTE(query.Until),
	)
	switch query.Status {
	case "abnormal":
		q.Where(channelmonitorhistory.StatusNEQ(channelmonitorhistory.StatusOperational))
	case service.MonitorStatusDegraded:
		q.Where(channelmonitorhistory.StatusEQ(channelmonitorhistory.StatusDegraded))
	case service.MonitorStatusError:
		q.Where(channelmonitorhistory.StatusIn(channelmonitorhistory.StatusFailed, channelmonitorhistory.StatusError))
	}
	rows, err := q.Order(dbent.Desc(channelmonitorhistory.FieldCheckedAt, channelmonitorhistory.FieldID)).
		Select(channelmonitorhistory.FieldID, channelmonitorhistory.FieldModel, channelmonitorhistory.FieldStatus,
			channelmonitorhistory.FieldLatencyMs, channelmonitorhistory.FieldPingLatencyMs, channelmonitorhistory.FieldMessage,
			channelmonitorhistory.FieldCheckedAt, channelmonitorhistory.FieldDiagnostic).
		Limit(query.Limit).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channel monitor diagnostic items: %w", err)
	}

	out := make([]service.MonitorDiagnosticItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.MonitorDiagnosticItem{
			ID: row.ID, Model: row.Model, Status: string(row.Status), LatencyMs: row.LatencyMs,
			PingLatencyMs: row.PingLatencyMs, Message: row.Message, CheckedAt: row.CheckedAt.UTC(), Diagnostic: row.Diagnostic,
		})
	}
	return out, nil
}

// VisitMonitorDiagnosticChecks streams the full aggregation window, independent of the
// status filter and timeline limit. The global query uses the partial abnormal index.
func (r *channelMonitorRepository) VisitMonitorDiagnosticChecks(ctx context.Context, query service.MonitorDiagnosticQuery, visit func(service.MonitorDiagnosticCheck)) error {
	const perMonitor = `
		SELECT monitor_id, '', status, checked_at,
		       COALESCE(diagnostic->>'cause_code', ''), COALESCE((diagnostic->>'degraded_threshold_ms')::int, 0),
		       diagnostic->'attempts'
		FROM channel_monitor_histories
		WHERE monitor_id = $1 AND model = $2 AND checked_at >= $3 AND checked_at <= $4
	`
	const allMonitors = `
		SELECT h.monitor_id, m.name, h.status, h.checked_at,
		       COALESCE(h.diagnostic->>'cause_code', ''), COALESCE((h.diagnostic->>'degraded_threshold_ms')::int, 0),
		       h.diagnostic->'attempts'
		FROM channel_monitor_histories h
		JOIN channel_monitors m ON m.id = h.monitor_id
		WHERE h.status <> 'operational' AND h.diagnostic IS NOT NULL
		  AND h.checked_at >= $1 AND h.checked_at <= $2
	`
	var rows *sql.Rows
	var err error
	if query.MonitorID > 0 {
		rows, err = r.db.QueryContext(ctx, perMonitor, query.MonitorID, query.Model, query.Since, query.Until)
	} else {
		rows, err = r.db.QueryContext(ctx, allMonitors, query.Since, query.Until)
	}
	if err != nil {
		return fmt.Errorf("query channel monitor diagnostic aggregates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var check service.MonitorDiagnosticCheck
		var attempts []byte
		if err := rows.Scan(&check.MonitorID, &check.MonitorName, &check.Status, &check.CheckedAt,
			&check.CauseCode, &check.ThresholdMs, &attempts); err != nil {
			return fmt.Errorf("scan channel monitor diagnostic aggregate: %w", err)
		}
		if len(attempts) > 0 {
			if err := json.Unmarshal(attempts, &check.Attempts); err != nil {
				return fmt.Errorf("decode channel monitor diagnostic attempts: %w", err)
			}
		}
		visit(check)
	}
	return rows.Err()
}
