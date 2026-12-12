package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
)

const (
	iqTestDefaultMaxTokens = 16384
	iqTestMaxTokens        = 32768
	iqTestMaxTimeout       = 600
)

type IQTestRepository interface {
	IQTestScheduleRepository
	ReadIQPublic(context.Context, []int64, IQPublicFilter) ([]IQPublicRow, error)
	ListRunsByBatch(context.Context, string) ([]domain.IQTestRun, error)
	ListPrompts(context.Context) ([]domain.IQTestPrompt, error)
	GetPrompt(context.Context, int64) (*domain.IQTestPrompt, error)
	CreatePrompt(context.Context, *domain.IQTestPrompt) error
	UpdatePrompt(context.Context, *domain.IQTestPrompt) error
	DeletePrompt(context.Context, int64) error
	CreateRun(context.Context, *domain.IQTestRun) error
	CreateBatchRuns(context.Context, []domain.IQTestRun) error
	FinishRun(context.Context, *domain.IQTestRun) error
	QueueJudge(context.Context, int64) (*domain.IQTestRun, error)
	StartJudge(context.Context, int64) error
	FinishJudge(context.Context, *domain.IQTestRun) error
	ListBaselineScores(context.Context, *domain.IQTestRun) ([]float64, error)
	ListOverviewRuns(context.Context) ([]domain.IQTestOverviewRun, error)
	ListRuns(context.Context, domain.IQTestRunFilter) ([]domain.IQTestRun, int64, error)
	GetRun(context.Context, int64) (*domain.IQTestRun, error)
	ReviewRun(context.Context, int64, domain.IQTestReview) (*domain.IQTestRun, error)
	DeleteRun(context.Context, int64) error
}

type iqTestExecutor interface {
	RunIQTest(context.Context, int64, string, string, AccountTestOptions, func(TestEvent)) (IQTestExecution, error)
}

type IQTestService struct {
	IQTestRepository
	notificationEmailService *NotificationEmailService
	accounts                 AccountRepository
	gateway                  *GatewayService
	settings                 *SettingService
	executor                 iqTestExecutor
	slots                    chan struct{}
	judgeSlots               chan struct{}
	baseCtx                  context.Context
	cancel                   context.CancelFunc
	lifecycleMu              sync.Mutex
	tasks                    sync.WaitGroup
	scheduleLocation         *time.Location
	runningSchedules         sync.Map
}

func NewIQTestService(repo IQTestRepository, accounts AccountRepository, gateway *GatewayService, settings *SettingService, executor *AccountTestService, cfg *config.Config) *IQTestService {
	ctx, cancel := context.WithCancel(context.Background())
	return &IQTestService{
		IQTestRepository: repo, accounts: accounts, gateway: gateway, settings: settings, executor: executor,
		slots: make(chan struct{}, 4), judgeSlots: make(chan struct{}, 2),
		baseCtx: ctx, cancel: cancel, scheduleLocation: iqScheduleLocation(cfg),
	}
}

func ProvideIQTestService(repo IQTestRepository, accounts AccountRepository, gateway *GatewayService, settings *SettingService, executor *AccountTestService, cfg *config.Config, notifications *NotificationEmailService) *IQTestService {
	s := NewIQTestService(repo, accounts, gateway, settings, executor, cfg)
	s.notificationEmailService = notifications
	return s
}

func iqTestBadRequest(message string) error {
	return infraerrors.BadRequest("IQ_TEST_INVALID_INPUT", message)
}

