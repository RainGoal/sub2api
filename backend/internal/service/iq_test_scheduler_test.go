package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type iqScheduleTestRepo struct {
	IQTestRepository
	plan         domain.IQTestSchedule
	prompt       domain.IQTestPrompt
	runs         []domain.IQTestRun
	dueCalls     int
	prunedID     int64
	keep         int
	publicDenied bool
	reviews      int
}

func (r *iqScheduleTestRepo) CreateSchedule(_ context.Context, plan *domain.IQTestSchedule) error {
	plan.ID = 10
	r.plan = *plan
	return nil
}

func (r *iqScheduleTestRepo) UpdateSchedule(_ context.Context, plan *domain.IQTestSchedule) error {
	r.plan = *plan
	return nil
}

func (r *iqScheduleTestRepo) GetSchedule(context.Context, int64) (*domain.IQTestSchedule, error) {
	plan := r.plan
	return &plan, nil
}

func (r *iqScheduleTestRepo) ListDueSchedules(context.Context, time.Time) ([]domain.IQTestSchedule, error) {
	r.dueCalls++
	return []domain.IQTestSchedule{r.plan}, nil
}

func (r *iqScheduleTestRepo) GetPrompt(context.Context, int64) (*domain.IQTestPrompt, error) {
	return &r.prompt, nil
}

func (r *iqScheduleTestRepo) CreateRun(_ context.Context, run *domain.IQTestRun) error {
	run.ID = int64(len(r.runs) + 1)
	r.runs = append(r.runs, *run)
	return nil
}

func (r *iqScheduleTestRepo) CreateBatchRuns(ctx context.Context, runs []domain.IQTestRun) error {
	for i := range runs {
		if err := r.CreateRun(ctx, &runs[i]); err != nil {
			return err
		}
	}
	return nil
}

func (r *iqScheduleTestRepo) FinishRun(_ context.Context, run *domain.IQTestRun) error {
	r.runs[run.ID-1] = *run
	return nil
}

func (*iqScheduleTestRepo) ListBaselineScores(context.Context, *domain.IQTestRun) ([]float64, error) {
	return nil, nil
}

func (r *iqScheduleTestRepo) ReviewRun(_ context.Context, id int64, review domain.IQTestReview) (*domain.IQTestRun, error) {
	r.reviews++
	if r.publicDenied {
		return nil, domain.ErrIQTestNotPublishable
	}
	r.runs[id-1].IsPublic = *review.IsPublic
	return &r.runs[id-1], nil
}

