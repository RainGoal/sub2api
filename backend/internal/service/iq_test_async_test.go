package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type iqAsyncTestExecutor func(context.Context, int64, func(TestEvent)) (IQTestExecution, error)

func (f iqAsyncTestExecutor) RunIQTest(ctx context.Context, id int64, _, _ string, _ AccountTestOptions, emit func(TestEvent)) (IQTestExecution, error) {
	return f(ctx, id, emit)
}

func awaitIQTestRelease(ctx context.Context, release <-chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-release:
		return nil
	}
}

func TestIQTestStopCancelsExecutionAndWaitsForPersistence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		cancelled := make(chan struct{})
		release := make(chan struct{}, 1)
		defer func() { close(release) }()
		svc.executor = iqAsyncTestExecutor(func(ctx context.Context, _ int64, _ func(TestEvent)) (IQTestExecution, error) {
			<-ctx.Done()
			close(cancelled)
			<-release
			return IQTestExecution{}, ctx.Err()
		})
		input := IQTestRequest{AccountID: 1, ModelID: repo.plan.ModelID, PromptID: repo.prompt.ID}
		_, err := svc.RunAccount(t.Context(), input)
		require.NoError(t, err)
		synctest.Wait()
		stopped := make(chan struct{})
		go func() {
			svc.Stop()
			close(stopped)
		}()
		synctest.Wait()
		require.Len(t, repo.runs, 1)
		require.Equal(t, domain.IQTestStatusRunning, repo.runs[0].Status)
		select {
		case <-cancelled:
		default:
			t.Fatal("Stop did not cancel the upstream context")
		}
		select {
		case <-stopped:
			t.Fatal("Stop returned while the upstream execution was still running")
		default:
		}
		_, err = svc.RunAccount(t.Context(), input)
		require.Error(t, err)
		release <- struct{}{}
		<-stopped
		require.Equal(t, domain.IQTestStatusFailed, repo.runs[0].Status)
		require.NotNil(t, repo.runs[0].FinishedAt)
		require.Empty(t, svc.slots)
	})
}

func TestIQTestGroupRetrySharesRunDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		repo.prompt.TimeoutSeconds = 600
		attempts := make(chan int64, 2)
		svc.executor = iqAsyncTestExecutor(func(ctx context.Context, id int64, _ func(TestEvent)) (IQTestExecution, error) {
			attempts <- id
			if id == 1 {
				time.Sleep(599 * time.Second)
				return IQTestExecution{}, errors.New("retryable upstream failure")
			}
			<-ctx.Done()
			return IQTestExecution{}, ctx.Err()
		})
		input := IQTestRequest{GroupID: repo.plan.GroupID, ModelID: repo.plan.ModelID, PromptID: repo.prompt.ID}
		task, err := svc.RunGroup(t.Context(), input)
		require.NoError(t, err)
		time.Sleep(599 * time.Second)
		synctest.Wait()
		require.Len(t, attempts, 2)
		require.EqualValues(t, 1, <-attempts)
		require.EqualValues(t, 2, <-attempts)
		time.Sleep(time.Second)
		waitCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		run, err := task.Wait(waitCtx)
		require.NoError(t, err)
		require.Equal(t, domain.IQTestStatusTimeout, run.Status)
		require.Equal(t, repo.runs[0], *run)
		require.EqualValues(t, 600_000, *run.LatencyMS)
	})
}

func TestIQTestGroupFinishesWithUnreadStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		svc.executor = iqAsyncTestExecutor(func(_ context.Context, id int64, emit func(TestEvent)) (IQTestExecution, error) {
			if id == 1 {
				for range 500 {
					emit(TestEvent{Type: "content", Text: "partial"})
				}
				return IQTestExecution{}, errors.New("retryable upstream failure")
			}
			emit(TestEvent{Type: "content", Text: "complete answer"})
			return IQTestExecution{ResponseText: "complete answer"}, nil
		})
		input := IQTestRequest{GroupID: repo.plan.GroupID, ModelID: repo.plan.ModelID, PromptID: repo.prompt.ID}
		task, err := svc.RunGroup(t.Context(), input)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, domain.IQTestStatusSuccess, repo.runs[0].Status)
		require.Equal(t, "complete answer", repo.runs[0].ResponseText)
		retries := 0
		for event := range task.Events {
			if event.Type == "retry" {
				retries++
			}
		}
		require.Equal(t, 1, retries)
	})
}

func TestIQTestStopFinalizesPrecreatedBatchRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		var attempts []int64
		svc.executor = iqAsyncTestExecutor(func(ctx context.Context, id int64, _ func(TestEvent)) (IQTestExecution, error) {
			attempts = append(attempts, id)
			<-ctx.Done()
			return IQTestExecution{}, ctx.Err()
		})
		input := IQTestBatchRequest{IQTestRequest: IQTestRequest{
			GroupID: repo.plan.GroupID, ModelID: repo.plan.ModelID, PromptID: repo.prompt.ID,
		}, TopN: 2}
		batch, err := svc.RunGroupBatch(t.Context(), input)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, []int64{1}, attempts)
		svc.Stop()
		require.Equal(t, []int64{1}, attempts)
		runs, err := svc.GetBatchRuns(t.Context(), batch.BatchID)
		require.NoError(t, err)
		require.Len(t, runs, 2)
		for _, run := range runs {
			require.Equal(t, domain.IQTestStatusFailed, run.Status)
			require.Equal(t, context.Canceled.Error(), run.ErrorMessage)
			require.NotNil(t, run.FinishedAt)
		}
		require.Empty(t, svc.slots)
	})
}
