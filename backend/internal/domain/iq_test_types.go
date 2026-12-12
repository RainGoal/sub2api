package domain

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrIQTestNotFound       = errors.New("IQ benchmark record not found")
	ErrIQTestConflict       = errors.New("IQ benchmark record conflicts with existing data or state")
	ErrIQTestNotPublishable = errors.New("only successful group runs whose prompt allows sharing may be published")
	ErrIQTestNotSuccessful  = errors.New("only successful IQ benchmark runs may be judged")
)

const (
	IQTestTargetAccount        = "account"
	IQTestTargetGroup          = "group"
	IQTestTriggerManualAccount = "manual_account"
	IQTestTriggerManualGroup   = "manual_group"
	IQTestTriggerManualBatch   = "manual_batch"
	IQTestTriggerScheduled     = "scheduled"
	IQTestTriggerRecovery      = "iq_recovery"
	IQTestStatusRunning        = "running"
	IQTestStatusSuccess        = "success"
	IQTestStatusFailed         = "failed"
	IQTestStatusTimeout        = "timeout"
	IQTestJudgeSkipped         = "skipped"
	IQTestJudgePending         = "pending"
	IQTestJudgeRunning         = "running"
	IQTestJudgeCompleted       = "completed"
	IQTestJudgeFailed          = "failed"
)

