package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

const iqJudgeTestJSON = `{"score":90,"verdict":"excellent","dimensions":{"correctness":99},"summary":"回答正确。"}`

func TestIQTestJudgeOutput(t *testing.T) {
	for _, text := range []string{iqJudgeTestJSON, "\n```json\n" + iqJudgeTestJSON + "\n```\n", "```JSON\r\n" + iqJudgeTestJSON + "\r\n```", "```\n" + iqJudgeTestJSON + "\n```"} {
		got, err := parseIQJudgeOutput(text)
		require.NoError(t, err)
		require.Equal(t, iqJudgeResult{Score: 90, Verdict: "excellent", Dimensions: map[string]float64{"correctness": 99}, Summary: "回答正确。"}, got)
	}
	for _, text := range []string{
		"", "{}", "[]", "null", iqJudgeTestJSON + " {}", "answer: " + iqJudgeTestJSON,
		"```python\n" + iqJudgeTestJSON + "\n```", iqJudgeTestJSON + strings.Repeat("a", iqJudgeResultLimit),
		strings.Replace(iqJudgeTestJSON, "90", "-1", 1), strings.Replace(iqJudgeTestJSON, "90", "100.1", 1),
		strings.Replace(iqJudgeTestJSON, "90", "null", 1), strings.Replace(iqJudgeTestJSON, "90", `"90"`, 1),
		strings.Replace(iqJudgeTestJSON, "99", "null", 1), strings.Replace(iqJudgeTestJSON, "99", "101", 1),
		strings.Replace(iqJudgeTestJSON, "99", `99,"correctness":100`, 1), strings.Replace(iqJudgeTestJSON, "90", `90,"score":100`, 1),
		strings.Replace(iqJudgeTestJSON, "excellent", "OK", 1), strings.Replace(iqJudgeTestJSON, "回答正确。", "  ", 1),
		strings.Replace(iqJudgeTestJSON, `"summary"`, `"Summary"`, 1), strings.Replace(iqJudgeTestJSON, `{"correctness":99}`, `[]`, 1),
		strings.Replace(iqJudgeTestJSON, "回答正确。", `\u0000`, 1),
	} {
		_, err := parseIQJudgeOutput(text)
		require.ErrorIs(t, err, errIQJudgeInvalidJSON, "input: %.300s", text)
	}
}

func TestIQTestJudgeScoreComposition(t *testing.T) {
	for _, tc := range []struct {
		name              string
		rule, judge, want float64
		business, valid   bool
	}{
		{"format only", 100, 90, 90, false, true},
		{"weighted", 60, 90, 81, true, true},
		{"wrong answer cap", 49, 100, 55, true, true},
		{"boundary exact", 50, 100, 85, true, true},
		{"below cap", 20, 60, 48, true, true},
		{"invalid format", 0, 100, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.InDelta(t, tc.want, composeIQJudgeScore(&tc.rule, tc.judge, tc.business, tc.valid), 1e-9)
		})
	}
	result, err := parseIQJudgeOutput(`{"score":0,"verdict":"abnormal","dimensions":{"a":0},"summary":"无有效答案"}`)
	require.NoError(t, err)
	require.Zero(t, result.Score)
}

