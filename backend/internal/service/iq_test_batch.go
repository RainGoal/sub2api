package service

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/google/uuid"
)

type IQTestBatchRequest struct {
	IQTestRequest
	AccountIDs []int64 `json:"account_ids"`
	TopN       int     `json:"top_n"`
}

type IQTestBatchResult struct {
	BatchID string             `json:"batch_id"`
	Runs    []domain.IQTestRun `json:"runs"`
}

var iqBatchID = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func validIQBatchID(id string) bool {
	return iqBatchID.MatchString(id)
}

func (s *IQTestService) GetBatchRuns(ctx context.Context, batchID string) ([]domain.IQTestRun, error) {
	if !validIQBatchID(batchID) {
		return nil, iqTestBadRequest("Invalid benchmark batch ID")
	}
	runs, err := s.ListRunsByBatch(ctx, batchID)
	if err == nil && len(runs) == 0 {
		return nil, domain.ErrIQTestNotFound
	}
	return runs, err
}

func (s *IQTestService) RunGroupBatch(ctx context.Context, input IQTestBatchRequest) (*IQTestBatchResult, error) {
	if input.GroupID <= 0 || input.AccountID != 0 || (len(input.AccountIDs) == 0) == (input.TopN == 0) {
		return nil, iqTestBadRequest("Select a group and either account IDs or the number of healthy accounts")
	}
	count := input.TopN
	if len(input.AccountIDs) != 0 {
		count = len(input.AccountIDs)
	}
	if count < 2 || count > 6 {
		return nil, iqTestBadRequest("Select between 2 and 6 accounts")
	}
	input.ModelID = strings.TrimSpace(input.ModelID)
	prompt, err := s.prepareRun(ctx, input.IQTestRequest)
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
	accounts, model, err := s.iqBatchAccounts(ctx, input)
	if err != nil {
		return nil, err
	}
	batchID := uuid.NewString()
	runs := make([]domain.IQTestRun, len(accounts))
	for i, account := range accounts {
		run := &runs[i]
		*run = domain.IQTestRun{
			BatchID: &batchID, RequestedModel: input.ModelID, GroupID: &input.GroupID,
			TriggerSource: domain.IQTestTriggerManualBatch, TargetType: domain.IQTestTargetAccount,
		}
		if err := prepareIQRunRecord(run, account, prompt); err != nil {
			return nil, err
		}
	}
	if err := s.CreateBatchRuns(ctx, runs); err != nil {
		return nil, err
	}
	started = true
	go func() {
		defer s.releaseIQSlot()
		for i, run := range runs {
			_, _ = s.executeAndSaveIQRun(s.baseCtx, &run, accounts[i:i+1], model, prompt, nil)
		}
	}()
	return &IQTestBatchResult{BatchID: batchID, Runs: runs}, nil
}

func (s *IQTestService) iqBatchAccounts(ctx context.Context, input IQTestBatchRequest) ([]*Account, string, error) {
	if input.TopN > 0 {
		accounts, model, err := s.gateway.iqTestCandidates(ctx, input.GroupID, input.ModelID, s.settings.GetAccountSchedulingThresholds(ctx))
		if err != nil {
			return nil, "", err
		}
		if len(accounts) < input.TopN {
			return nil, "", iqTestBadRequest("The group does not have enough healthy accounts for this model")
		}
		return accounts[:input.TopN], model, nil
	}
	ctx, group, platform, model, err := s.gateway.iqTestGroupModel(ctx, input.GroupID, input.ModelID)
	if err != nil {
		return nil, "", err
	}
	accounts, err := s.accounts.GetByIDs(ctx, input.AccountIDs)
	if err != nil {
		return nil, "", err
	}
	if len(accounts) != len(input.AccountIDs) {
		return nil, "", iqTestBadRequest("Select distinct accounts belonging to this group")
	}
	mixed := platform == PlatformAnthropic || platform == PlatformGemini
	for _, account := range accounts {
		if !slices.Contains(account.GroupIDs, input.GroupID) {
			return nil, "", iqTestBadRequest("Select distinct accounts belonging to this group")
		}
		if isPlatformFilteredForSelection(account, platform, mixed) ||
			group.RequirePrivacySet && !account.IsPrivacySet() ||
			group.RequireOAuthOnly && account.Type == AccountTypeAPIKey ||
			!s.gateway.isModelSupportedByAccountWithContext(ctx, account, model) ||
			s.gateway.isUpstreamModelRestrictedByChannel(ctx, input.GroupID, account, model) {
			return nil, "", iqTestBadRequest("A selected account is incompatible with the group or model")
		}
	}
	return accounts, model, nil
}
