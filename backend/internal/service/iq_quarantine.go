package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// IQQuarantineRepository extends the test repository with quarantine and mail operations.
type IQQuarantineRepository interface {
	iqQuarantineStore
	iqMailRepository
}

type iqQuarantineStore interface {
	IQPendingDecisions(context.Context) ([]int64, error)
	IQDecisionContext(context.Context, int64) (*domain.IQDecisionContext, error)
	IQBaselineComparable(context.Context, *domain.IQTestRun) (bool, error)
	ApplyIQDecision(context.Context, *domain.IQQuarantineDecision, func(context.Context, int64) error) (bool, error)
	IQDueRecoveries(context.Context) ([]int64, error)
	GetIQQuarantine(context.Context, int64) (*domain.IQQuarantine, error)
	ListIQQuarantines(context.Context, domain.IQQuarantineFilter) ([]domain.IQQuarantine, int64, error)
	ClaimIQRecovery(context.Context, *domain.IQQuarantine, *domain.IQTestRun, bool, *time.Time, string) error
	ChangeIQQuarantine(context.Context, int64, int64, string) (int64, error)
	OverrideIQAccount(context.Context, int64, int64, string, func(context.Context, int64) error) error
}

func (s *IQTestService) IQTimezone() string { return s.scheduleLocation.String() }

func NormalizeIQEmails(emails []string) ([]string, error) {
	if len(emails) > 20 {
		return nil, iqTestBadRequest("At most 20 IQ notification addresses are supported")
	}
	var out []string
	for _, raw := range emails {
		address := strings.TrimSpace(raw)
		parsed, err := mail.ParseAddress(address)
		if err != nil || parsed.Address != address || len(address) > 254 || strings.ContainsAny(raw, "\r\n") {
			return nil, iqTestBadRequest("Invalid IQ notification email address")
		}
		if !slices.ContainsFunc(out, func(v string) bool { return strings.EqualFold(v, address) }) {
			out = append(out, address)
		}
	}
	return out, nil
}

func (s *IQTestService) validateIQPolicy(ctx context.Context, p *domain.IQQuarantinePolicy) error {
	if p == nil {
		return nil
	}
	if p.Mode == "" {
		p.Mode = "off"
	}
	if p.RecoveryCron == "" {
		p.RecoveryCron = "*/15 * * * *"
	}
	if p.RecoveryPasses == 0 {
		p.RecoveryPasses = 2
	}
	if p.MinAvailable == 0 {
		p.MinAvailable = 1
	}
	if !slices.Contains([]string{"off", "observe", "auto"}, p.Mode) || p.MinAvailable < 1 || p.RecoveryPasses < 1 || p.RecoveryPasses > 5 {
		return iqTestBadRequest("Invalid quarantine mode, capacity or recovery threshold")
	}
	p.RecoveryCron = strings.TrimSpace(p.RecoveryCron)
	spec, err := parseIQSchedule(p.RecoveryCron, s.scheduleLocation)
	if err != nil {
		return err
	}
	now := time.Now()
	if err = validateIQScheduleInterval(spec, now); err != nil {
		return err
	}
	if nextIQScheduleRun(spec, now) == nil {
		return iqTestBadRequest("Recovery cron has no upcoming execution")
	}
	p.Emails, err = NormalizeIQEmails(p.Emails)
	if err != nil {
		return err
	}
	if p.Mode == "auto" && (p.NotifyQuarantined || p.NotifyReleased) && len(p.Emails) == 0 {
		flags, err := s.settings.GetIQTestSettings(ctx)
		if err != nil {
			return err
		}
		if len(flags.NotifyEmails) == 0 {
			return iqTestBadRequest("Configure at least one IQ notification address")
		}
	}
	return nil
}

func iqDecisionProfile(flags IQTestSettings, prompt *domain.IQTestPrompt, model string) *domain.IQDecisionContext {
	d := &domain.IQDecisionContext{UpstreamModel: model}
	if prompt.JudgeEnabled && flags.judgeConfigured() {
		d.JudgeID, d.JudgeModel, d.JudgeEffort = flags.JudgeAccountID, flags.JudgeModelID, flags.JudgeReasoningEffort
	}
	return d
}

func iqJudgeMatches(d *domain.IQDecisionContext, flags IQTestSettings) bool {
	return flags.judgeConfigured() && flags.JudgeAccountID == d.JudgeID && flags.JudgeModelID == d.JudgeModel && flags.JudgeReasoningEffort == d.JudgeEffort
}

func iqReliableScore(run *domain.IQTestRun, p *domain.IQTestPrompt) bool {
	if run.AccountID == nil || run.Status != domain.IQTestStatusSuccess || !run.FormatValid || run.AutoScore == nil || run.AdminVerdict != "" || run.Decision == nil {
		return false
	}
	if p.JudgeEnabled {
		return run.Decision.JudgeID > 0 && run.Decision.JudgeID != *run.AccountID && run.JudgeStatus == domain.IQTestJudgeCompleted && run.JudgeScore != nil
	}
	return iqHasBusinessRules(p) && run.JudgeStatus == domain.IQTestJudgeSkipped
}

