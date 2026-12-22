package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

var (
	ErrTimeoutConflict = errors.New("timeout isolation state changed")
	ErrTimeoutNotFound = errors.New("timeout isolation record not found")
	ErrTimeoutInvalid  = errors.New("invalid timeout policy")
)

const (
	TimeoutReplayLegacy  = "legacy"
	TimeoutReplayObserve = "observe"
	TimeoutReplayEnabled = "enabled"
)

type TimeoutPolicy struct {
	GroupID                int64            `json:"group_id"`
	Revision               int64            `json:"revision"`
	Enabled                bool             `json:"enabled"`
	MinAvailable           int              `json:"min_available"`
	Isolate                bool             `json:"isolate"`
	Notify                 bool             `json:"notify"`
	TimeoutSeconds         int              `json:"timeout_seconds"`
	HighTimeoutSeconds     int              `json:"high_timeout_seconds"`
	MaxSwitches            int              `json:"max_switches"`
	LargeRequestReplayMode string           `json:"large_request_replay_mode"`
	TotalSeconds           int              `json:"total_seconds"`
	WindowMinutes          int              `json:"window_minutes"`
	Threshold              int              `json:"threshold"`
	CooldownMinutes        int              `json:"cooldown_minutes"`
	Passes                 int              `json:"passes"`
	MaxProbes              int              `json:"max_probes"`
	MaxMinutes             int              `json:"max_minutes"`
	RecoveryMode           string           `json:"recovery_mode"`
	RecoveryCron           string           `json:"recovery_cron"`
	Overrides              map[int64]string `json:"overrides"`
}

func DefaultTimeoutPolicy(groupID int64) TimeoutPolicy {
	return TimeoutPolicy{GroupID: groupID, TimeoutSeconds: 30, HighTimeoutSeconds: 120, MaxSwitches: 1, LargeRequestReplayMode: TimeoutReplayLegacy, TotalSeconds: 300, WindowMinutes: 5, Threshold: 3, CooldownMinutes: 5, RecoveryMode: "auto", RecoveryCron: "*/5 * * * *", Passes: 2, MaxProbes: 12, MaxMinutes: 60, Overrides: map[int64]string{}}
}

func (p TimeoutPolicy) Allows(accountID int64) bool {
	if !p.Enabled || p.GroupID <= 0 || accountID <= 0 {
		return false
	}
	switch p.Overrides[accountID] {
	case "allow":
		return true
	case "":
		return p.Isolate
	}
	return false
}

func (p TimeoutPolicy) Limit(effort string) time.Duration {
	if !p.Enabled {
		return 0
	}
	seconds := p.TimeoutSeconds
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "high", "xhigh", "max":
		if p.HighTimeoutSeconds > 0 {
			seconds = p.HighTimeoutSeconds
		}
	}
	return time.Duration(seconds) * time.Second
}

type TimeoutEvent struct {
	PublicModel   string                   `json:"-"`
	Endpoint      OpenAIEndpointCapability `json:"-"`
	GroupID       int64                    `json:"group_id"`
	AccountID     int64                    `json:"account_id"`
	Revision      int64                    `json:"revision"`
	AttemptID     int64                    `json:"attempt_id"`
	NextAccountID int64                    `json:"next_account_id"`
	ElapsedMS     int64                    `json:"elapsed_ms"`
	RequestID     string                   `json:"request_id"`
	Kind          string                   `json:"kind"`
	Model         string                   `json:"model"`
	Effort        string                   `json:"effort"`
	Phase         string                   `json:"phase"`
	Reason        string                   `json:"reason"`
	Cost          *float64                 `json:"cost"`
	At            time.Time                `json:"at"`
}

type TimeoutCase struct {
	ID             int64          `json:"id"`
	GroupID        int64          `json:"group_id"`
	AccountID      int64          `json:"account_id"`
	LastMS         int64          `json:"last_ms"`
	Version        int64          `json:"version"`
	GroupName      string         `json:"group_name"`
	AccountName    string         `json:"account_name"`
	Model          string         `json:"model"`
	Effort         string         `json:"effort"`
	Status         string         `json:"status"`
	Reason         string         `json:"reason"`
	Failures       int            `json:"failures"`
	Passes         int            `json:"passes"`
	RequiredPasses int            `json:"required_passes"`
	Probes         int            `json:"probes"`
	StartedAt      time.Time      `json:"started_at"`
	NextAt         *time.Time     `json:"next_at"`
	ReleasedAt     *time.Time     `json:"released_at"`
	Schedulable    bool           `json:"schedulable"`
	Blockers       []string       `json:"blockers"`
	Events         []TimeoutEvent `json:"events"`
}