var iqTestSlug = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,99}$")
var iqTestRenderModes = []string{"svg", "html", "markdown", "text", "json"}
var iqTestVerdicts = []string{"", "excellent", "normal", "degraded", "abnormal"}
var iqTestRunStatuses = []string{"", "running", "success", "failed", "timeout"}
var iqTestReasoningEfforts = []string{"", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

func normalizeIQTestPrompt(p *domain.IQTestPrompt) error {
	if !p.AllowPublic {
		p.PublicShowPrompt, p.PublicShowResponse = false, false
		p.PublicShowArtifact, p.PublicShowExplanation = false, false
	}
	if !isIQVisualMode(p.RenderMode) {
		p.PublicShowArtifact = false
	}
	p.Name = strings.TrimSpace(p.Name)
	if len(p.Name) == 0 || len(p.Name) > 200 || len(p.Description) > 16384 ||
		strings.TrimSpace(p.UserPrompt) == "" || len(p.UserPrompt) > 32768 || len(p.SystemPrompt) > 16384 {
		return iqTestBadRequest("Invalid benchmark prompt length")
	}
	if p.Slug != nil {
		slug := strings.TrimSpace(*p.Slug)
		if slug == "" {
			p.Slug = nil
		} else if !iqTestSlug.MatchString(slug) {
			return iqTestBadRequest("Invalid benchmark prompt slug")
		} else {
			p.Slug = &slug
		}
	}
	if !slices.Contains([]string{"svg", "reasoning", "coding", "instruction", "custom"}, p.Category) || !slices.Contains(iqTestRenderModes, p.RenderMode) {
		return iqTestBadRequest("Invalid category or render mode")
	}
	if p.MaxTokens == 0 {
		p.MaxTokens = iqTestDefaultMaxTokens
	}
	if p.TimeoutSeconds == 0 {
		p.TimeoutSeconds = 120
	}
	if p.MaxTokens < 1 || p.MaxTokens > iqTestMaxTokens || p.TimeoutSeconds < 1 || p.TimeoutSeconds > iqTestMaxTimeout ||
		(p.Temperature != nil && (*p.Temperature < 0 || *p.Temperature > 2)) ||
		!slices.Contains(iqTestReasoningEfforts, p.ReasoningEffort) {
		return iqTestBadRequest("Invalid execution options")
	}
	if len(p.ValidationRules) == 0 {
		p.ValidationRules = json.RawMessage("{}")
	}
	if !validIQScore(p.PassScore) || !validIQScore(p.ExcellentScore) || len(p.JudgeRubric) > 16384 {
		return iqTestBadRequest("Invalid rubric or benchmark score thresholds")
	}
	_, err := parseIQValidationRules(p.ValidationRules)
	return err
}

func (s *IQTestService) CreatePrompt(ctx context.Context, p *domain.IQTestPrompt) error {
	p.IsBuiltin = false
	if err := normalizeIQTestPrompt(p); err != nil {
		return err
	}
	return s.IQTestRepository.CreatePrompt(ctx, p)
}

func (s *IQTestService) UpdatePrompt(ctx context.Context, p *domain.IQTestPrompt) error {
	if err := normalizeIQTestPrompt(p); err != nil {
		return err
	}
	return s.IQTestRepository.UpdatePrompt(ctx, p)
}

func (s *IQTestService) ReviewRun(ctx context.Context, id int64, review domain.IQTestReview) (*domain.IQTestRun, error) {
	if review.AdminVerdict == nil && review.AdminNote == nil && review.IsPublic == nil {
		return nil, iqTestBadRequest("A review field is required")
	}
	if review.AdminVerdict != nil && !slices.Contains(iqTestVerdicts, *review.AdminVerdict) ||
		review.AdminNote != nil && len(*review.AdminNote) > 16384 {
		return nil, iqTestBadRequest("Invalid benchmark review")
	}
	return s.IQTestRepository.ReviewRun(ctx, id, review)
}

func (s *IQTestService) ListRuns(ctx context.Context, filter domain.IQTestRunFilter) ([]domain.IQTestRun, int64, error) {
	if !slices.Contains(iqTestRunStatuses, filter.Status) || !slices.Contains(iqTestVerdicts, filter.AdminVerdict) ||
		!slices.Contains(iqTestVerdicts, filter.AutoVerdict) || len(filter.Model) > 240 ||
		filter.BatchID != "" && !validIQBatchID(filter.BatchID) {
		return nil, 0, iqTestBadRequest("Invalid benchmark filter")
	}
	return s.IQTestRepository.ListRuns(ctx, filter)
}

type IQTestRequest struct {
	AccountID       int64   `json:"account_id"`
	GroupID         int64   `json:"group_id"`
	ModelID         string  `json:"model_id"`
	PromptID        int64   `json:"prompt_id"`
	CustomPrompt    string  `json:"custom_prompt"`
	RenderMode      string  `json:"render_mode"`
	ReasoningEffort *string `json:"reasoning_effort,omitempty"`
	MaxTokens       *int    `json:"max_tokens,omitempty"`
	TimeoutSeconds  *int    `json:"timeout_seconds,omitempty"`
}

func (s *IQTestService) RunAccount(ctx context.Context, input IQTestRequest) (*IQTestRunTask, error) {
	if input.AccountID <= 0 || input.GroupID != 0 {
		return nil, iqTestBadRequest("An account is required")
	}
	return s.run(ctx, input)
}

func (s *IQTestService) RunGroup(ctx context.Context, input IQTestRequest) (*IQTestRunTask, error) {
	if input.GroupID <= 0 || input.AccountID != 0 {
		return nil, iqTestBadRequest("A group is required")
	}
	return s.run(ctx, input)
}

func (s *IQTestService) prepareRun(ctx context.Context, input IQTestRequest) (*domain.IQTestPrompt, error) {
	if err := s.checkIQTestEnabled(ctx); err != nil {
		return nil, err
	}
	return s.prepareIQPrompt(ctx, input)
}

func (s *IQTestService) checkIQTestEnabled(ctx context.Context) error {
	flags, err := s.settings.GetIQTestSettings(ctx)
	if err != nil {
		return err
	}
	if !flags.Enabled {
		return infraerrors.Forbidden("IQ_TEST_DISABLED", "IQ benchmark is disabled")
	}
	return nil
}

func (s *IQTestService) prepareIQPrompt(ctx context.Context, input IQTestRequest) (*domain.IQTestPrompt, error) {
	hasCustom := strings.TrimSpace(input.CustomPrompt) != ""
	if input.ModelID == "" || len(input.ModelID) > 240 || input.PromptID < 0 || (input.PromptID > 0) == hasCustom {
		return nil, iqTestBadRequest("A model and one prompt source are required")
	}
	if input.ReasoningEffort != nil && !slices.Contains(iqTestReasoningEfforts, *input.ReasoningEffort) ||
		input.MaxTokens != nil && (*input.MaxTokens < 1 || *input.MaxTokens > iqTestMaxTokens) ||
		input.TimeoutSeconds != nil && (*input.TimeoutSeconds < 1 || *input.TimeoutSeconds > iqTestMaxTimeout) {
		return nil, iqTestBadRequest("Invalid execution options")
	}
	prompt := domain.IQTestPrompt{
		Name: "Custom prompt", Category: "custom", RenderMode: input.RenderMode, UserPrompt: input.CustomPrompt,
		PassScore: IQTestDefaultPassScore, ExcellentScore: IQTestDefaultExcellentScore,
	}
	if input.PromptID > 0 {
		stored, err := s.GetPrompt(ctx, input.PromptID)
		if err != nil {
			return nil, err
		}
		if !stored.Enabled {
			return nil, iqTestBadRequest("The selected prompt is disabled")
		}
		prompt = *stored
	} else if err := normalizeIQTestPrompt(&prompt); err != nil {
		return nil, err
	}
	if input.ReasoningEffort != nil {
		prompt.ReasoningEffort = *input.ReasoningEffort
	}
	if input.MaxTokens != nil {
		prompt.MaxTokens = *input.MaxTokens
	}
	if input.TimeoutSeconds != nil {
		prompt.TimeoutSeconds = *input.TimeoutSeconds
	}
	return &prompt, nil
}

func (s *IQTestService) run(ctx context.Context, input IQTestRequest) (*IQTestRunTask, error) {
	input.ModelID = strings.TrimSpace(input.ModelID)
	prompt, err := s.prepareRun(ctx, input)
	if err != nil {
		return nil, err
	}
	if !s.tryIQSlot() {
		return nil, errIQBusy
	}
	started := false
	defer func() {
		if !started {
			s.releaseIQSlot()
		}
	}()
	ctx, cancel := s.iqRunSetupContext(ctx)
	defer cancel()
	var candidates []*Account
	upstreamModel := input.ModelID
	run := &domain.IQTestRun{RequestedModel: input.ModelID, TargetType: domain.IQTestTargetAccount, TriggerSource: domain.IQTestTriggerManualAccount}
	if input.GroupID > 0 {
		candidates, upstreamModel, err = s.gateway.iqTestCandidates(ctx, input.GroupID, input.ModelID, s.settings.GetAccountSchedulingThresholds(ctx))
		if err != nil {
			return nil, err
		}
		run.TargetType, run.TriggerSource, run.GroupID = domain.IQTestTargetGroup, domain.IQTestTriggerManualGroup, &input.GroupID
	} else {
		account, err := s.accounts.GetByID(ctx, input.AccountID)
		if err != nil {
			return nil, err
		}
		candidates = []*Account{account}
	}
	if err := prepareIQRunRecord(run, candidates[0], prompt); err != nil {
		return nil, err
	}
	if err := s.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	started = true
	return s.startIQRunTask(*run, func(ctx context.Context, emit func(TestEvent)) (*domain.IQTestRun, error) {
		return s.executeAndSaveIQRun(ctx, run, candidates, upstreamModel, prompt, emit)
	}), nil
}

var errIQBusy = infraerrors.TooManyRequests("IQ_TEST_BUSY", "IQ benchmark is busy")

func (s *IQTestService) tryIQSlot() bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.baseCtx.Err() != nil {
		return false
	}
	select {
	case s.slots <- struct{}{}:
		s.tasks.Add(1)
		return true
	default:
		return false
	}
}

