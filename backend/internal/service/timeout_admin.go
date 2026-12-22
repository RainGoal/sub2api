package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func ProvideTimeoutService(store TimeoutStore, accounts AccountRepository, gateway *GatewayService, openai *OpenAIGatewayService, tester *AccountTestService, settings *SettingService, cfg *config.Config, mail *EmailService) *TimeoutService {
	s := &TimeoutService{store: store, accounts: accounts, gateway: gateway, openai: openai, tester: tester, settings: settings, cfg: cfg, stop: make(chan struct{}), mail: mail}
	s.capacity = newTimeoutCapacityChecks()
	gateway.timeoutService = s
	openai.timeoutService = s
	s.Start()
	return s
}

func (p TimeoutPolicy) ValidReplayMode() bool {
	switch p.LargeRequestReplayMode {
	case TimeoutReplayLegacy, TimeoutReplayObserve, TimeoutReplayEnabled:
		return true
	default:
		return false
	}
}

func (p TimeoutPolicy) validate(loc *time.Location) error {
	if !p.ValidReplayMode() {
		return ErrTimeoutInvalid
	}
	if p.GroupID < 1 || p.Revision < 0 || p.TimeoutSeconds < 1 || p.TimeoutSeconds > 3600 || p.HighTimeoutSeconds < 1 || p.HighTimeoutSeconds > 3600 || p.MaxSwitches < 0 || p.MaxSwitches > 100 || p.TotalSeconds < 1 || p.TotalSeconds > 86400 {
		return ErrTimeoutInvalid
	}
	if p.MinAvailable < 0 || p.MinAvailable > 100000 || p.Threshold < 1 || p.Threshold > 100000 || p.WindowMinutes < 1 || p.WindowMinutes > 525600 || p.CooldownMinutes < 0 || p.CooldownMinutes > 525600 {
		return ErrTimeoutInvalid
	}
	switch p.RecoveryMode {
	case "auto":
		if p.Passes < 1 || p.MaxProbes < p.Passes || p.MaxProbes > 100000 || p.MaxMinutes <= p.CooldownMinutes || p.MaxMinutes > 525600 {
			return ErrTimeoutInvalid
		}
		cron, err := parseIQSchedule(p.RecoveryCron, loc)
		if err != nil || nextIQScheduleRun(cron, time.Now()) == nil {
			return ErrTimeoutInvalid
		}
	case "manual":
	default:
		return ErrTimeoutInvalid
	}
	for id, v := range p.Overrides {
		if id <= 0 || (v != "allow" && v != "deny") {
			return ErrTimeoutInvalid
		}
	}
	return nil
}

func (s *TimeoutService) SavePolicy(ctx context.Context, p TimeoutPolicy, actor int64) (TimeoutPolicy, error) {
	p.RecoveryCron = strings.TrimSpace(p.RecoveryCron)
	if err := p.validate(iqScheduleLocation(s.cfg)); err != nil {
		return TimeoutPolicy{}, err
	}
	if p.Overrides == nil {
		p.Overrides = make(map[int64]string)
	}
	return s.store.SavePolicy(ctx, p, actor)
}

func (s *TimeoutService) Cases(ctx context.Context, f TimeoutFilter) ([]TimeoutCase, int64, TimeoutStats, error) {
	rows, total, stats, err := s.store.List(ctx, f)
	if err != nil {
		return nil, 0, TimeoutStats{}, err
	}
	if rows == nil {
		rows = []TimeoutCase{}
	}
	for i := range rows {
		s.Enrich(ctx, &rows[i])
	}
	return rows, total, stats, nil
}

func (s *TimeoutService) Case(ctx context.Context, id int64) (*TimeoutCase, error) {
	c, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, ErrTimeoutNotFound
	}
	s.Enrich(ctx, c)
	return c, nil
}

func (s *TimeoutService) Change(ctx context.Context, id int64, action string, actor int64) error {
	switch action {
	case "retest":
		return s.Retest(ctx, id, actor)
	case "pause", "resume", "release":
		c, err := s.store.Action(ctx, id, action, actor)
		if action == "release" && err == nil && c != nil {
			s.notify(ctx, c)
		}
		return err
	default:
		return ErrTimeoutInvalid
	}
}

// Only committed transitions trigger alerts. Delivery does not hold an upstream slot.
func (s *TimeoutService) notify(ctx context.Context, c *TimeoutCase) {
	if s == nil || s.mail == nil || s.settings == nil || c == nil {
		return
	}
	status := map[string]string{"active": "已隔离", "manual": "待人工处理", "released": "已解除超时隔离"}[c.Status]
	if status == "" {
		return
	}
	groupID, accountID, id := c.GroupID, c.AccountID, c.ID
	p, err := s.Policy(ctx, groupID)
	if err != nil || !p.Notify {
		return
	}
	go func() {
		delivery, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		raw, err := s.settings.settingRepo.GetValue(delivery, SettingKeyOpsEmailNotificationConfig)
		var config OpsEmailNotificationConfig
		if err != nil || json.Unmarshal([]byte(raw), &config) != nil || !config.Alert.Enabled || len(config.Alert.Recipients) == 0 {
			slog.Warn("timeout notification unavailable", "case", id)
			return
		}
		normalizeOpsEmailNotificationConfig(&config)
		subject := "Sub2API · 分组超时监测 · " + status
		body := fmt.Sprintf("<p>分组 #%d 的账号 #%d %s。</p><p>请在管理端查看超时隔离记录 #%d 和当前调度限制。</p>", groupID, accountID, status, id)
		for _, to := range config.Alert.Recipients {
			if err := s.mail.SendEmail(delivery, to, subject, body); err != nil {
				slog.Warn("timeout notification failed", "case", id)
			}
		}
	}()
}
