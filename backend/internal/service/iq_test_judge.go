package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
)

const (
	iqJudgeArtifactLimit  = 64 << 10
	iqJudgeTextLimit      = 32 << 10
	iqJudgeResultLimit    = 32 << 10
	iqJudgeDefaultTokens  = 4096
	iqJudgeThinkingTokens = 12288
)

type iqJudgeRequestContextKey struct{}

func (s *IQTestService) autoJudgeSettings(ctx context.Context, run *domain.IQTestRun, prompt *domain.IQTestPrompt) (IQTestSettings, bool) {
	if run.Status != domain.IQTestStatusSuccess || !prompt.JudgeEnabled || s.settings == nil {
		return IQTestSettings{}, false
	}
	settings, err := s.settings.GetIQTestSettings(ctx)
	if err != nil {
		logger.LegacyPrintf("service.iq_test", "Read judge settings for IQ benchmark %d: %s", run.ID, logredact.RedactText(err.Error()))
		return IQTestSettings{}, false
	}
	return settings, settings.judgeConfigured()
}

func (s *IQTestService) RejudgeRun(ctx context.Context, id int64) (*domain.IQTestRun, error) {
	ctx, cancelSetup := s.iqRunSetupContext(ctx)
	defer cancelSetup()
	settings, err := s.settings.GetIQTestSettings(ctx)
	if err != nil {
		return nil, err
	}
	if err := validateIQJudgeAccount(ctx, settings, s.accounts); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.retainIQJudgeTask() {
		return nil, errIQBusy
	}
	// Finish the queue update once accepted so a disconnected caller cannot strand it.
	queueCtx, cancelQueue := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelQueue()
	run, err := s.QueueJudge(queueCtx, id)
	if err != nil {
		s.tasks.Done()
		return nil, err
	}
	go s.runIQJudge(*run, iqHistoricalJudgePrompt(run), settings, true)
	return run, nil
}

func (s *IQTestService) retainIQJudgeTask() bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.baseCtx.Err() != nil {
		return false
	}
	s.tasks.Add(1)
	return true
}

func (s *IQTestService) startIQJudge(run *domain.IQTestRun, prompt *domain.IQTestPrompt, settings IQTestSettings) {
	if !s.retainIQJudgeTask() {
		stoppedRun := *run
		s.saveIQJudgeFailure(&stoppedRun, context.Canceled)
		return
	}
	go s.runIQJudge(*run, *prompt, settings, false)
}

