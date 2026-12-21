package domain

// MonitorProbeDiagnostic contains internal gateway metadata and is projected
// only by admin monitor endpoints.
type MonitorProbeDiagnostic struct {
	Version             int                       `json:"version"`
	ProbeID             string                    `json:"probe_id"`
	CauseCode           string                    `json:"cause_code"`
	CauseSummary        string                    `json:"cause_summary"`
	DegradedThresholdMs int                       `json:"degraded_threshold_ms"`
	AttemptTimeoutMs    int                       `json:"attempt_timeout_ms"`
	TotalLatencyMs      int                       `json:"total_latency_ms"`
	FinalHTTPStatus     int                       `json:"final_http_status"`
	GroupID             int64                     `json:"group_id,omitempty"`
	PoolSnapshot        *MonitorProbePoolSnapshot `json:"pool_snapshot,omitempty"`
	Attempts            []MonitorProbeAttempt     `json:"attempts"`
	ExternalEndpoint    bool                      `json:"external_endpoint"`
}

type MonitorProbePoolSnapshot struct {
	TotalAccounts            int                   `json:"total_accounts"`
	SchedulableAccounts      int                   `json:"schedulable_accounts"`
	ModelSupportedAccounts   int                   `json:"model_supported_accounts"`
	EligibleAccounts         int                   `json:"eligible_accounts"`
	FilteredDisabled         []MonitorProbeAccount `json:"filtered_disabled"`
	FilteredModelUnsupported []MonitorProbeAccount `json:"filtered_model_unsupported"`
	FilteredCooldown         []MonitorProbeAccount `json:"filtered_cooldown"`
	TimeoutChecked           *bool                 `json:"timeout_checked,omitempty"`
	AfterTimeout             *int                  `json:"after_timeout,omitempty"`
	FilteredTimeout          []MonitorProbeAccount `json:"filtered_timeout,omitempty"`
	TimeoutExhausted         bool                  `json:"timeout_exhausted,omitempty"`
}

type MonitorProbeAccount struct {
	AccountID   int64  `json:"account_id"`
	AccountName string `json:"account_name"`
	Priority    int    `json:"priority"`
	Reason      string `json:"reason,omitempty"`
}

const (
	MonitorProbeOutcomeSuccess       = "success"
	MonitorProbeOutcomeTimeout       = "probe_timeout"
	MonitorProbeOutcomeUpstreamError = "upstream_error"
	MonitorProbeOutcomeLocalError    = "local_error"
)

type MonitorProbeAttempt struct {
	Seq               int    `json:"seq"`
	AccountID         int64  `json:"account_id"`
	AccountName       string `json:"account_name"`
	AccountType       string `json:"account_type"`
	Priority          int    `json:"priority"`
	DurationMs        int    `json:"duration_ms"`
	StatusCode        int    `json:"status_code"`
	Outcome           string `json:"outcome"`
	ErrorType         string `json:"error_type,omitempty"`
	ErrorMessage      string `json:"error_message,omitempty"`
	FailoverTriggered bool   `json:"failover_triggered"`
}
