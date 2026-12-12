package service

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

const (
	SettingKeyIQTestEnabled              = "iq_test_enabled"
	SettingKeyIQTestNotifyEmails         = "iq_test_notify_emails"
	SettingKeyIQTestPublicEnabled        = "iq_test_public_enabled"
	SettingKeyIQTestPublicRequireAuth    = "iq_test_public_require_auth"
	SettingKeyIQTestJudgeEnabled         = "iq_test_judge_enabled"
	SettingKeyIQTestJudgeAccountID       = "iq_test_judge_account_id"
	SettingKeyIQTestJudgeModelID         = "iq_test_judge_model_id"
	SettingKeyIQTestJudgeTimeoutSeconds  = "iq_test_judge_timeout_seconds"
	SettingKeyIQTestJudgeReasoningEffort = "iq_test_judge_reasoning_effort"
	iqTestJudgeDefaultTimeoutSeconds     = 60
)

type IQTestSettings struct {
	NotifyEmails         []string `json:"iq_test_notify_emails"`
	SMTPReady            bool     `json:"iq_test_smtp_ready"`
	Timezone             string   `json:"iq_test_timezone"`
	Enabled              bool     `json:"iq_test_enabled"`
	PublicEnabled        bool     `json:"iq_test_public_enabled"`
	PublicRequireAuth    bool     `json:"iq_test_public_require_auth"`
	JudgeEnabled         bool     `json:"iq_test_judge_enabled"`
	JudgeAccountID       int64    `json:"iq_test_judge_account_id"`
	JudgeModelID         string   `json:"iq_test_judge_model_id"`
	JudgeTimeoutSeconds  int      `json:"iq_test_judge_timeout_seconds"`
	JudgeReasoningEffort string   `json:"iq_test_judge_reasoning_effort"`
}

func (s *SettingService) GetIQTestSettings(ctx context.Context) (IQTestSettings, error) {
	defaults := IQTestSettings{PublicRequireAuth: true, JudgeTimeoutSeconds: iqTestJudgeDefaultTimeoutSeconds}
	values, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyIQTestNotifyEmails, SettingKeySMTPHost, SettingKeySMTPFrom,
		SettingKeyIQTestEnabled, SettingKeyIQTestPublicEnabled, SettingKeyIQTestPublicRequireAuth,
		SettingKeyIQTestJudgeEnabled, SettingKeyIQTestJudgeAccountID, SettingKeyIQTestJudgeModelID,
		SettingKeyIQTestJudgeTimeoutSeconds, SettingKeyIQTestJudgeReasoningEffort,
	})
	if err != nil {
		return defaults, err
	}
	defaults.Enabled = values[SettingKeyIQTestEnabled] == "true"
	defaults.SMTPReady = strings.TrimSpace(values[SettingKeySMTPHost]) != "" && strings.TrimSpace(values[SettingKeySMTPFrom]) != ""
	if raw := values[SettingKeyIQTestNotifyEmails]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &defaults.NotifyEmails); err != nil {
			return defaults, err
		}
	}
	defaults.PublicEnabled = values[SettingKeyIQTestPublicEnabled] == "true"
	defaults.PublicRequireAuth = values[SettingKeyIQTestPublicRequireAuth] != "false"
	defaults.JudgeEnabled = values[SettingKeyIQTestJudgeEnabled] == "true"
	defaults.JudgeModelID = strings.TrimSpace(values[SettingKeyIQTestJudgeModelID])
	if effort := strings.TrimSpace(values[SettingKeyIQTestJudgeReasoningEffort]); slices.Contains(iqTestReasoningEfforts, effort) {
		defaults.JudgeReasoningEffort = effort
	}
	if id, err := strconv.ParseInt(values[SettingKeyIQTestJudgeAccountID], 10, 64); err == nil && id > 0 {
		defaults.JudgeAccountID = id
	}
	if timeout, err := strconv.Atoi(values[SettingKeyIQTestJudgeTimeoutSeconds]); err == nil && validIQJudgeTimeout(timeout) {
		defaults.JudgeTimeoutSeconds = timeout
	}
	return defaults, nil
}

