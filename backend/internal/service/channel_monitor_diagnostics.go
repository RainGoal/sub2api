package service

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// MonitorDiagnosticQuery identifies the history window and optional timeline filters.
type MonitorDiagnosticQuery struct {
	MonitorID int64
	Model     string
	Since     time.Time
	Until     time.Time
	Status    string
	Limit     int
}

// MonitorDiagnosticItem is projected only by the administrative diagnostics endpoint.
type MonitorDiagnosticItem struct {
	ID            int64                          `json:"id"`
	Model         string                         `json:"model"`
	Status        string                         `json:"status"`
	LatencyMs     *int                           `json:"latency_ms"`
	PingLatencyMs *int                           `json:"ping_latency_ms"`
	Message       string                         `json:"message"`
	CheckedAt     time.Time                      `json:"checked_at"`
	Diagnostic    *domain.MonitorProbeDiagnostic `json:"diagnostic,omitempty"`
}

// MonitorDiagnosticCheck carries only the data needed to aggregate one check.
type MonitorDiagnosticCheck struct {
	MonitorID   int64
	MonitorName string
	Status      string
	CheckedAt   time.Time
	CauseCode   string
	ThresholdMs int
	Attempts    []domain.MonitorProbeAttempt
}

type MonitorDiagnosticInfo struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Provider     string   `json:"provider"`
	GroupID      *int64   `json:"group_id"`
	GroupName    string   `json:"group_name"`
	PrimaryModel string   `json:"primary_model"`
	ExtraModels  []string `json:"extra_models"`
	CheckMode    string   `json:"check_mode"`
}

type MonitorDiagnosticCoverage struct {
	BoundGroupID           *int64                     `json:"bound_group_id"`
	GroupName              string                     `json:"group_name"`
	TotalAccounts          int                        `json:"total_accounts"`
	SchedulableAccounts    int                        `json:"schedulable_accounts"`
	ModelSupportedAccounts int                        `json:"model_supported_accounts"`
	SinglePointRisk        bool                       `json:"single_point_risk"`
	CoveredAccounts        []MonitorDiagnosticAccount `json:"covered_accounts"`
	ExcludedAccounts       []MonitorDiagnosticAccount `json:"excluded_accounts"`
}

type MonitorDiagnosticAccount struct {
	AccountID   int64  `json:"account_id"`
	AccountName string `json:"account_name"`
	AccountType string `json:"account_type"`
	Priority    int    `json:"priority"`
	Reason      string `json:"reason,omitempty"`
}

type MonitorDiagnosticSummary struct {
	TotalChecks      int            `json:"total_checks"`
	OperationalCount int            `json:"operational_count"`
	DegradedCount    int            `json:"degraded_count"`
	ErrorCount       int            `json:"error_count"`
	CauseCodeCounts  map[string]int `json:"cause_code_counts"`
}

type MonitorDiagnosticResult struct {
	Monitor            MonitorDiagnosticInfo       `json:"monitor"`
	Coverage           MonitorDiagnosticCoverage   `json:"coverage"`
	Summary            MonitorDiagnosticSummary    `json:"summary"`
	AccountAttribution []MonitorAccountAttribution `json:"account_attribution"`
	Items              []MonitorDiagnosticItem     `json:"items"`
}

// Diagnostics reads operational data without decrypting the monitor's API key.
func (s *ChannelMonitorService) Diagnostics(ctx context.Context, query MonitorDiagnosticQuery) (*MonitorDiagnosticResult, error) {
	monitor, err := s.repo.GetByID(ctx, query.MonitorID)
	if err != nil {
		return nil, err
	}
	if query.Model == "" {
		query.Model = monitor.PrimaryModel
	}
	result := &MonitorDiagnosticResult{
		Monitor: MonitorDiagnosticInfo{
			ID: monitor.ID, Name: monitor.Name, Provider: monitor.Provider,
			GroupID: monitor.GroupID, GroupName: monitor.GroupName, PrimaryModel: monitor.PrimaryModel,
			ExtraModels: append([]string{}, monitor.ExtraModels...), CheckMode: defaultCheckMode(monitor.CheckMode),
		},
		Items: []MonitorDiagnosticItem{},
	}
	result.Coverage, err = s.monitorDiagnosticCoverage(ctx, monitor, query.Model)
	if err != nil {
		return nil, err
	}

	aggregation := newMonitorDiagnosticAggregation(false)
	if err = s.repo.VisitMonitorDiagnosticChecks(ctx, query, aggregation.add); err != nil {
		return nil, err
	}
	result.Summary = aggregation.summary
	result.AccountAttribution = aggregation.accounts()
	result.Items, err = s.repo.ListMonitorDiagnosticItems(ctx, query)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *ChannelMonitorService) UnstableAccounts(ctx context.Context, query MonitorDiagnosticQuery) ([]MonitorAccountAttribution, error) {
	aggregation := newMonitorDiagnosticAggregation(true)
	query.MonitorID = 0
	if err := s.repo.VisitMonitorDiagnosticChecks(ctx, query, aggregation.add); err != nil {
		return nil, err
	}
	out := aggregation.accounts()
	return out[:min(query.Limit, len(out))], nil
}

func (s *ChannelMonitorService) monitorDiagnosticCoverage(ctx context.Context, monitor *ChannelMonitor, model string) (MonitorDiagnosticCoverage, error) {
	coverage := MonitorDiagnosticCoverage{
		BoundGroupID: monitor.GroupID, GroupName: monitor.GroupName,
		CoveredAccounts: []MonitorDiagnosticAccount{}, ExcludedAccounts: []MonitorDiagnosticAccount{},
	}
	if monitor.GroupID == nil || monitor.CheckMode == MonitorCheckModeQuota {
		return coverage, nil
	}
	groupID := *monitor.GroupID
	accounts, err := s.repo.ListMonitorDiagnosticAccounts(ctx, groupID)
	if err != nil {
		return coverage, fmt.Errorf("list accounts for channel monitor coverage: %w", err)
	}
	coverage.TotalAccounts = len(accounts)
	activeAccounts := 0
	modelChecker := GatewayService{}
	for i := range accounts {
		account := &accounts[i]
		if account.IsActive() {
			activeAccounts++
		}
		modelSupported := modelChecker.isModelSupportedByAccount(account, model)
		reason := monitorProbePoolAccountReason(ctx, account, model, modelSupported)
		accountInfo := monitorProbeAccountPoolEntry(account, groupID, reason)
		entry := MonitorDiagnosticAccount{
			AccountID: accountInfo.AccountID, AccountName: accountInfo.AccountName, AccountType: account.Type,
			Priority: accountInfo.Priority, Reason: accountInfo.Reason,
		}
		if reason == "" {
			coverage.CoveredAccounts = append(coverage.CoveredAccounts, entry)
		} else {
			coverage.ExcludedAccounts = append(coverage.ExcludedAccounts, entry)
		}
		if reason == "" || reason == "model_unsupported" {
			coverage.SchedulableAccounts++
		}
	}
	coverage.ModelSupportedAccounts = len(coverage.CoveredAccounts)
	coverage.SinglePointRisk = coverage.ModelSupportedAccounts == 1 || (coverage.ModelSupportedAccounts == 0 && activeAccounts > 0)
	return coverage, nil
}