func (s *IQTestService) releaseIQSlot() {
	s.freeIQSlot()
	s.tasks.Done()
}

func (s *IQTestService) freeIQSlot() {
	<-s.slots
}

func prepareIQRunRecord(run *domain.IQTestRun, account *Account, prompt *domain.IQTestPrompt) error {
	if prompt.ID > 0 {
		run.PromptID = &prompt.ID
	}
	snapshot, err := json.Marshal(prompt)
	if err != nil {
		return err
	}
	run.PromptSnapshot = snapshot
	run.AccountID = &account.ID
	run.Status = domain.IQTestStatusRunning
	run.StartedAt = time.Now().UTC()
	return nil
}

func (s *IQTestService) executeAndSaveIQRun(ctx context.Context, run *domain.IQTestRun, candidates []*Account, model string, prompt *domain.IQTestPrompt, emit func(TestEvent)) (*domain.IQTestRun, error) {
	s.executeRun(ctx, run, candidates, model, prompt, emit)
	evaluateIQRunRules(run, prompt)
	baselineCtx, cancelBaseline := context.WithTimeout(ctx, 2*time.Second)
	_ = s.applyIQBaseline(baselineCtx, run, prompt)
	cancelBaseline()
	settingsCtx, cancelSettings := context.WithTimeout(ctx, 2*time.Second)
	judgeSettings, shouldJudge := s.autoJudgeSettings(settingsCtx, run, prompt)
	cancelSettings()
	if run.Decision != nil && shouldJudge && !iqJudgeMatches(run.Decision, judgeSettings) {
		shouldJudge = false
	}
	if shouldJudge {
		run.JudgeStatus = domain.IQTestJudgePending
	}
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelSave()
	if err := s.FinishRun(saveCtx, run); err != nil {
		logger.LegacyPrintf("service.iq_test", "Save IQ benchmark run %d: %v", run.ID, err)
		return nil, fmt.Errorf("save benchmark result: %w", err)
	}
	if shouldJudge {
		s.startIQJudge(run, prompt, judgeSettings)
	} else if run.Decision != nil {
		s.processIQDecision(run.ID)
	}
	return run, nil
}

