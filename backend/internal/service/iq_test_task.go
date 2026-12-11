package service

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// Stop cancels IQ execution and waits for accepted runs to finish saving their results.
func (s *IQTestService) Stop() {
	s.lifecycleMu.Lock()
	s.cancel()
	s.lifecycleMu.Unlock()
	s.tasks.Wait()
}

func (s *IQTestService) iqRunSetupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	stop := context.AfterFunc(s.baseCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// IQTestRunTask exposes the persisted initial record and optional live updates.
// Wait returns the final saved record even when some live text blocks were dropped.
type IQTestRunTask struct {
	Initial domain.IQTestRun
	Events  <-chan TestEvent
	done    chan struct{}
	run     *domain.IQTestRun
	err     error
}

func (t *IQTestRunTask) Wait(ctx context.Context) (*domain.IQTestRun, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.done:
		return t.run, t.err
	}
}

func (s *IQTestService) startIQRunTask(initial domain.IQTestRun, work func(context.Context, func(TestEvent)) (*domain.IQTestRun, error)) *IQTestRunTask {
	const streamCapacity = 64
	events := make(chan TestEvent, streamCapacity+1)
	task := &IQTestRunTask{Initial: initial, Events: events, done: make(chan struct{})}
	go func() {
		defer s.tasks.Done()
		defer close(task.done)
		defer close(events)
		defer s.freeIQSlot()
		task.run, task.err = work(s.baseCtx, func(event TestEvent) {
			// Keep one slot for the single possible retry so it remains ordered
			// after the previous attempt even when the consumer falls behind.
			if event.Type != "retry" && len(events) >= streamCapacity {
				return
			}
			select {
			case events <- event:
			default:
			}
		})
	}()
	return task
}