func TestIQTestJudgePromptUsesSanitizedArtifactAndBoundsInput(t *testing.T) {
	prompt := domain.IQTestPrompt{UserPrompt: "question", SystemPrompt: "constraints", RenderMode: "svg", ValidationRules: json.RawMessage(`{"require_viewbox":true}`)}
	run := domain.IQTestRun{
		ResponseText: "unfiltered source", ThinkingText: "private thinking", AdminNote: "private note", FormatValid: true,
		ExtractedArtifact: `<svg viewBox="0 0 60 60"><ellipse/><animate/><desc>` + strings.Repeat("舟", iqJudgeArtifactLimit) + `</desc></svg>`,
	}
	var data struct {
		Question, Rubric, Submission string
		Truncated                    bool `json:"submission_truncated"`
		ArtifactBytes                int  `json:"artifact_bytes"`
		SVGPrimitives                int  `json:"svg_primitives"`
		ViewBox                      bool `json:"has_viewbox"`
		Animation                    bool `json:"has_animation"`
	}
	encoded := iqJudgePrompt(&run, &prompt)
	require.NoError(t, json.Unmarshal([]byte(encoded), &data))
	require.Equal(t, "question", data.Question)
	require.Contains(t, data.Rubric, "SVG")
	require.Contains(t, data.Submission, "<svg")
	require.True(t, data.Truncated)
	require.Equal(t, len(run.ExtractedArtifact), data.ArtifactBytes)
	require.Equal(t, 1, data.SVGPrimitives)
	require.True(t, data.ViewBox)
	require.True(t, data.Animation)
	require.LessOrEqual(t, len(data.Submission), iqJudgeArtifactLimit)
	require.True(t, utf8.ValidString(data.Submission))
	require.NotContains(t, encoded, "unfiltered source")
	require.NotContains(t, encoded, "private thinking")
	require.NotContains(t, encoded, "private note")
	prompt.RenderMode, prompt.JudgeRubric = "text", "custom rubric"
	run.ResponseText = strings.Repeat("舟", iqJudgeTextLimit)
	require.NoError(t, json.Unmarshal([]byte(iqJudgePrompt(&run, &prompt)), &data))
	require.Equal(t, "custom rubric", data.Rubric)
	require.True(t, data.Truncated)
	require.LessOrEqual(t, len(data.Submission), iqJudgeTextLimit)
	require.True(t, utf8.ValidString(data.Submission))
}

type iqJudgeTestSettingsRepo struct {
	SettingRepository
	values map[string]string
}

func (r *iqJudgeTestSettingsRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	return r.values, nil
}

func (r *iqJudgeTestSettingsRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	r.values = settings
	return nil
}

type iqJudgeTestAccounts struct{ AccountRepository }

func (iqJudgeTestAccounts) ExistsByID(_ context.Context, id int64) (bool, error) {
	return id == 1 || id == 42, nil
}

func (a iqJudgeTestAccounts) GetByID(ctx context.Context, id int64) (*Account, error) {
	if exists, _ := a.ExistsByID(ctx, id); !exists {
		return nil, ErrAccountNotFound
	}
	return &Account{ID: id}, nil
}

func TestIQTestJudgeSettingsDefaultsAndValidation(t *testing.T) {
	settings := &SettingService{settingRepo: &iqJudgeTestSettingsRepo{}}
	svc := NewIQTestService(nil, iqJudgeTestAccounts{}, nil, settings, nil, nil)
	t.Cleanup(svc.Stop)
	flags, err := settings.GetIQTestSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, IQTestSettings{PublicRequireAuth: true, JudgeTimeoutSeconds: 60}, flags)
	flags.JudgeEnabled = true
	_, err = svc.UpdateIQTestSettings(t.Context(), flags)
	require.Error(t, err)
	flags.JudgeModelID, flags.JudgeAccountID = "  model-x  ", 40
	_, err = svc.UpdateIQTestSettings(t.Context(), flags)
	require.ErrorContains(t, err, "does not exist")
	flags.JudgeAccountID, flags.JudgeTimeoutSeconds = 42, 181
	_, err = svc.UpdateIQTestSettings(t.Context(), flags)
	require.ErrorContains(t, err, "between 15 and 180")
	flags.JudgeTimeoutSeconds, flags.JudgeReasoningEffort = 15, "unknown"
	_, err = svc.UpdateIQTestSettings(t.Context(), flags)
	require.Error(t, err)
	flags.JudgeReasoningEffort = " high "
	updated, err := svc.UpdateIQTestSettings(t.Context(), flags)
	require.NoError(t, err)
	require.Equal(t, "high", updated.JudgeReasoningEffort)
	require.Equal(t, "model-x", updated.JudgeModelID)
	read, err := settings.GetIQTestSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, updated, read)
}

