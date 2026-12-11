package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
)

const (
	SettingKeyIQTestEnabled           = "iq_test_enabled"
	SettingKeyIQTestPublicEnabled     = "iq_test_public_enabled"
	SettingKeyIQTestPublicRequireAuth = "iq_test_public_require_auth"
	iqTestDefaultMaxTokens            = 8192
	iqTestMaxTokens                   = 32768
)

type IQTestSettings struct {
	Enabled           bool `json:"iq_test_enabled"`
	PublicEnabled     bool `json:"iq_test_public_enabled"`
	PublicRequireAuth bool `json:"iq_test_public_require_auth"`
}

func (s *SettingService) GetIQTestSettings(ctx context.Context) (IQTestSettings, error) {
	values, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyIQTestEnabled, SettingKeyIQTestPublicEnabled, SettingKeyIQTestPublicRequireAuth,
	})
	if err != nil {
		return IQTestSettings{PublicRequireAuth: true}, err
	}
	return IQTestSettings{
		Enabled:           values[SettingKeyIQTestEnabled] == "true",
		PublicEnabled:     values[SettingKeyIQTestPublicEnabled] == "true",
		PublicRequireAuth: values[SettingKeyIQTestPublicRequireAuth] != "false",
	}, nil
}

func (s *SettingService) UpdateIQTestSettings(ctx context.Context, settings IQTestSettings) error {
	return s.settingRepo.SetMultiple(ctx, map[string]string{
		SettingKeyIQTestEnabled:           strconv.FormatBool(settings.Enabled),
		SettingKeyIQTestPublicEnabled:     strconv.FormatBool(settings.PublicEnabled),
		SettingKeyIQTestPublicRequireAuth: strconv.FormatBool(settings.PublicRequireAuth),
	})
}

type IQTestRepository interface {
	IQTestScheduleRepository
	ListRunsByBatch(context.Context, string) ([]domain.IQTestRun, error)
	ListPrompts(context.Context) ([]domain.IQTestPrompt, error)
	GetPrompt(context.Context, int64) (*domain.IQTestPrompt, error)
	CreatePrompt(context.Context, *domain.IQTestPrompt) error
	UpdatePrompt(context.Context, *domain.IQTestPrompt) error
	DeletePrompt(context.Context, int64) error
	CreateRun(context.Context, *domain.IQTestRun) error
	FinishRun(context.Context, *domain.IQTestRun) error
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
	accounts         AccountRepository
	gateway          *GatewayService
	settings         *SettingService
	executor         iqTestExecutor
	slots            chan struct{}
	scheduleLocation *time.Location
	runningSchedules sync.Map
}

func NewIQTestService(repo IQTestRepository, accounts AccountRepository, gateway *GatewayService, settings *SettingService, executor *AccountTestService, cfg *config.Config) *IQTestService {
	return &IQTestService{IQTestRepository: repo, accounts: accounts, gateway: gateway, settings: settings, executor: executor, slots: make(chan struct{}, 2), scheduleLocation: iqScheduleLocation(cfg)}
}

func iqTestBadRequest(message string) error {
	return infraerrors.BadRequest("IQ_TEST_INVALID_INPUT", message)
}

var iqTestSlug = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,99}$")
var iqTestRenderModes = []string{"svg", "html", "markdown", "text", "json"}
var iqTestVerdicts = []string{"", "excellent", "normal", "degraded", "abnormal"}
var iqTestRunStatuses = []string{"", "running", "success", "failed", "timeout"}
var iqTestReasoningEfforts = []string{"", "minimal", "low", "medium", "high", "xhigh", "max"}

type iqValidationRules struct {
	ExactText    *string  `json:"exact_text"`
	RequiredKeys []string `json:"required_keys"`
}

func normalizeIQTestPrompt(p *domain.IQTestPrompt) error {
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
	if p.MaxTokens < 1 || p.MaxTokens > iqTestMaxTokens || p.TimeoutSeconds < 1 || p.TimeoutSeconds > 300 ||
		(p.Temperature != nil && (*p.Temperature < 0 || *p.Temperature > 2)) ||
		!slices.Contains(iqTestReasoningEfforts, p.ReasoningEffort) {
		return iqTestBadRequest("Invalid execution options")
	}
	if len(p.ValidationRules) == 0 {
		p.ValidationRules = json.RawMessage("{}")
	}
	var rules iqValidationRules
	if len(p.ValidationRules) > 8192 || !strings.HasPrefix(strings.TrimSpace(string(p.ValidationRules)), "{") || json.Unmarshal(p.ValidationRules, &rules) != nil {
		return iqTestBadRequest("Validation rules must be a JSON object")
	}
	return nil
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
	if !slices.Contains(iqTestRunStatuses, filter.Status) || !slices.Contains(iqTestVerdicts, filter.AdminVerdict) || len(filter.Model) > 240 ||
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
}