func (r *iqScheduleTestRepo) ListRunsByBatch(_ context.Context, id string) ([]domain.IQTestRun, error) {
	var runs []domain.IQTestRun
	for _, run := range r.runs {
		if run.BatchID != nil && *run.BatchID == id {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

func (r *iqScheduleTestRepo) UpdateScheduleAfterRun(_ context.Context, _ int64, last time.Time, next *time.Time, status string) error {
	r.plan.LastRunAt, r.plan.NextRunAt, r.plan.LastStatus = &last, next, status
	return nil
}

func (r *iqScheduleTestRepo) PruneScheduleRuns(_ context.Context, id int64, keep int) error {
	r.prunedID, r.keep = id, keep
	return nil
}

type iqScheduleTestSettings struct {
	SettingRepository
	enabled bool
}

func (r *iqScheduleTestSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	if !r.enabled {
		return nil, nil
	}
	return map[string]string{SettingKeyIQTestEnabled: "true"}, nil
}

func (r *iqScheduleTestSettings) GetValue(context.Context, string) (string, error) {
	return "", ErrSettingNotFound
}

type iqBatchTestAccounts struct{ iqSelectionAccountRepo }

func (r iqBatchTestAccounts) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	byID := make(map[int64]*Account)
	for i := range r.accounts {
		byID[r.accounts[i].ID] = &r.accounts[i]
	}
	var accounts []*Account
	for _, id := range ids {
		if account := byID[id]; account != nil {
			accounts = append(accounts, account)
			delete(byID, id)
		}
	}
	return accounts, nil
}

func makeIQScheduleTestService() (*IQTestService, *iqScheduleTestRepo, *iqScheduleTestSettings) {
	const groupID = 12
	now := time.Now().Add(-time.Minute)
	repo := &iqScheduleTestRepo{
		plan: domain.IQTestSchedule{ID: 10, Name: "Daily", GroupID: groupID, PromptID: 1, ModelID: "claude-sonnet-4-6",
			CronExpression: "0 9,21 * * *", Enabled: true, PublishToPublic: true, MaxResults: 4, NextRunAt: &now},
		prompt: domain.IQTestPrompt{ID: 1, Enabled: true, AllowPublic: true, RenderMode: "text", TimeoutSeconds: 5},
	}
	settings := &iqScheduleTestSettings{enabled: true}
	group := &Group{ID: groupID, Platform: PlatformAnthropic, Status: StatusActive}
	accounts := iqBatchTestAccounts{iqSelectionAccountRepo{accounts: []Account{
		{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{groupID}, Priority: 1},
		{ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{groupID}, Priority: 2},
	}}}
	gateway := &GatewayService{groupRepo: iqSelectionGroupRepo{group: group}, accountRepo: accounts}
	svc := NewIQTestService(repo, accounts, gateway, &SettingService{settingRepo: settings}, nil, &config.Config{Timezone: "Asia/Shanghai"})
	svc.executor = iqTestExecutionFunc(func(int64) (IQTestExecution, error) {
		return IQTestExecution{ResponseText: "OK"}, nil
	})
	return svc, repo, settings
}

func TestIQScheduleValidation(t *testing.T) {
	svc, repo, _ := makeIQScheduleTestService()
	defer svc.Stop()
	ctx := context.Background()
	for _, expression := range []string{"*/0 * * * *", "0 9 31 2 *", "0 0 9 * * *", "TZ=UTC 0 9 * * *"} {
		plan := repo.plan
		plan.CronExpression = expression
		require.True(t, infraerrors.IsBadRequest(svc.CreateSchedule(ctx, &plan)), expression)
	}
	for _, expression := range []string{"* * * * *", "0,10 9 * * *", "0,55 0,23 * * *"} {
		plan := repo.plan
		plan.CronExpression = expression
		plan.Quarantine = &domain.IQQuarantinePolicy{Mode: "auto", RecoveryCron: expression}
		require.NoError(t, svc.UpdateSchedule(ctx, &plan), expression)
	}
	plan := repo.plan
	plan.CronExpression, plan.MaxResults = "*/5 * * * *", 0
	require.NoError(t, svc.CreateSchedule(ctx, &plan))
	require.Equal(t, 30, plan.MaxResults)
	require.NotNil(t, plan.NextRunAt)
	require.Equal(t, "Asia/Shanghai", plan.NextRunAt.Location().String())
	require.Zero(t, plan.NextRunAt.Minute()%5)
	plan.MaxResults = 201
	require.True(t, infraerrors.IsBadRequest(svc.UpdateSchedule(ctx, &plan)))
	plan.MaxResults = 1
	repo.prompt.AllowPublic = false
	require.True(t, infraerrors.IsBadRequest(svc.UpdateSchedule(ctx, &plan)))
	repo.prompt.Enabled, plan.PublishToPublic = false, false
	require.True(t, infraerrors.IsBadRequest(svc.UpdateSchedule(ctx, &plan)))
	repo.prompt.Enabled, plan.Enabled = true, false
	require.NoError(t, svc.UpdateSchedule(ctx, &plan))
	require.Nil(t, plan.NextRunAt)
}

func TestIQScheduleNextMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		repo.plan.CronExpression = "* * * * *"
		scheduler := IQTestSchedulerService{tests: svc}
		now := time.Now()
		scheduler.scan(t.Context(), now)
		require.Len(t, repo.runs, 1)
		require.NotNil(t, repo.plan.NextRunAt)
		require.True(t, repo.plan.NextRunAt.Equal(now.Truncate(time.Minute).Add(time.Minute)))
		time.Sleep(time.Minute)
		scheduler.scan(t.Context(), time.Now())
		require.Len(t, repo.runs, 2)
	})
}

