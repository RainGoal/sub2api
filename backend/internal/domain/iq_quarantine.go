package domain

import "time"

const (
	IQScopeGroup   = "group"
	IQScopeAccount = "account"
)

type IQQuarantinePolicy struct {
	Mode              string   `json:"mode"`
	AllowShared       bool     `json:"allow_shared"`
	MinAvailable      int      `json:"min_available"`
	RecoveryCron      string   `json:"recovery_cron"`
	RecoveryPasses    int      `json:"recovery_passes"`
	NotifyQuarantined bool     `json:"notify_quarantined"`
	NotifyReleased    bool     `json:"notify_released"`
	Emails            []string `json:"emails"`
}

// IQDecisionContext is internal only. Manual runs never receive a decision context.
type IQDecisionContext struct {
	DueAt                   *time.Time
	Revision                int64
	UpstreamModel           string
	FirstAccountID          int64
	JudgeID                 int64
	JudgeModel, JudgeEffort string
	QuarantineID            int64
}

type IQQuarantineSnapshot struct {
	Policy                                          IQQuarantinePolicy
	Decision                                        IQDecisionContext
	Prompt                                          IQTestPrompt
	ScheduleName, GroupName, ModelID, ResolvedModel string
	Score                                           float64
	BaselineScore                                   *float64
	SpareCount                                      *int
}

// IQQuarantine holds one cause. Each account or group scope has its own cycle.
type IQQuarantine struct {
	ID                   int64                `json:"id"`
	CycleID              int64                `json:"-"`
	Scope                string               `json:"scope"`
	AccountID            int64                `json:"account_id"`
	AccountName          string               `json:"account_name"`
	GroupID              int64                `json:"group_id"`
	GroupName            string               `json:"group_name"`
	ScheduleID           int64                `json:"schedule_id"`
	ScheduleName         string               `json:"schedule_name"`
	PromptID             int64                `json:"prompt_id"`
	PromptName           string               `json:"prompt_name"`
	ModelID              string               `json:"model_id"`
	SourceRunID          int64                `json:"source_run_id"`
	Score                float64              `json:"score"`
	BaselineScore        *float64             `json:"baseline_score"`
	Status               string               `json:"status"`
	Reason               string               `json:"reason"`
	ConsecutivePasses    int                  `json:"consecutive_passes"`
	RecoveryPasses       int                  `json:"recovery_passes"`
	RecoveryCron         string               `json:"recovery_cron"`
	NextRunAt            *time.Time           `json:"next_run_at"`
	LastRunID            *int64               `json:"last_run_id"`
	LastScore            *float64             `json:"last_score"`
	CreatedAt            time.Time            `json:"created_at"`
	ReleasedAt           *time.Time           `json:"released_at"`
	ManualOverride       bool                 `json:"manual_override"`
	MailStatus           string               `json:"mail_status"`
	Schedulable          bool                 `json:"schedulable"`
	EffectiveSchedulable bool                 `json:"effective_schedulable"`
	AffectedGroupIDs     []int64              `json:"affected_group_ids"`
	SpareCount           *int                 `json:"spare_count,omitempty"`
	Snapshot             IQQuarantineSnapshot `json:"-"`
	Deadline             time.Time            `json:"-"`
	ActiveRunID          *int64               `json:"-"`
}

type IQQuarantineFilter struct {
	AccountID, GroupID int64
	Status             string
	Page, PageSize     int
}

type IQQuarantineDecision struct {
	Run      *IQTestRun
	Snapshot IQQuarantineSnapshot
	// Candidates are evaluated against each group's actual model and routing policy.
	Candidates map[int64][][]int64
	Reason     string
	NextRunAt  *time.Time
	Recovered  bool
}