func TestIQTestJudgeAutomaticRequiresSuccessfulRunAndBothSwitches(t *testing.T) {
	settings := &iqJudgeTestSettingsRepo{values: map[string]string{
		SettingKeyIQTestJudgeAccountID: "42", SettingKeyIQTestJudgeModelID: "trusted",
	}}
	svc := &IQTestService{settings: &SettingService{settingRepo: settings}}
	run := &domain.IQTestRun{Status: domain.IQTestStatusSuccess}
	prompt := &domain.IQTestPrompt{JudgeEnabled: true}
	_, enabled := svc.autoJudgeSettings(t.Context(), run, prompt)
	require.False(t, enabled)
	settings.values[SettingKeyIQTestJudgeEnabled] = "true"
	prompt.JudgeEnabled = false
	_, enabled = svc.autoJudgeSettings(t.Context(), run, prompt)
	require.False(t, enabled)
	prompt.JudgeEnabled = true
	run.Status = domain.IQTestStatusFailed
	_, enabled = svc.autoJudgeSettings(t.Context(), run, prompt)
	require.False(t, enabled)
	run.Status = domain.IQTestStatusSuccess
	_, enabled = svc.autoJudgeSettings(t.Context(), run, prompt)
	require.True(t, enabled)
}

type iqJudgeTestRepo struct {
	IQTestRepository
	mu          sync.Mutex
	runs        map[int64]domain.IQTestRun
	prompt      domain.IQTestPrompt
	completeErr error
}

func (r *iqJudgeTestRepo) GetPrompt(context.Context, int64) (*domain.IQTestPrompt, error) {
	prompt := r.prompt
	return &prompt, nil
}

func (r *iqJudgeTestRepo) CreateRun(_ context.Context, run *domain.IQTestRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	run.ID = int64(len(r.runs) + 1)
	r.runs[run.ID] = *run
	return nil
}

func (r *iqJudgeTestRepo) FinishRun(_ context.Context, run *domain.IQTestRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs[run.ID] = *run
	return nil
}

func (r *iqJudgeTestRepo) GetRun(_ context.Context, id int64) (*domain.IQTestRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.runs[id]
	if !ok {
		return nil, domain.ErrIQTestNotFound
	}
	return &run, nil
}

func (r *iqJudgeTestRepo) QueueJudge(_ context.Context, id int64) (*domain.IQTestRun, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.runs[id]
	if !ok {
		return nil, domain.ErrIQTestNotFound
	}
	if run.Status != domain.IQTestStatusSuccess {
		return nil, domain.ErrIQTestNotSuccessful
	}
	if run.JudgeStatus == domain.IQTestJudgePending || run.JudgeStatus == domain.IQTestJudgeRunning {
		return nil, domain.ErrIQTestConflict
	}
	run.JudgeStatus, run.JudgeError = domain.IQTestJudgePending, ""
	r.runs[id] = run
	return &run, nil
}

func (r *iqJudgeTestRepo) StartJudge(ctx context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	run := r.runs[id]
	if run.JudgeStatus != domain.IQTestJudgePending {
		return domain.ErrIQTestConflict
	}
	run.JudgeStatus = domain.IQTestJudgeRunning
	r.runs[id] = run
	return nil
}

func (r *iqJudgeTestRepo) FinishJudge(ctx context.Context, result *domain.IQTestRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	stored := r.runs[result.ID]
	stored.JudgeStatus, stored.JudgeError = result.JudgeStatus, result.JudgeError
	if result.JudgeStatus == domain.IQTestJudgeCompleted {
		if r.completeErr != nil {
			return r.completeErr
		}
		stored.RuleScore, stored.RuleDetails = result.RuleScore, result.RuleDetails
		stored.JudgeScore, stored.JudgeSummary, stored.JudgeModel = result.JudgeScore, result.JudgeSummary, result.JudgeModel
		stored.JudgeDimensions, stored.AutoScore, stored.AutoVerdict = result.JudgeDimensions, result.AutoScore, result.AutoVerdict
	}
	r.runs[result.ID] = stored
	return nil
}