func TestIQSchedulerDueExecution(t *testing.T) {
	svc, repo, settings := makeIQScheduleTestService()
	defer svc.Stop()
	scheduler := &IQTestSchedulerService{tests: svc}
	ctx := context.Background()
	now := time.Now()
	settings.enabled = false
	scheduler.scan(ctx, now)
	require.Zero(t, repo.dueCalls)
	require.Empty(t, repo.runs)
	_, err := svc.RunScheduleNow(ctx, repo.plan.ID)
	require.Equal(t, "IQ_TEST_DISABLED", infraerrors.Reason(err))
	settings.enabled = true
	repo.plan.NextRunAt = new(now.Add(time.Hour))
	scheduler.scan(ctx, now)
	require.Empty(t, repo.runs)
	repo.plan.NextRunAt = new(now.Add(-time.Minute))

	var accounts []int64
	var duplicateErrors []error
	svc.executor = iqTestExecutionFunc(func(id int64) (IQTestExecution, error) {
		accounts = append(accounts, id)
		_, err := svc.RunScheduleNow(ctx, 10)
		duplicateErrors = append(duplicateErrors, err)
		if id == 1 {
			return IQTestExecution{}, errors.New("upstream failed")
		}
		return IQTestExecution{ResponseText: "OK"}, nil
	})
	scheduler.scan(ctx, now)
	require.Equal(t, []int64{1, 2}, accounts)
	for _, err := range duplicateErrors {
		require.ErrorIs(t, err, errIQScheduleRunning)
	}
	require.Len(t, repo.runs, 1)
	require.Equal(t, domain.IQTestTriggerScheduled, repo.runs[0].TriggerSource)
	require.EqualValues(t, 10, *repo.runs[0].ScheduleID)
	require.NotNil(t, repo.runs[0].ScheduledAt)
	require.True(t, repo.runs[0].IsPublic)
	require.EqualValues(t, 10, repo.prunedID)
	require.Equal(t, 4, repo.keep)
	require.Equal(t, domain.IQTestStatusSuccess, repo.plan.LastStatus)
	require.NotNil(t, repo.plan.LastRunAt)
	require.True(t, repo.plan.NextRunAt.After(now))
	scheduler.scan(ctx, now)
	require.Len(t, repo.runs, 1)
}

func TestIQScheduleManualPublicationGates(t *testing.T) {
	for _, test := range []struct {
		name                            string
		allow, publish, revoked, failed bool
		reviews                         int
	}{
		{name: "private prompt", publish: true},
		{name: "private plan", allow: true},
		{name: "revoked while running", allow: true, publish: true, revoked: true, reviews: 1},
		{name: "failed result", allow: true, publish: true, failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				svc, repo, _ := makeIQScheduleTestService()
				defer svc.Stop()
				repo.plan.Enabled, repo.plan.PublishToPublic = false, test.publish
				repo.prompt.AllowPublic, repo.publicDenied = test.allow, test.revoked
				if test.failed {
					svc.executor = iqTestExecutionFunc(func(int64) (IQTestExecution, error) {
						return IQTestExecution{}, context.DeadlineExceeded
					})
				}
				run, err := svc.RunScheduleNow(t.Context(), repo.plan.ID)
				require.NoError(t, err)
				require.Equal(t, domain.IQTestStatusRunning, run.Status)
				synctest.Wait()
				require.Len(t, repo.runs, 1)
				require.False(t, repo.runs[0].IsPublic)
				require.Equal(t, test.reviews, repo.reviews)
				require.Nil(t, repo.plan.NextRunAt)
				require.Equal(t, repo.runs[0].Status, repo.plan.LastStatus)
				require.Equal(t, repo.plan.ID, repo.prunedID)
			})
		})
	}
}

func TestIQScheduleNowPersistsAfterRequestEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		upstream := make(chan struct{})
		svc.executor = iqAsyncTestExecutor(func(ctx context.Context, _ int64, _ func(TestEvent)) (IQTestExecution, error) {
			return IQTestExecution{ResponseText: "scheduled answer"}, awaitIQTestRelease(ctx, upstream)
		})
		planID := repo.plan.ID
		run, err := svc.RunScheduleNow(ctx, planID)
		require.NoError(t, err)
		require.Positive(t, run.ID)
		require.Equal(t, domain.IQTestStatusRunning, run.Status)
		require.Equal(t, domain.IQTestTriggerScheduled, run.TriggerSource)
		require.Equal(t, planID, *run.ScheduleID)
		require.Len(t, repo.runs, 1)
		require.Equal(t, *run, repo.runs[0])
		cancel()
		synctest.Wait()
		_, err = svc.RunScheduleNow(t.Context(), planID)
		require.ErrorIs(t, err, errIQScheduleRunning)
		require.Equal(t, domain.IQTestStatusRunning, repo.runs[0].Status)
		require.Nil(t, repo.plan.LastRunAt)
		close(upstream)
		synctest.Wait()
		require.Equal(t, domain.IQTestStatusSuccess, repo.runs[0].Status)
		require.Equal(t, "scheduled answer", repo.runs[0].ResponseText)
		require.Nil(t, repo.runs[0].ScheduledAt, "an immediate manual run is not a public monitoring sample")
		require.True(t, repo.runs[0].IsPublic)
		require.Equal(t, repo.plan.MaxResults, repo.keep)
		require.Equal(t, planID, repo.prunedID)
		require.NotNil(t, repo.plan.LastRunAt)
		require.Equal(t, domain.IQTestStatusSuccess, repo.plan.LastStatus)
		_, stillRunning := svc.runningSchedules.Load(planID)
		require.False(t, stillRunning)
		require.Empty(t, svc.slots)
	})
}