func (s *IQTestService) runIQJudge(run domain.IQTestRun, prompt domain.IQTestPrompt, settings IQTestSettings, manual bool) {
	defer s.tasks.Done()
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.LegacyPrintf("service.iq_test", "Judge for IQ benchmark %d panicked: %s", run.ID, logredact.RedactText(fmt.Sprint(recovered)))
			s.saveIQJudgeFailure(&run, errors.New("AI judge failed unexpectedly"))
		}
	}()
	select {
	case s.judgeSlots <- struct{}{}:
		defer func() { <-s.judgeSlots }()
	case <-s.baseCtx.Done():
		s.saveIQJudgeFailure(&run, s.baseCtx.Err())
		return
	}
	timeout := time.Duration(settings.JudgeTimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(s.baseCtx, timeout)
	defer cancel()
	if err := s.StartJudge(ctx, run.ID); err != nil {
		if !errors.Is(err, domain.ErrIQTestNotFound) && !errors.Is(err, domain.ErrIQTestConflict) {
			s.saveIQJudgeFailure(&run, err)
		}
		return
	}
	run.JudgeStatus = domain.IQTestJudgeRunning
	if manual && run.PromptID != nil {
		// Reuse the historical question and rules. A manual rejudge can apply a revised rubric.
		if current, err := s.GetPrompt(ctx, *run.PromptID); err == nil && current != nil {
			prompt.JudgeRubric = current.JudgeRubric
		}
	}
	if run.RuleScore == nil {
		evaluateIQRunRules(&run, &prompt)
	}
	maxTokens := iqJudgeDefaultTokens
	if settings.JudgeReasoningEffort != "" {
		// Reserve room for the final JSON on providers whose thinking shares the output budget.
		maxTokens = iqJudgeThinkingTokens
	}
	result, err := s.executor.RunIQTest(context.WithValue(ctx, iqJudgeRequestContextKey{}, true), settings.JudgeAccountID, settings.JudgeModelID,
		iqJudgePrompt(&run, &prompt), AccountTestOptions{
			SystemPrompt: iqJudgeSystemPrompt, MaxTokens: maxTokens, Timeout: timeout, ReasoningEffort: settings.JudgeReasoningEffort,
		}, nil)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		s.saveIQJudgeFailure(&run, err)
		return
	}
	judgement, err := parseIQJudgeOutput(result.ResponseText)
	if err != nil {
		s.saveIQJudgeFailure(&run, err)
		return
	}
	model := boundIQJudgeText(strings.ReplaceAll(result.ResolvedModel, "\x00", ""), 256)
	if model == "" {
		model = settings.JudgeModelID
	}
	judgement.Summary = logredact.RedactText(judgement.Summary)
	run.JudgeStatus, run.JudgeError = domain.IQTestJudgeCompleted, ""
	run.JudgeModel, run.JudgeScore, run.JudgeSummary, run.JudgeDimensions = &model, &judgement.Score, &judgement.Summary, judgement.Dimensions
	score := composeIQJudgeScore(run.RuleScore, judgement.Score, iqHasBusinessRules(&prompt), run.FormatValid)
	run.AutoScore = &score
	_ = s.applyIQBaseline(ctx, &run, &prompt)
	if err := s.saveIQJudgeResult(&run); err != nil && !errors.Is(err, domain.ErrIQTestNotFound) && !errors.Is(err, domain.ErrIQTestConflict) {
		s.saveIQJudgeFailure(&run, errors.New("could not save AI judge result"))
	}
}

func (s *IQTestService) saveIQJudgeFailure(run *domain.IQTestRun, err error) {
	run.JudgeStatus = domain.IQTestJudgeFailed
	run.JudgeError = boundIQJudgeText(strings.ReplaceAll(logredact.RedactText(err.Error()), "\x00", ""), 4096)
	_ = s.saveIQJudgeResult(run)
}

func (s *IQTestService) saveIQJudgeResult(run *domain.IQTestRun) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.baseCtx), 5*time.Second)
	defer cancel()
	err := s.FinishJudge(ctx, run)
	if err == nil && run.Decision != nil {
		s.processIQDecision(run.ID)
	}
	if err != nil && !errors.Is(err, domain.ErrIQTestNotFound) && !errors.Is(err, domain.ErrIQTestConflict) {
		logger.LegacyPrintf("service.iq_test", "Save judge result for IQ benchmark %d: %s", run.ID, logredact.RedactText(err.Error()))
	}
	return err
}

func iqHistoricalJudgePrompt(run *domain.IQTestRun) domain.IQTestPrompt {
	prompt := domain.IQTestPrompt{
		RenderMode: "text", PassScore: IQTestDefaultPassScore, ExcellentScore: IQTestDefaultExcellentScore,
	}
	switch run.ArtifactMIME {
	case "image/svg+xml":
		prompt.RenderMode = "svg"
	case "text/html":
		prompt.RenderMode = "html"
	case "application/json":
		prompt.RenderMode = "json"
	}
	snapshot := prompt
	if json.Unmarshal(run.PromptSnapshot, &snapshot) == nil && slices.Contains(iqTestRenderModes, snapshot.RenderMode) {
		return snapshot
	}
	return prompt
}

func composeIQJudgeScore(ruleScore *float64, judgeScore float64, businessRules, formatValid bool) float64 {
	if !formatValid {
		return 0
	}
	if ruleScore == nil || !businessRules {
		return judgeScore
	}
	weighted := 0.3*(*ruleScore) + 0.7*judgeScore
	if *ruleScore < 50 {
		return min(weighted, 55)
	}
	return weighted
}