func (s *IQTestService) RunAccount(ctx context.Context, input IQTestRequest, start func(), emit func(TestEvent)) (*domain.IQTestRun, error) {
	if input.AccountID <= 0 || input.GroupID != 0 {
		return nil, iqTestBadRequest("An account is required")
	}
	return s.run(ctx, input, start, emit)
}

func (s *IQTestService) RunGroup(ctx context.Context, input IQTestRequest) (*domain.IQTestRun, error) {
	if input.GroupID <= 0 || input.AccountID != 0 {
		return nil, iqTestBadRequest("A group is required")
	}
	return s.run(ctx, input, nil, nil)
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
		input.MaxTokens != nil && (*input.MaxTokens < 1 || *input.MaxTokens > iqTestMaxTokens) {
		return nil, iqTestBadRequest("Invalid execution options")
	}
	prompt := domain.IQTestPrompt{Name: "Custom prompt", Category: "custom", RenderMode: input.RenderMode, UserPrompt: input.CustomPrompt}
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
	return &prompt, nil
}

func (s *IQTestService) run(ctx context.Context, input IQTestRequest, start func(), emit func(TestEvent)) (*domain.IQTestRun, error) {
	input.ModelID = strings.TrimSpace(input.ModelID)
	prompt, err := s.prepareRun(ctx, input)
	if err != nil {
		return nil, err
	}
	if !s.tryIQSlot() {
		return nil, errIQBusy
	}
	defer s.releaseIQSlot()
	var candidates []*Account
	upstreamModel := input.ModelID
	run := &domain.IQTestRun{RequestedModel: input.ModelID, Status: domain.IQTestStatusRunning, TargetType: domain.IQTestTargetAccount, TriggerSource: domain.IQTestTriggerManualAccount}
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
	return s.runIQCandidates(ctx, run, candidates, upstreamModel, prompt, start, emit)
}

var errIQBusy = infraerrors.TooManyRequests("IQ_TEST_BUSY", "IQ benchmark is busy")

func (s *IQTestService) tryIQSlot() bool {
	select {
	case s.slots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *IQTestService) releaseIQSlot() {
	<-s.slots
}

func (s *IQTestService) runIQCandidates(ctx context.Context, run *domain.IQTestRun, candidates []*Account, model string, prompt *domain.IQTestPrompt, start func(), emit func(TestEvent)) (*domain.IQTestRun, error) {
	if prompt.ID > 0 {
		run.PromptID = &prompt.ID
	}
	snapshot, err := json.Marshal(prompt)
	if err != nil {
		return nil, err
	}
	run.PromptSnapshot = snapshot
	run.AccountID = &candidates[0].ID
	run.StartedAt = time.Now().UTC()
	createCtx := ctx
	if run.BatchID != nil {
		// Record every selected account even if the caller disconnects.
		var cancel context.CancelFunc
		createCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
	}
	err = s.CreateRun(createCtx, run)
	if err != nil {
		return nil, err
	}
	if start != nil {
		start()
	}
	s.executeRun(ctx, run, candidates, model, prompt, emit)
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelSave()
	if err = s.FinishRun(saveCtx, run); err != nil {
		return nil, fmt.Errorf("save benchmark result: %w", err)
	}
	return run, nil
}

func (s *IQTestService) executeRun(ctx context.Context, run *domain.IQTestRun, candidates []*Account, model string, prompt *domain.IQTestPrompt, emit func(TestEvent)) {
	var result IQTestExecution
	var err error
	timeout := time.Duration(prompt.TimeoutSeconds) * time.Second
	options := AccountTestOptions{SystemPrompt: prompt.SystemPrompt, MaxTokens: prompt.MaxTokens, Temperature: prompt.Temperature, ReasoningEffort: prompt.ReasoningEffort, Timeout: timeout}
	for _, candidate := range candidates[:min(2, len(candidates))] {
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		run.AccountID = &candidate.ID
		result, err = s.executor.RunIQTest(ctx, candidate.ID, model, prompt.UserPrompt, options, emit)
		if err == nil {
			break
		}
	}
	finished := time.Now().UTC()
	run.FinishedAt = &finished
	latency := finished.Sub(run.StartedAt).Milliseconds()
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
	var rules iqValidationRules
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