func (s *IQTestService) fenceIQAccount(ctx context.Context, id int64) error {
	if f, ok := s.accounts.(IQDispatchFencer); ok {
		return f.FenceIQDispatch(ctx, id)
	}
	return nil
}

func (s *IQTestService) refreshIQAccount(ctx context.Context, id int64) {
	if cache, ok := s.accounts.(interface {
		RefreshIQSchedulerAccount(context.Context, int64) error
	}); ok {
		if err := cache.RefreshIQSchedulerAccount(ctx, id); err != nil {
			logger.LegacyPrintf("service.iq_test", "Refresh IQ account %d: %v", id, err)
		}
	}
}

// A final score is a durable work item. A failed transaction remains eligible for the next scan.
func (s *IQTestService) processIQDecision(id int64) {
	store, ok := s.IQTestRepository.(iqQuarantineStore)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(s.baseCtx, 15*time.Second)
	defer cancel()
	if err := s.decideIQRun(ctx, store, id); err != nil && !errors.Is(err, domain.ErrIQTestNotFound) && ctx.Err() == nil {
		logger.LegacyPrintf("service.iq_test", "Apply IQ decision %d: %v", id, err)
	}
}

func (s *IQTestService) decideIQRun(ctx context.Context, store iqQuarantineStore, id int64) error {
	d, err := store.IQDecisionContext(ctx, id)
	if err != nil || d == nil {
		return err
	}
	run, err := s.GetRun(ctx, id)
	if err != nil {
		return err
	}
	run.Decision = d
	decision := domain.IQQuarantineDecision{Run: run}
	flags, err := s.settings.GetIQTestSettings(ctx)
	if err != nil {
		return err
	}
	if d.QuarantineID > 0 {
		q, err := store.GetIQQuarantine(ctx, d.QuarantineID)
		if err != nil {
			return err
		}
		decision.Snapshot = q.Snapshot
		decision.Recovered = flags.Enabled && iqRecoveryPassed(run, &q.Snapshot) && (!q.Snapshot.Prompt.JudgeEnabled || iqJudgeMatches(d, flags))
	} else if flags.Enabled && run.TriggerSource == domain.IQTestTriggerScheduled && d.DueAt != nil && run.AccountID != nil && run.ScheduleID != nil && run.GroupID != nil && run.PromptID != nil && (run.AutoVerdict == "degraded" || run.BaselineScore == nil) {
		if err = s.prepareIQDecision(ctx, store, flags, &decision); err != nil && !errors.Is(err, domain.ErrIQTestNotFound) {
			return err
		}
	}
	changed, err := store.ApplyIQDecision(ctx, &decision, s.fenceIQAccount)
	if err == nil && changed {
		s.refreshIQAccount(ctx, *run.AccountID)
	}
	return err
}

func iqRecoveryPassed(r *domain.IQTestRun, snap *domain.IQQuarantineSnapshot) bool {
	return iqReliableScore(r, &snap.Prompt) && r.ResolvedModel == snap.ResolvedModel &&
		(r.AutoVerdict == "normal" || r.AutoVerdict == "excellent") &&
		*r.AutoScore >= snap.Prompt.PassScore && (snap.BaselineScore == nil || *r.AutoScore-*snap.BaselineScore > iqDegradationDelta)
}