func (s *IQTestService) executeRun(ctx context.Context, run *domain.IQTestRun, candidates []*Account, model string, prompt *domain.IQTestPrompt, emit func(TestEvent)) {
	started := time.Now()
	defer func() {
		if recovered := recover(); recovered != nil {
			finished := time.Now().UTC()
			latency := finished.Sub(started).Milliseconds()
			run.FinishedAt, run.LatencyMS = &finished, &latency
			run.Status = domain.IQTestStatusFailed
			run.ErrorMessage = "Benchmark execution failed unexpectedly"
			logger.LegacyPrintf("service.iq_test", "IQ benchmark run %d panicked: %s", run.ID, logredact.RedactText(fmt.Sprint(recovered)))
		}
	}()
	var result IQTestExecution
	var err error
	seconds := prompt.TimeoutSeconds
	if seconds <= 0 {
		seconds = 120
	}
	timeout := time.Duration(min(seconds, iqTestMaxTimeout)) * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	options := AccountTestOptions{SystemPrompt: prompt.SystemPrompt, MaxTokens: prompt.MaxTokens, Temperature: prompt.Temperature, ReasoningEffort: prompt.ReasoningEffort, Timeout: timeout}
	for i, candidate := range candidates[:min(2, len(candidates))] {
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		run.AccountID = &candidate.ID
		if i > 0 && emit != nil {
			emit(TestEvent{Type: "retry"})
		}
		result, err = s.executor.RunIQTest(ctx, candidate.ID, model, prompt.UserPrompt, options, emit)
		if err == nil {
			break
		}
	}
	finished := time.Now().UTC()
	run.FinishedAt = &finished
	latency := finished.Sub(started).Milliseconds()
	run.LatencyMS = &latency
	run.FirstTokenMS = result.FirstTokenMS
	run.ResolvedModel = result.ResolvedModel
	run.ResponseText, run.ThinkingText = result.ResponseText, result.ThinkingText
	run.OutputChars = utf8.RuneCountInString(result.ResponseText)
	if err == nil {
		run.Status = domain.IQTestStatusSuccess
		run.ExtractedArtifact, run.ArtifactMIME, run.FormatValid = iqTestValidateOutput(prompt, result.ResponseText)
		return
	}
	run.Status = domain.IQTestStatusFailed
	if errors.Is(err, context.DeadlineExceeded) {
		run.Status = domain.IQTestStatusTimeout
	}
	run.ErrorMessage = logredact.RedactText(err.Error())
	if len(run.ErrorMessage) > 4096 {
		run.ErrorMessage = strings.ToValidUTF8(run.ErrorMessage[:4096], "")
	}
}