func makeIQJudgeTestService(t *testing.T) (*IQTestService, *iqJudgeTestRepo) {
	repo := &iqJudgeTestRepo{runs: make(map[int64]domain.IQTestRun), prompt: domain.IQTestPrompt{
		ID: 1, Name: "test", UserPrompt: "test question", Enabled: true, RenderMode: "text", TimeoutSeconds: 5,
		PassScore: IQTestDefaultPassScore, ExcellentScore: IQTestDefaultExcellentScore,
	}}
	settings := &SettingService{settingRepo: &iqJudgeTestSettingsRepo{values: map[string]string{
		SettingKeyIQTestEnabled: "true", SettingKeyIQTestJudgeEnabled: "true", SettingKeyIQTestJudgeAccountID: "42",
		SettingKeyIQTestJudgeModelID: "trusted-model", SettingKeyIQTestJudgeReasoningEffort: "low",
	}}}
	svc := NewIQTestService(repo, iqJudgeTestAccounts{}, nil, settings, nil, nil)
	t.Cleanup(svc.Stop)
	return svc, repo
}

type iqJudgeTestExecutor func(context.Context, int64, string, string, AccountTestOptions) (IQTestExecution, error)

func (f iqJudgeTestExecutor) RunIQTest(ctx context.Context, id int64, model, prompt string, opts AccountTestOptions, _ func(TestEvent)) (IQTestExecution, error) {
	return f(ctx, id, model, prompt, opts)
}

func TestIQTestJudgeAutoPersistsBeforeAsyncScoring(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo := makeIQJudgeTestService(t)
		repo.prompt.JudgeEnabled = true
		repo.prompt.ValidationRules = json.RawMessage(`{"must_contain_all":["required"]}`)
		type invocation struct {
			id             int64
			model, prompt  string
			options        AccountTestOptions
			judgeExecution bool
		}
		called := make(chan invocation, 1)
		release := make(chan struct{})
		svc.executor = iqJudgeTestExecutor(func(ctx context.Context, id int64, model, prompt string, opts AccountTestOptions) (IQTestExecution, error) {
			if id == 1 {
				return IQTestExecution{ResponseText: "complete answer"}, nil
			}
			isolated, _ := ctx.Value(iqJudgeRequestContextKey{}).(bool)
			called <- invocation{id, model, prompt, opts, isolated}
			if err := awaitIQTestRelease(ctx, release); err != nil {
				return IQTestExecution{}, err
			}
			return IQTestExecution{ResponseText: iqJudgeTestJSON, ResolvedModel: "resolved-judge"}, nil
		})
		task, err := svc.RunAccount(t.Context(), IQTestRequest{AccountID: 1, ModelID: "benchmark-model", PromptID: 1})
		require.NoError(t, err)
		run, err := task.Wait(t.Context())
		require.NoError(t, err)
		require.Equal(t, domain.IQTestStatusSuccess, run.Status)
		require.Equal(t, domain.IQTestJudgePending, run.JudgeStatus)
		require.NotNil(t, run.RuleScore)
		require.Zero(t, *run.RuleScore)
		require.Nil(t, run.JudgeScore)
		judge := <-called
		require.EqualValues(t, 42, judge.id)
		require.Equal(t, "trusted-model", judge.model)
		require.True(t, judge.judgeExecution)
		require.Equal(t, 60*time.Second, judge.options.Timeout)
		require.Equal(t, "low", judge.options.ReasoningEffort)
		require.Contains(t, judge.prompt, "test question")
		require.Contains(t, judge.prompt, "complete answer")
		stored, err := repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeRunning, stored.JudgeStatus)
		close(release)
		synctest.Wait()
		stored, err = repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeCompleted, stored.JudgeStatus)
		require.Equal(t, "resolved-judge", *stored.JudgeModel)
		require.EqualValues(t, 90, *stored.JudgeScore)
		require.EqualValues(t, 55, *stored.AutoScore)
		require.Equal(t, "degraded", stored.AutoVerdict)
		require.Equal(t, domain.IQTestJudgePending, run.JudgeStatus)
	})
}