type IQTestPrompt struct {
	ID                    int64           `json:"id"`
	Slug                  *string         `json:"slug"`
	Name                  string          `json:"name"`
	Description           string          `json:"description"`
	Category              string          `json:"category"`
	RenderMode            string          `json:"render_mode"`
	SystemPrompt          string          `json:"system_prompt"`
	UserPrompt            string          `json:"user_prompt"`
	MaxTokens             int             `json:"max_tokens"`
	Temperature           *float64        `json:"temperature"`
	ReasoningEffort       string          `json:"reasoning_effort"`
	TimeoutSeconds        int             `json:"timeout_seconds"`
	ValidationRules       json.RawMessage `json:"validation_rules"`
	JudgeEnabled          bool            `json:"judge_enabled"`
	JudgeRubric           string          `json:"judge_rubric"`
	PassScore             float64         `json:"pass_score"`
	ExcellentScore        float64         `json:"excellent_score"`
	IsBuiltin             bool            `json:"is_builtin"`
	AllowPublic           bool            `json:"allow_public"`
	PublicShowPrompt      bool            `json:"public_show_prompt"`
	PublicShowResponse    bool            `json:"public_show_response"`
	PublicShowArtifact    bool            `json:"public_show_artifact"`
	PublicShowExplanation bool            `json:"public_show_explanation"`
	Enabled               bool            `json:"enabled"`
	SortOrder             int             `json:"sort_order"`
	CreatedBy             *int64          `json:"created_by"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

type IQTestRun struct {
	ScheduledAt       *time.Time         `json:"-"` // Set by the timer only, even with quarantine disabled.
	Decision          *IQDecisionContext `json:"-"`
	ID                int64              `json:"id"`
	BatchID           *string            `json:"batch_id"`
	TriggerSource     string             `json:"trigger_source"`
	ScheduleID        *int64             `json:"schedule_id"`
	PromptID          *int64             `json:"prompt_id"`
	PromptSnapshot    json.RawMessage    `json:"prompt_snapshot"`
	TargetType        string             `json:"target_type"`
	GroupID           *int64             `json:"group_id"`
	AccountID         *int64             `json:"account_id"`
	RequestedModel    string             `json:"requested_model"`
	ResolvedModel     string             `json:"resolved_model"`
	Status            string             `json:"status"`
	ResponseText      string             `json:"response_text"`
	ThinkingText      string             `json:"thinking_text"`
	ExtractedArtifact string             `json:"extracted_artifact"`
	ArtifactMIME      string             `json:"artifact_mime"`
	FormatValid       bool               `json:"format_valid"`
	LatencyMS         *int64             `json:"latency_ms"`
	FirstTokenMS      *int64             `json:"first_token_ms"`
	OutputChars       int                `json:"output_chars"`
	ErrorMessage      string             `json:"error_message"`
	AdminVerdict      string             `json:"admin_verdict"`
	AdminNote         string             `json:"admin_note"`
	JudgeScore        *float64           `json:"judge_score"`
	JudgeSummary      *string            `json:"judge_summary"`
	JudgeModel        *string            `json:"judge_model"`
	RuleScore         *float64           `json:"rule_score"`
	RuleDetails       []IQTestRuleDetail `json:"rule_details"`
	AutoScore         *float64           `json:"auto_score"`
	AutoVerdict       string             `json:"auto_verdict"`
	JudgeStatus       string             `json:"judge_status"`
	JudgeDimensions   map[string]float64 `json:"judge_dimensions"`
	JudgeError        string             `json:"judge_error"`
	BaselineScore     *float64           `json:"baseline_score"`
	BaselineDelta     *float64           `json:"baseline_delta"`
	DegradationReason string             `json:"degradation_reason"`
	IsPublic          bool               `json:"is_public"`
	StartedAt         time.Time          `json:"started_at"`
	FinishedAt        *time.Time         `json:"finished_at"`
	CreatedAt         time.Time          `json:"created_at"`
}

type IQTestRunFilter struct {
	QuarantineID                                      int64
	GroupID, AccountID, PromptID, ScheduleID          int64
	Model, Status, AdminVerdict, AutoVerdict, BatchID string
	Page, PageSize                                    int
}

type IQTestRuleDetail struct {
	Rule   string `json:"rule"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// IQTestOverviewRun contains only the data needed to aggregate a health summary.
type IQTestOverviewRun struct {
	GroupID        int64
	RequestedModel string
	PromptID       *int64
	PromptName     string
	ID             int64
	AutoScore      *float64
	AdminVerdict   string
	AutoVerdict    string
	BaselineDelta  *float64
	FinishedAt     time.Time
}

type IQTestOverviewScore struct {
	Score      *float64  `json:"score"`
	FinishedAt time.Time `json:"finished_at"`
}

type IQTestOverviewItem struct {
	GroupID             int64                 `json:"group_id"`
	RequestedModel      string                `json:"requested_model"`
	PromptID            *int64                `json:"prompt_id"`
	PromptName          string                `json:"prompt_name"`
	LatestRunID         int64                 `json:"latest_run_id"`
	LatestScore         *float64              `json:"latest_score"`
	EffectiveVerdict    string                `json:"effective_verdict"`
	AverageScore        *float64              `json:"average_score"`
	BaselineDelta       *float64              `json:"baseline_delta"`
	Scores              []IQTestOverviewScore `json:"scores"`
	ConsecutiveDegraded int                   `json:"consecutive_degraded"`
	Alert               bool                  `json:"alert"`
}

type IQTestSchedule struct {
	Quarantine        *IQQuarantinePolicy `json:"quarantine,omitempty"`
	ActiveQuarantines int                 `json:"active_quarantines"`
	Revision          int64               `json:"-"`
	ID                int64               `json:"id"`
	Name              string              `json:"name"`
	GroupID           int64               `json:"group_id"`
	PromptID          int64               `json:"prompt_id"`
	ModelID           string              `json:"model_id"`
	CronExpression    string              `json:"cron_expression"`
	Enabled           bool                `json:"enabled"`
	PublishToPublic   bool                `json:"publish_to_public"`
	MaxResults        int                 `json:"max_results"`
	LastRunAt         *time.Time          `json:"last_run_at"`
	NextRunAt         *time.Time          `json:"next_run_at"`
	LastStatus        string              `json:"last_status"`
	CreatedBy         *int64              `json:"created_by"`
	CreatedAt         time.Time           `json:"created_at"`
	UpdatedAt         time.Time           `json:"updated_at"`
}

type IQTestScheduleFilter struct {
	GroupID int64
	Enabled *bool
}

type IQTestReview struct {
	AdminVerdict *string `json:"admin_verdict"`
	AdminNote    *string `json:"admin_note"`
	IsPublic     *bool   `json:"is_public"`
}

// IQTestPublicRun is the allowlisted projection for a future group results endpoint.
type IQTestPublicRun struct {
	ID                int64     `json:"id"`
	GroupID           int64     `json:"group_id"`
	PromptID          int64     `json:"prompt_id"`
	PromptName        string    `json:"prompt_name"`
	RequestedModel    string    `json:"requested_model"`
	ExtractedArtifact string    `json:"extracted_artifact"`
	ArtifactMIME      string    `json:"artifact_mime"`
	FormatValid       bool      `json:"format_valid"`
	LatencyMS         *int64    `json:"latency_ms"`
	FirstTokenMS      *int64    `json:"first_token_ms"`
	OutputChars       int       `json:"output_chars"`
	AdminVerdict      string    `json:"admin_verdict"`
	FinishedAt        time.Time `json:"finished_at"`
}
