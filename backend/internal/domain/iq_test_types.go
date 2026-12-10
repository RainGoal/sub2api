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
)

const (
	IQTestTargetAccount        = "account"
	IQTestTargetGroup          = "group"
	IQTestTriggerManualAccount = "manual_account"
	IQTestTriggerManualGroup   = "manual_group"
	IQTestTriggerManualBatch   = "manual_batch"
	IQTestTriggerScheduled     = "scheduled"
	IQTestStatusRunning        = "running"
	IQTestStatusSuccess        = "success"
	IQTestStatusFailed         = "failed"
	IQTestStatusTimeout        = "timeout"
)

type IQTestPrompt struct {
	ID              int64           `json:"id"`
	Slug            *string         `json:"slug"`
	Name            string          `json:"name"`
	Description     string          `json:"description"`
	Category        string          `json:"category"`
	RenderMode      string          `json:"render_mode"`
	SystemPrompt    string          `json:"system_prompt"`
	UserPrompt      string          `json:"user_prompt"`
	MaxTokens       int             `json:"max_tokens"`
	Temperature     *float64        `json:"temperature"`
	ReasoningEffort string          `json:"reasoning_effort"`
	TimeoutSeconds  int             `json:"timeout_seconds"`
	ValidationRules json.RawMessage `json:"validation_rules"`
	IsBuiltin       bool            `json:"is_builtin"`
	AllowPublic     bool            `json:"allow_public"`
	Enabled         bool            `json:"enabled"`
	SortOrder       int             `json:"sort_order"`
	CreatedBy       *int64          `json:"created_by"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type IQTestRun struct {
	ID                int64           `json:"id"`
	BatchID           *string         `json:"batch_id"`
	TriggerSource     string          `json:"trigger_source"`
	ScheduleID        *int64          `json:"schedule_id"`
	PromptID          *int64          `json:"prompt_id"`
	PromptSnapshot    json.RawMessage `json:"prompt_snapshot"`
	TargetType        string          `json:"target_type"`
	GroupID           *int64          `json:"group_id"`
	AccountID         *int64          `json:"account_id"`
	RequestedModel    string          `json:"requested_model"`
	ResolvedModel     string          `json:"resolved_model"`
	Status            string          `json:"status"`
	ResponseText      string          `json:"response_text"`
	ThinkingText      string          `json:"thinking_text"`
	ExtractedArtifact string          `json:"extracted_artifact"`
	ArtifactMIME      string          `json:"artifact_mime"`
	FormatValid       bool            `json:"format_valid"`
	LatencyMS         *int64          `json:"latency_ms"`
	FirstTokenMS      *int64          `json:"first_token_ms"`
	OutputChars       int             `json:"output_chars"`
	ErrorMessage      string          `json:"error_message"`
	AdminVerdict      string          `json:"admin_verdict"`
	AdminNote         string          `json:"admin_note"`
	JudgeScore        *float64        `json:"judge_score"`
	JudgeSummary      *string         `json:"judge_summary"`
	JudgeModel        *string         `json:"judge_model"`
	IsPublic          bool            `json:"is_public"`
	StartedAt         time.Time       `json:"started_at"`
	FinishedAt        *time.Time      `json:"finished_at"`
	CreatedAt         time.Time       `json:"created_at"`
}

type IQTestRunFilter struct {
	GroupID, AccountID, PromptID, ScheduleID int64
	Model, Status, AdminVerdict, BatchID     string
	Page, PageSize                           int
}

type IQTestSchedule struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	GroupID         int64      `json:"group_id"`
	PromptID        int64      `json:"prompt_id"`
	ModelID         string     `json:"model_id"`
	CronExpression  string     `json:"cron_expression"`
	Enabled         bool       `json:"enabled"`
	PublishToPublic bool       `json:"publish_to_public"`
	MaxResults      int        `json:"max_results"`
	LastRunAt       *time.Time `json:"last_run_at"`
	NextRunAt       *time.Time `json:"next_run_at"`
	LastStatus      string     `json:"last_status"`
	CreatedBy       *int64     `json:"created_by"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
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