func (s *IQTestService) UpdateIQTestSettings(ctx context.Context, flags IQTestSettings) (IQTestSettings, error) {
	return s.settings.updateIQTestSettings(ctx, flags, s.accounts)
}

type iqJudgeAccountReader interface {
	ExistsByID(ctx context.Context, id int64) (bool, error)
}

func (s *SettingService) updateIQTestSettings(ctx context.Context, flags IQTestSettings, accounts iqJudgeAccountReader) (IQTestSettings, error) {
	flags.JudgeModelID = strings.TrimSpace(flags.JudgeModelID)
	flags.JudgeReasoningEffort = strings.TrimSpace(flags.JudgeReasoningEffort)
	if !validIQJudgeTimeout(flags.JudgeTimeoutSeconds) {
		return IQTestSettings{}, iqTestBadRequest("Judge timeout must be between 15 and 180 seconds")
	}
	if flags.JudgeAccountID < 0 || len(flags.JudgeModelID) > 240 || strings.IndexByte(flags.JudgeModelID, 0) >= 0 ||
		!slices.Contains(iqTestReasoningEfforts, flags.JudgeReasoningEffort) {
		return IQTestSettings{}, iqTestBadRequest("Invalid judge execution options")
	}
	if flags.JudgeEnabled {
		if err := validateIQJudgeAccount(ctx, flags, accounts); err != nil {
			return IQTestSettings{}, err
		}
	}
	emails, err := NormalizeIQEmails(flags.NotifyEmails)
	if err != nil {
		return flags, err
	}
	flags.NotifyEmails = emails
	raw, err := json.Marshal(emails)
	if err != nil {
		return flags, err
	}
	err = s.settingRepo.SetMultiple(ctx, map[string]string{
		SettingKeyIQTestNotifyEmails:         string(raw),
		SettingKeyIQTestEnabled:              strconv.FormatBool(flags.Enabled),
		SettingKeyIQTestPublicEnabled:        strconv.FormatBool(flags.PublicEnabled),
		SettingKeyIQTestPublicRequireAuth:    strconv.FormatBool(flags.PublicRequireAuth),
		SettingKeyIQTestJudgeEnabled:         strconv.FormatBool(flags.JudgeEnabled),
		SettingKeyIQTestJudgeAccountID:       strconv.FormatInt(flags.JudgeAccountID, 10),
		SettingKeyIQTestJudgeModelID:         flags.JudgeModelID,
		SettingKeyIQTestJudgeTimeoutSeconds:  strconv.Itoa(flags.JudgeTimeoutSeconds),
		SettingKeyIQTestJudgeReasoningEffort: flags.JudgeReasoningEffort,
	})
	if err == nil && s.onUpdate != nil {
		s.onUpdate()
	}
	return flags, err
}

func (flags IQTestSettings) judgeConfigured() bool {
	return flags.JudgeEnabled && flags.JudgeAccountID > 0 && flags.JudgeModelID != "" && len(flags.JudgeModelID) <= 240
}

func validIQJudgeTimeout(seconds int) bool {
	return seconds >= 15 && seconds <= 180
}

func validateIQJudgeAccount(ctx context.Context, flags IQTestSettings, accounts iqJudgeAccountReader) error {
	if !flags.judgeConfigured() {
		return iqTestBadRequest("Enable the AI judge and select a judge account and model")
	}
	if accounts == nil {
		return iqTestBadRequest("The judge account is unavailable")
	}
	exists, err := accounts.ExistsByID(ctx, flags.JudgeAccountID)
	if err != nil {
		return err
	}
	if !exists {
		return iqTestBadRequest("The judge account does not exist")
	}
	return nil
}