func TestIQGroupBatchIsolation(t *testing.T) {
	svc, repo, settings := makeIQScheduleTestService()
	defer svc.Stop()
	ctx := context.Background()
	input := IQTestBatchRequest{IQTestRequest: IQTestRequest{GroupID: 12, ModelID: repo.plan.ModelID, PromptID: 1}}
	for _, ids := range [][]int64{{1}, {1, 2, 3, 4, 5, 6, 7}, {1, 1}, {1, 42}} {
		input.AccountIDs = ids
		_, err := svc.RunGroupBatch(ctx, input)
		require.True(t, infraerrors.IsBadRequest(err))
	}
	require.Empty(t, repo.runs)
	input.AccountIDs, input.TopN = nil, 2
	settings.enabled = false
	_, err := svc.RunGroupBatch(ctx, input)
	require.Equal(t, "IQ_TEST_DISABLED", infraerrors.Reason(err))
	settings.enabled = true
	func() {
		require.Equal(t, 4, cap(svc.slots))
		for range cap(svc.slots) {
			require.True(t, svc.tryIQSlot())
			defer svc.releaseIQSlot()
		}
		_, err = svc.RunGroupBatch(ctx, input)
		require.ErrorIs(t, err, errIQBusy)
	}()
}

func TestIQGroupBatchPersistsEachAccountAfterRequestEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first, second := make(chan struct{}), make(chan struct{})
		var attempts []int64
		svc.executor = iqAsyncTestExecutor(func(ctx context.Context, id int64, _ func(TestEvent)) (IQTestExecution, error) {
			attempts = append(attempts, id)
			if id == 1 {
				if err := awaitIQTestRelease(ctx, first); err != nil {
					return IQTestExecution{}, err
				}
				return IQTestExecution{}, errors.New("upstream failed")
			}
			if err := awaitIQTestRelease(ctx, second); err != nil {
				return IQTestExecution{}, err
			}
			return IQTestExecution{ResponseText: "OK"}, nil
		})
		input := IQTestBatchRequest{IQTestRequest: IQTestRequest{GroupID: repo.plan.GroupID, ModelID: repo.plan.ModelID, PromptID: 1}, TopN: 2}
		result, err := svc.RunGroupBatch(ctx, input)
		require.NoError(t, err)
		require.NotEmpty(t, result.BatchID)
		require.Len(t, result.Runs, 2)
		for i, run := range result.Runs {
			require.Positive(t, run.ID)
			require.Equal(t, domain.IQTestStatusRunning, run.Status)
			require.Equal(t, domain.IQTestTriggerManualBatch, run.TriggerSource)
			require.Equal(t, domain.IQTestTargetAccount, run.TargetType)
			require.Equal(t, input.GroupID, *run.GroupID)
			require.EqualValues(t, i+1, *run.AccountID)
			require.Equal(t, result.BatchID, *run.BatchID)
			require.NotEmpty(t, run.PromptSnapshot)
			require.False(t, run.IsPublic)
			require.Nil(t, run.ScheduleID)
		}
		records, err := svc.GetBatchRuns(t.Context(), result.BatchID)
		require.NoError(t, err)
		require.Equal(t, result.Runs, records)

		cancel()
		synctest.Wait()
		require.Equal(t, []int64{1}, attempts)
		require.Len(t, svc.slots, 1)
		close(first)
		synctest.Wait()
		require.Equal(t, []int64{1, 2}, attempts)
		records, err = svc.GetBatchRuns(t.Context(), result.BatchID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestStatusFailed, records[0].Status)
		require.Equal(t, "upstream failed", records[0].ErrorMessage)
		require.Equal(t, domain.IQTestStatusRunning, records[1].Status)
		require.Len(t, svc.slots, 1)
		close(second)
		synctest.Wait()
		records, err = svc.GetBatchRuns(t.Context(), result.BatchID)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestStatusSuccess, records[1].Status)
		require.Equal(t, "OK", records[1].ResponseText)
		require.Equal(t, domain.IQTestStatusRunning, result.Runs[1].Status)
		require.Empty(t, svc.slots)
	})
}