type TimeoutFilter struct {
	GroupID   int64  `json:"group_id"`
	AccountID int64  `json:"account_id"`
	Status    string `json:"status"`
	Page      int    `json:"page"`
	PageSize  int    `json:"page_size"`
}

type TimeoutStats struct {
	ProtectedCount       int64   `json:"protected_count"`
	CapacityUnknownCount int64   `json:"capacity_unknown_count"`
	Timeouts             int64   `json:"timeouts"`
	Switches             int64   `json:"switches"`
	Saved                int64   `json:"saved"`
	Isolated             int64   `json:"isolated"`
	Recovered            int64   `json:"recovered"`
	Relapses             int64   `json:"relapses"`
	ProbeCost            float64 `json:"probe_cost"`
}

type TimeoutStore interface {
	Policy(ctx context.Context, groupID int64) (TimeoutPolicy, error)
	SavePolicy(ctx context.Context, p TimeoutPolicy, actor int64) (TimeoutPolicy, error)
	Blocked(ctx context.Context, groupID, accountID int64) (bool, error)
	Record(ctx context.Context, event TimeoutEvent) (*TimeoutRecord, error)
	BaseAvailable(context.Context, int64) (int, error)
	MonitorScopes(context.Context, int64) ([]TimeoutScope, error)
	DecideIsolation(context.Context, TimeoutReview, *TimeoutCapacity) (*TimeoutCase, error)
	ProtectionEvents(context.Context, TimeoutFilter, string) ([]TimeoutProtectionEvent, int64, error)
	List(ctx context.Context, f TimeoutFilter) ([]TimeoutCase, int64, TimeoutStats, error)
	Get(ctx context.Context, id int64) (*TimeoutCase, error)
	Action(ctx context.Context, id int64, action string, actor int64) (*TimeoutCase, error)
	Due(ctx context.Context, limit int) ([]int64, error)
	Claim(ctx context.Context, id int64, manual bool) (*TimeoutCase, error)
	Finish(ctx context.Context, c TimeoutCase, e TimeoutEvent, next time.Time) (*TimeoutCase, error)
}

type TimeoutService struct {
	capacity timeoutCapacityChecks
	store    TimeoutStore
	accounts AccountRepository
	gateway  *GatewayService
	openai   *OpenAIGatewayService
	tester   *AccountTestService
	settings *SettingService
	cfg      *config.Config
	stop     chan struct{}
	mail     *EmailService
}

func (s *TimeoutService) Policy(ctx context.Context, groupID int64) (TimeoutPolicy, error) {
	if s == nil || s.store == nil || groupID <= 0 {
		return DefaultTimeoutPolicy(groupID), nil
	}
	return s.store.Policy(ctx, groupID)
}

// Read all active restrictions in one operation before scoring a group.
func (s *TimeoutService) BlockedAccounts(ctx context.Context, groupID int64) (map[int64]bool, error) {
	if s == nil || s.store == nil || groupID <= 0 {
		return nil, nil
	}
	if batch, ok := s.store.(interface {
		BlockedAccounts(context.Context, int64) (map[int64]bool, error)
	}); ok {
		return batch.BlockedAccounts(ctx, groupID)
	}
	// A transport must still recheck the selected binding just before dispatch.
	return nil, nil
}

func (s *TimeoutService) Blocked(ctx context.Context, groupID, accountID int64) (bool, error) {
	if s == nil || s.store == nil || groupID <= 0 || accountID <= 0 {
		return false, nil
	}
	return s.store.Blocked(ctx, groupID, accountID)
}

func (s *TimeoutService) Record(ctx context.Context, e TimeoutEvent) error {
	if s == nil || s.store == nil || e.GroupID <= 0 || e.AccountID <= 0 {
		return nil
	}
	result, err := s.store.Record(ctx, e)
	if err != nil || result == nil {
		return err
	}
	c := result.Case
	if result.Review != nil {
		c, err = s.reviewTimeout(ctx, *result.Review)
	}
	if err == nil && c != nil {
		s.notify(ctx, c)
	}
	return err
}