func TestIQTestJudgeManualRegradeAndFailureIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo := makeIQJudgeTestService(t)
		repo.prompt.JudgeRubric = "updated rubric"
		id, rule := int64(1), 80.0
		run := domain.IQTestRun{
			PromptID: &id, PromptSnapshot: json.RawMessage(`{"user_prompt":"historical question","render_mode":"text"}`),
			Status: domain.IQTestStatusSuccess, TargetType: domain.IQTestTargetAccount, FormatValid: true,
			ResponseText: "historical answer", AdminVerdict: "normal", AdminNote: "keep review",
			JudgeStatus: domain.IQTestJudgeSkipped, RuleScore: &rule, AutoScore: &rule, AutoVerdict: "normal",
		}
		require.NoError(t, repo.CreateRun(t.Context(), &run))
		queued := make(chan string, 1)
		release := make(chan struct{})
		svc.executor = iqJudgeTestExecutor(func(ctx context.Context, _ int64, _, prompt string, _ AccountTestOptions) (IQTestExecution, error) {
			queued <- prompt
			if err := awaitIQTestRelease(ctx, release); err != nil {
				return IQTestExecution{}, err
			}
			return IQTestExecution{}, errors.New("upstream timeout access_token=super-secret-token")
		})
		pending, err := svc.RejudgeRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgePending, pending.JudgeStatus)
		judgePrompt := <-queued
		require.Contains(t, judgePrompt, "historical question")
		require.Contains(t, judgePrompt, "updated rubric")
		_, err = svc.RejudgeRun(t.Context(), run.ID)
		require.ErrorIs(t, err, domain.ErrIQTestConflict)
		close(release)
		synctest.Wait()
		failed, err := repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeFailed, failed.JudgeStatus)
		require.Contains(t, failed.JudgeError, "access_token=***")
		require.NotContains(t, failed.JudgeError, "super-secret-token")
		require.Equal(t, run.Status, failed.Status)
		require.Equal(t, run.ResponseText, failed.ResponseText)
		require.Equal(t, run.AdminVerdict, failed.AdminVerdict)
		require.Equal(t, run.AdminNote, failed.AdminNote)
		require.Equal(t, run.RuleScore, failed.RuleScore)
		require.Equal(t, run.AutoScore, failed.AutoScore)
		require.Equal(t, run.AutoVerdict, failed.AutoVerdict)
		svc.executor = iqJudgeTestExecutor(func(context.Context, int64, string, string, AccountTestOptions) (IQTestExecution, error) {
			return IQTestExecution{ResponseText: "unparseable output"}, nil
		})
		_, err = svc.RejudgeRun(t.Context(), run.ID)
		require.NoError(t, err)
		synctest.Wait()
		failed, err = repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeFailed, failed.JudgeStatus)
		require.Equal(t, errIQJudgeInvalidJSON.Error(), failed.JudgeError)
		require.Equal(t, run.RuleScore, failed.RuleScore)
		require.Equal(t, run.AutoScore, failed.AutoScore)
		svc.executor = iqJudgeTestExecutor(func(context.Context, int64, string, string, AccountTestOptions) (IQTestExecution, error) {
			return IQTestExecution{ResponseText: iqJudgeTestJSON}, nil
		})
		retry, err := svc.RejudgeRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Empty(t, retry.JudgeError)
		synctest.Wait()
		graded, err := repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeCompleted, graded.JudgeStatus)
		require.Equal(t, "trusted-model", *graded.JudgeModel)
		require.Equal(t, "excellent", graded.AutoVerdict)
		require.Equal(t, "normal", graded.AdminVerdict)
	})
}

