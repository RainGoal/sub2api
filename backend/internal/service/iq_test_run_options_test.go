package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type iqRunOptionsExecutor func(AccountTestOptions)

func (f iqRunOptionsExecutor) RunIQTest(_ context.Context, _ int64, _, _ string, opts AccountTestOptions, _ func(TestEvent)) (IQTestExecution, error) {
	f(opts)
	return IQTestExecution{ResponseText: "OK"}, nil
}

func (r iqBatchTestAccounts) GetByID(ctx context.Context, id int64) (*Account, error) {
	accounts, err := r.GetByIDs(ctx, []int64{id})
	if err != nil || len(accounts) == 0 {
		return nil, domain.ErrIQTestNotFound
	}
	return accounts[0], nil
}

func TestIQTestRunOptionsAreExecutedAndSavedInSnapshot(t *testing.T) {
	svc, repo, _ := makeIQScheduleTestService()
	repo.prompt.ReasoningEffort, repo.prompt.MaxTokens = "medium", 4096
	effort, tokens := "xhigh", 32768
	ctx := context.Background()
	var executions []AccountTestOptions
	svc.executor = iqRunOptionsExecutor(func(opts AccountTestOptions) { executions = append(executions, opts) })
	input := IQTestRequest{ModelID: repo.plan.ModelID, PromptID: repo.prompt.ID, AccountID: 1, ReasoningEffort: &effort, MaxTokens: &tokens}
	accountRun, err := svc.RunAccount(ctx, input, nil, nil)
	require.NoError(t, err)
	input.AccountID, input.GroupID = 0, repo.plan.GroupID
	groupRun, err := svc.RunGroup(ctx, input)
	require.NoError(t, err)
	batch, err := svc.RunGroupBatch(ctx, IQTestBatchRequest{IQTestRequest: input, AccountIDs: []int64{1, 2}})
	require.NoError(t, err)
	require.Len(t, batch.Runs, 2)
	require.Len(t, executions, 4)
	for i, run := range []domain.IQTestRun{*accountRun, *groupRun, batch.Runs[0], batch.Runs[1]} {
		require.Equal(t, domain.IQTestStatusSuccess, run.Status)
		require.Equal(t, effort, executions[i].ReasoningEffort)
		require.Equal(t, tokens, executions[i].MaxTokens)
		var snapshot domain.IQTestPrompt
		require.Equal(t, run.PromptSnapshot, repo.runs[i].PromptSnapshot)
		require.NoError(t, json.Unmarshal(run.PromptSnapshot, &snapshot))
		require.Equal(t, effort, snapshot.ReasoningEffort)
		require.Equal(t, tokens, snapshot.MaxTokens)
	}
	require.Equal(t, "medium", repo.prompt.ReasoningEffort)
	require.Equal(t, 4096, repo.prompt.MaxTokens)
}

func TestIQTestRunOptionsDistinguishOmittedAndEmpty(t *testing.T) {
	svc, repo, _ := makeIQScheduleTestService()
	repo.prompt.ReasoningEffort, repo.prompt.MaxTokens = "medium", 4096
	ctx := context.Background()
	input := IQTestRequest{ModelID: repo.plan.ModelID, PromptID: repo.prompt.ID}
	got, err := svc.prepareIQPrompt(ctx, input)
	require.NoError(t, err)
	require.Equal(t, "medium", got.ReasoningEffort)
	require.Equal(t, 4096, got.MaxTokens)
	empty := ""
	input.ReasoningEffort = &empty
	got, err = svc.prepareIQPrompt(ctx, input)
	require.NoError(t, err)
	require.Empty(t, got.ReasoningEffort)
	input = IQTestRequest{ModelID: repo.plan.ModelID, CustomPrompt: "Test prompt", RenderMode: "text"}
	got, err = svc.prepareIQPrompt(ctx, input)
	require.NoError(t, err)
	require.Equal(t, 8192, got.MaxTokens)
	effort, tokens := "minimal", 1
	input.ReasoningEffort, input.MaxTokens = &effort, &tokens
	got, err = svc.prepareIQPrompt(ctx, input)
	require.NoError(t, err)
	require.Equal(t, effort, got.ReasoningEffort)
	require.Equal(t, tokens, got.MaxTokens)
}