func iqTestValidateOutput(prompt *domain.IQTestPrompt, output string) (artifact, mime string, valid bool) {
	trimmed := strings.TrimSpace(output)
	valid = trimmed != ""
	var rules iqFormatRules
	if len(prompt.ValidationRules) > 0 && json.Unmarshal(prompt.ValidationRules, &rules) != nil {
		return "", "", false
	}
	if rules.ExactText != nil && trimmed != *rules.ExactText {
		valid = false
	}
	switch prompt.RenderMode {
	case "svg":
		svg, err := sanitizeIQTestSVG(output)
		if err != nil {
			return "", "", false
		}
		return svg, "image/svg+xml", valid
	case "html":
		outputHTML, err := sanitizeIQTestHTML(output)
		if err != nil {
			return "", "", false
		}
		return outputHTML, "text/html", valid
	case "json":
		if strings.HasPrefix(trimmed, "```") && strings.HasSuffix(trimmed, "```") {
			header, body, ok := strings.Cut(trimmed, "\n")
			if ok && (strings.TrimSpace(header) == "```json" || strings.TrimSpace(header) == "```") {
				trimmed = strings.TrimSpace(strings.TrimSuffix(body, "```"))
			}
		}
		if !json.Valid([]byte(trimmed)) {
			return "", "", false
		}
		if len(rules.RequiredKeys) > 0 {
			var obj map[string]json.RawMessage
			if json.Unmarshal([]byte(trimmed), &obj) != nil {
				valid = false
			}
			for _, key := range rules.RequiredKeys {
				if _, exists := obj[key]; !exists {
					valid = false
				}
			}
		}
		return trimmed, "application/json", valid
	default:
		return "", "", valid
	}
}