func (s *IQTestService) prepareIQDecision(ctx context.Context, store iqQuarantineStore, flags IQTestSettings, out *domain.IQQuarantineDecision) error {
	r := out.Run
	plan, err := s.GetSchedule(ctx, *r.ScheduleID)
	if err != nil {
		return err
	}
	if !plan.Enabled || plan.Revision != r.Decision.Revision || plan.Quarantine == nil || plan.Quarantine.Mode == "off" {
		return nil
	}
	policy := *plan.Quarantine
	if len(policy.Emails) == 0 {
		policy.Emails = flags.NotifyEmails
	}
	var prompt domain.IQTestPrompt
	if err = json.Unmarshal(r.PromptSnapshot, &prompt); err != nil {
		return err
	}
	if !iqReliableScore(r, &prompt) || prompt.JudgeEnabled && !iqJudgeMatches(r.Decision, flags) {
		return nil
	}
	// A missing score may mean the original history query timed out. Keep the
	// decision pending on read failure instead of treating it as a cold start.
	if r.BaselineScore == nil {
		if err = s.applyIQBaseline(ctx, r, &prompt); err != nil {
			return err
		}
	}
	if r.AutoVerdict != "degraded" {
		return nil
	}
	a, err := s.accounts.GetByID(ctx, *r.AccountID)
	if err != nil {
		return err
	}
	g, err := s.gateway.groupRepo.GetByIDLite(ctx, *r.GroupID)
	if err != nil {
		return err
	}
	out.Snapshot = domain.IQQuarantineSnapshot{Policy: policy, Prompt: prompt, Decision: *r.Decision, GroupName: g.Name, ScheduleName: plan.Name, ModelID: r.RequestedModel, ResolvedModel: r.ResolvedModel, Score: *r.AutoScore, BaselineScore: r.BaselineScore}
	out.Reason = "degraded"
	if *r.AutoScore >= prompt.PassScore {
		comparable, err := store.IQBaselineComparable(ctx, r)
		if err != nil {
			return err
		}
		if !comparable || r.BaselineScore == nil || *r.AutoScore-*r.BaselineScore > iqDegradationDelta {
			out.Reason = "incomparable"
			return nil
		}
	}
	switch {
	case a.IQManualOverride:
		out.Reason = "override"
		return nil
	case !slices.Contains(a.GroupIDs, g.ID) || !g.IsActive() || !a.Schedulable || !a.IsActive():
		out.Reason = "unavailable"
		return nil
	case len(a.GroupIDs) > 1 && !policy.AllowShared:
		out.Reason = "shared"
		return nil
	}
	out.Candidates = map[int64][][]int64{}
	thresholds := s.settings.GetAccountSchedulingThresholds(ctx)
	for _, groupID := range a.GroupIDs {
		group := g
		if groupID != g.ID {
			group, err = s.gateway.groupRepo.GetByIDLite(ctx, groupID)
			if err != nil {
				return err
			}
		}
		if reason := s.iqGroupCapacity(ctx, group, a, thresholds, out); reason != "" {
			out.Reason = reason
			return nil
		}
	}
	if policy.Mode == "observe" {
		out.Reason = "observe"
		return nil
	}
	spec, err := parseIQSchedule(policy.RecoveryCron, s.scheduleLocation)
	if err != nil {
		return err
	}
	out.NextRunAt = nextIQScheduleRun(spec, time.Now())
	return nil
}

// Account isolation spans every model. Check each declared model separately so
// two different backups can cover two models. Unbounded mappings need a peer
// that supports the same patterns or has no model restriction.
func (s *IQTestService) iqGroupCapacity(ctx context.Context, g *Group, a *Account, thresholds map[string]int, out *domain.IQQuarantineDecision) string {
	r := out.Run
	if !g.IsActive() || g.ID == *r.GroupID && !g.ModelAllowlist.Allows(r.RequestedModel) {
		return "unavailable"
	}
	models := []string{}
	add := func(model string) {
		if model != "" && !strings.Contains(model, "*") && g.ModelAllowlist.Allows(model) && !slices.Contains(models, model) {
			models = append(models, model)
		}
	}
	add(r.RequestedModel)
	open := !g.ModelAllowlist.Enabled
	if !open {
		for _, model := range g.ModelAllowlist.Models {
			open = open || strings.Contains(model, "*")
			add(model)
		}
	}
	if g.ModelRoutingEnabled {
		for model, ids := range g.ModelRouting {
			if slices.Contains(ids, a.ID) {
				if strings.Contains(model, "*") && open && len(ids) <= out.Snapshot.Policy.MinAvailable {
					return "capacity"
				}
				add(model)
			}
		}
	}
	mapping := a.GetModelMapping()
	var patterns []string
	for model := range mapping {
		add(model)
		if open && strings.Contains(model, "*") {
			patterns = append(patterns, model)
		}
	}
	for _, requested := range models {
		if requested != r.RequestedModel && g.Platform != PlatformComposite && !s.gateway.isModelSupportedByAccountWithContext(ctx, a, requested) {
			continue
		}
		candidates, model, err := s.gateway.iqTestCandidates(ctx, g.ID, requested, thresholds)
		if errors.Is(err, errIQNoCandidate) {
			out.Snapshot.SpareCount = new(int)
			return "capacity"
		}
		if err != nil || g.ID == *r.GroupID && requested == r.RequestedModel && model != r.Decision.UpstreamModel {
			return "unavailable"
		}
		routed := g.GetRoutingAccountIDs(model)
		var spare []int64
		for _, other := range candidates {
			// A different first choice has already failed this run.
			if other.ID == a.ID || other.ID == r.Decision.FirstAccountID ||
				slices.Contains(routed, a.ID) && !slices.Contains(routed, other.ID) {
				continue
			}
			if open && len(other.GetModelMapping()) > 0 && !other.IsOpenAIPassthroughEnabled() {
				if len(mapping) == 0 || !iqCoversPatterns(other.GetModelMapping(), patterns) {
					continue
				}
			}
			spare = append(spare, other.ID)
		}
		out.Candidates[g.ID] = append(out.Candidates[g.ID], spare)
		if out.Snapshot.SpareCount == nil || len(spare) < *out.Snapshot.SpareCount {
			out.Snapshot.SpareCount = new(len(spare))
		}
		if len(spare) < out.Snapshot.Policy.MinAvailable {
			return "capacity"
		}
	}
	if len(out.Candidates[g.ID]) == 0 {
		return "unavailable"
	}
	return ""
}

func iqCoversPatterns(mapping map[string]string, patterns []string) bool {
	for _, pattern := range patterns {
		if _, ok := mapping[pattern]; !ok {
			return false
		}
	}
	return true
}