func TestIQTestJudgeStopCancelsRunningAndPendingJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo := makeIQJudgeTestService(t)
		started := make(chan struct{}, 3)
		svc.executor = iqJudgeTestExecutor(func(ctx context.Context, _ int64, _, _ string, _ AccountTestOptions) (IQTestExecution, error) {
			started <- struct{}{}
			<-ctx.Done()
			return IQTestExecution{}, ctx.Err()
		})
		for range 3 {
			run := domain.IQTestRun{Status: domain.IQTestStatusSuccess, FormatValid: true, ResponseText: "answer", JudgeStatus: domain.IQTestJudgeSkipped}
			require.NoError(t, repo.CreateRun(t.Context(), &run))
			_, err := svc.RejudgeRun(t.Context(), run.ID)
			require.NoError(t, err)
		}
		synctest.Wait()
		require.Len(t, started, 2)
		require.Len(t, svc.judgeSlots, 2)
		require.Empty(t, svc.slots)
		_, err := svc.RejudgeRun(t.Context(), 3)
		require.ErrorIs(t, err, domain.ErrIQTestConflict)
		svc.Stop()
		require.Empty(t, svc.judgeSlots)
		for _, id := range []int64{1, 2, 3} {
			run, err := repo.GetRun(t.Context(), id)
			require.NoError(t, err)
			require.Equal(t, domain.IQTestStatusSuccess, run.Status)
			require.Equal(t, domain.IQTestJudgeFailed, run.JudgeStatus)
			require.Equal(t, context.Canceled.Error(), run.JudgeError)
		}
		_, err = svc.RejudgeRun(t.Context(), 1)
		require.ErrorIs(t, err, errIQBusy)
	})
}

func TestIQTestJudgeTimeoutUsesConfiguredLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo := makeIQJudgeTestService(t)
		flags, err := svc.settings.GetIQTestSettings(t.Context())
		require.NoError(t, err)
		flags.JudgeTimeoutSeconds = 15
		_, err = svc.UpdateIQTestSettings(t.Context(), flags)
		require.NoError(t, err)
		started := time.Now()
		elapsed := make(chan time.Duration, 1)
		svc.executor = iqJudgeTestExecutor(func(ctx context.Context, _ int64, _, _ string, _ AccountTestOptions) (IQTestExecution, error) {
			<-ctx.Done()
			elapsed <- time.Since(started)
			return IQTestExecution{}, ctx.Err()
		})
		run := domain.IQTestRun{Status: domain.IQTestStatusSuccess, FormatValid: true, ResponseText: "answer", JudgeStatus: domain.IQTestJudgeSkipped}
		require.NoError(t, repo.CreateRun(t.Context(), &run))
		_, err = svc.RejudgeRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, 15*time.Second, <-elapsed)
		synctest.Wait()
		stored, err := repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeFailed, stored.JudgeStatus)
		require.Equal(t, context.DeadlineExceeded.Error(), stored.JudgeError)
	})
}

func TestIQTestJudgeCompletionWriteFailurePersistsTerminalStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo := makeIQJudgeTestService(t)
		repo.completeErr = errors.New("write failed")
		svc.executor = iqJudgeTestExecutor(func(context.Context, int64, string, string, AccountTestOptions) (IQTestExecution, error) {
			return IQTestExecution{ResponseText: iqJudgeTestJSON}, nil
		})
		ruleScore := 100.0
		run := domain.IQTestRun{
			Status: domain.IQTestStatusSuccess, FormatValid: true, ResponseText: "answer", JudgeStatus: domain.IQTestJudgeSkipped,
			RuleScore: &ruleScore, AutoScore: &ruleScore, AutoVerdict: "excellent",
		}
		require.NoError(t, repo.CreateRun(t.Context(), &run))
		_, err := svc.RejudgeRun(t.Context(), run.ID)
		require.NoError(t, err)
		synctest.Wait()
		stored, err := repo.GetRun(t.Context(), run.ID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestJudgeFailed, stored.JudgeStatus)
		require.Equal(t, "could not save AI judge result", stored.JudgeError)
		require.Nil(t, stored.JudgeScore)
		require.Equal(t, run.AutoScore, stored.AutoScore)
	})
}
