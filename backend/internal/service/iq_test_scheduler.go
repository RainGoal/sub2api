package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/robfig/cron/v3"
)

const iqScheduleMinInterval = 15 * time.Minute

var (
	iqScheduleParser     = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	errIQScheduleRunning = infraerrors.Conflict("IQ_TEST_SCHEDULE_RUNNING", "This benchmark schedule is already running")
)

type IQTestScheduleRepository interface {
	ListSchedules(context.Context, domain.IQTestScheduleFilter) ([]domain.IQTestSchedule, error)
	GetSchedule(context.Context, int64) (*domain.IQTestSchedule, error)
	CreateSchedule(context.Context, *domain.IQTestSchedule) error
	UpdateSchedule(context.Context, *domain.IQTestSchedule) error
	DeleteSchedule(context.Context, int64) error
	ListDueSchedules(context.Context, time.Time) ([]domain.IQTestSchedule, error)
	UpdateScheduleAfterRun(context.Context, int64, time.Time, *time.Time, string) error
	PruneScheduleRuns(context.Context, int64, int) error
}

func iqScheduleLocation(cfg *config.Config) *time.Location {
	if cfg != nil && cfg.Timezone != "" {
		if loc, err := time.LoadLocation(cfg.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

func parseIQSchedule(expression string, loc *time.Location) (*cron.SpecSchedule, error) {
	if len(expression) > 128 || len(strings.Fields(expression)) != 5 || strings.HasPrefix(expression, "TZ=") ||
		strings.HasPrefix(expression, "CRON_TZ=") {
		return nil, iqTestBadRequest("Cron must have five fields and use the server time zone")
	}
	parsed, err := iqScheduleParser.Parse(expression)
	if err != nil {
		return nil, iqTestBadRequest("Invalid five-field cron expression: " + err.Error())
	}
	spec, ok := parsed.(*cron.SpecSchedule)
	if !ok {
		return nil, iqTestBadRequest("Invalid five-field cron expression")
	}
	spec.Location = loc
	return spec, nil
}

func validateIQScheduleInterval(spec *cron.SpecSchedule, now time.Time) error {
	const message = "Cron executions must be at least 15 minutes apart"
	first, last := -1, -1
	for minute := 0; minute < 24*60; minute++ {
		if spec.Hour&(uint64(1)<<(minute/60)) == 0 || spec.Minute&(uint64(1)<<(minute%60)) == 0 {
			continue
		}
		if last >= 0 && minute-last < int(iqScheduleMinInterval/time.Minute) {
			return iqTestBadRequest(message)
		}
		if first < 0 {
			first = minute
		}
		last = minute
	}
	if 24*60-last+first < int(iqScheduleMinInterval/time.Minute) {
		// Visit matching calendar days in UTC, where the Gregorian pattern
		// repeats every 400 years. Only consecutive days can cross midnight.
		calendar := *spec
		calendar.Location, calendar.Hour, calendar.Minute = time.UTC, 1, 1
		day := calendar.Next(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Minute))
		for !day.IsZero() && day.Year() <= 2400 {
			next := calendar.Next(day)
			if next.Sub(day) == 24*time.Hour {
				return iqTestBadRequest(message)
			}
			day = next
		}
	}
	// Offset changes can compress the wall-clock gap. Check real occurrences
	// around upcoming transitions, including daylight-saving folds.
	limit := now.AddDate(8, 0, 0)
	for cursor := now.In(spec.Location); cursor.Before(limit); {
		_, transition := cursor.ZoneBounds()
		if transition.IsZero() || !transition.After(cursor) || transition.After(limit) {
			break
		}
		previous := spec.Next(transition.Add(-iqScheduleMinInterval))
		for !previous.IsZero() && previous.Before(transition.Add(iqScheduleMinInterval)) {
			next := spec.Next(previous)
			if !next.IsZero() && next.Sub(previous) < iqScheduleMinInterval {
				return iqTestBadRequest(message)
			}
			previous = next
		}
		cursor = transition.In(spec.Location)
	}
	return nil
}

func nextIQScheduleRun(spec *cron.SpecSchedule, after time.Time) *time.Time {
	next := spec.Next(after.In(spec.Location))
	if next.IsZero() {
		return nil
	}
	return &next
}

func (s *IQTestService) validateIQSchedule(ctx context.Context, plan *domain.IQTestSchedule) error {
	if err := s.validateIQPolicy(ctx, plan.Quarantine); err != nil {
		return err
	}
	plan.Name = strings.TrimSpace(plan.Name)
	plan.ModelID = strings.TrimSpace(plan.ModelID)
	plan.CronExpression = strings.TrimSpace(plan.CronExpression)
	if plan.Name == "" || len(plan.Name) > 200 || plan.ModelID == "" || len(plan.ModelID) > 240 || plan.GroupID <= 0 || plan.PromptID <= 0 {
		return iqTestBadRequest("A schedule name, group, model and prompt are required")
	}
	if plan.MaxResults == 0 {
		plan.MaxResults = 30
	}
	if plan.MaxResults < 1 || plan.MaxResults > 200 {
		return iqTestBadRequest("Schedule retention must be between 1 and 200")
	}
	spec, err := parseIQSchedule(plan.CronExpression, s.scheduleLocation)
	if err != nil {
		return err
	}
	now := time.Now()
	if err := validateIQScheduleInterval(spec, now); err != nil {
		return err
	}
	next := nextIQScheduleRun(spec, now)
	if next == nil {
		return iqTestBadRequest("Cron has no upcoming execution")
	}
	if _, err := s.gateway.groupRepo.GetByIDLite(ctx, plan.GroupID); err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			return iqTestBadRequest("The selected group does not exist")
		}
		return err
	}
	prompt, err := s.GetPrompt(ctx, plan.PromptID)
	if errors.Is(err, domain.ErrIQTestNotFound) {
		return iqTestBadRequest("The selected prompt does not exist")
	}
	if err != nil {
		return err
	}
	if !prompt.Enabled {
		return iqTestBadRequest("The selected prompt is disabled")
	}
	if plan.PublishToPublic && !prompt.AllowPublic {
		return iqTestBadRequest("The selected prompt does not allow public results")
	}
	plan.NextRunAt = nil
	if plan.Enabled {
		plan.NextRunAt = next
	}
	return nil
}

func (s *IQTestService) CreateSchedule(ctx context.Context, plan *domain.IQTestSchedule) error {
	if err := s.validateIQSchedule(ctx, plan); err != nil {
		return err
	}
	return s.IQTestRepository.CreateSchedule(ctx, plan)
}

func (s *IQTestService) UpdateSchedule(ctx context.Context, plan *domain.IQTestSchedule) error {
	if _, loaded := s.runningSchedules.LoadOrStore(plan.ID, struct{}{}); loaded {
		return errIQScheduleRunning
	}
	defer s.runningSchedules.Delete(plan.ID)
	if err := s.validateIQSchedule(ctx, plan); err != nil {
		return err
	}
	return s.IQTestRepository.UpdateSchedule(ctx, plan)
}

func (s *IQTestService) DeleteSchedule(ctx context.Context, id int64) error {
	if _, loaded := s.runningSchedules.LoadOrStore(id, struct{}{}); loaded {
		return errIQScheduleRunning
	}
	defer s.runningSchedules.Delete(id)
	return s.IQTestRepository.DeleteSchedule(ctx, id)
}

func (s *IQTestService) RunScheduleNow(ctx context.Context, id int64) (*domain.IQTestRun, error) {
	if err := s.checkIQTestEnabled(ctx); err != nil {
		return nil, err
	}
	task, err := s.startIQSchedule(ctx, id, nil)
	if err != nil {
		return nil, err
	}
	return &task.Initial, nil
}

func (s *IQTestService) runIQSchedule(ctx context.Context, id int64, dueAt *time.Time) (*domain.IQTestRun, error) {
	task, err := s.startIQSchedule(ctx, id, dueAt)
	if err != nil || task == nil {
		return nil, err
	}
	return task.Wait(ctx)
}

func (s *IQTestService) startIQSchedule(ctx context.Context, id int64, dueAt *time.Time) (*IQTestRunTask, error) {
	if _, loaded := s.runningSchedules.LoadOrStore(id, struct{}{}); loaded {
		return nil, errIQScheduleRunning
	}
	if !s.tryIQSlot() {
		s.runningSchedules.Delete(id)
		return nil, errIQBusy
	}
	accepted := false
	defer func() {
		if !accepted {
			s.runningSchedules.Delete(id)
			s.releaseIQSlot()
		}
	}()
	ctx, cancel := s.iqRunSetupContext(ctx)
	defer cancel()

	plan, err := s.GetSchedule(ctx, id)
	if err != nil {
		return nil, err
	}
	if dueAt != nil && (!plan.Enabled || plan.NextRunAt == nil || plan.NextRunAt.After(*dueAt)) {
		return nil, nil
	}
	if err := s.checkIQTestEnabled(ctx); err != nil {
		return nil, err
	}
	started := time.Now()
	scheduled := dueAt != nil
	fail := func(err error) (*IQTestRunTask, error) {
		if scheduled && ctx.Err() == nil {
			return nil, errors.Join(err, s.finishIQSchedule(ctx, plan, started, true, nil))
		}
		return nil, err
	}
	prompt, err := s.prepareIQPrompt(ctx, IQTestRequest{PromptID: plan.PromptID, ModelID: plan.ModelID})
	if err != nil {
		return fail(err)
	}
	candidates, model, err := s.gateway.iqTestCandidates(ctx, plan.GroupID, plan.ModelID, s.settings.GetAccountSchedulingThresholds(ctx))
	if err != nil {
		return fail(err)
	}
	run := &domain.IQTestRun{
		RequestedModel: plan.ModelID, TargetType: domain.IQTestTargetGroup, TriggerSource: domain.IQTestTriggerScheduled,
		GroupID: &plan.GroupID, ScheduleID: &plan.ID,
	}
	if scheduled && plan.Quarantine != nil && plan.Quarantine.Mode != "off" {
		flags, e := s.settings.GetIQTestSettings(ctx)
		if e != nil {
			return fail(e)
		}
		run.Decision = iqDecisionProfile(flags, prompt, model)
		run.Decision.FirstAccountID = candidates[0].ID
		run.Decision.DueAt, run.Decision.Revision = plan.NextRunAt, plan.Revision
	}
	if err := prepareIQRunRecord(run, candidates[0], prompt); err != nil {
		return fail(err)
	}
	if err := s.CreateRun(ctx, run); err != nil {
		if scheduled && run.Decision != nil && errors.Is(err, domain.ErrIQTestConflict) {
			// A previous instance may have died after reserving this occurrence.
			// Leave live workers alone, but advance an orphaned occurrence.
			if time.Since(*plan.NextRunAt) >= 20*time.Minute {
				return nil, s.finishIQSchedule(ctx, plan, started, true, nil)
			}
			return nil, nil
		}
		return fail(err)
	}
	accepted = true
	return s.startIQRunTask(*run, func(ctx context.Context, _ func(TestEvent)) (*domain.IQTestRun, error) {
		defer s.runningSchedules.Delete(id)
		result, runErr := s.executeAndSaveIQRun(ctx, run, candidates, model, prompt, nil)
		if runErr == nil && result.Status == domain.IQTestStatusSuccess && plan.PublishToPublic && prompt.AllowPublic {
			result, runErr = s.publishIQScheduleRun(ctx, result)
		}
		err := errors.Join(runErr, s.finishIQSchedule(ctx, plan, started, scheduled, result))
		if err != nil && !scheduled {
			logger.LegacyPrintf("service.iq_test_scheduler", "Run IQ benchmark schedule %d: %v", plan.ID, err)
		}
		return result, err
	}), nil
}

func (s *IQTestService) finishIQSchedule(ctx context.Context, plan *domain.IQTestSchedule, started time.Time, scheduled bool, run *domain.IQTestRun) error {
	status := domain.IQTestStatusFailed
	if run != nil {
		status = run.Status
	}

	var next *time.Time
	var cronErr error
	if plan.Enabled {
		spec, err := parseIQSchedule(plan.CronExpression, s.scheduleLocation)
		cronErr = err
		if err == nil {
			after := time.Now()
			if scheduled {
				// Skip missed occurrences and keep the minimum gap at runtime.
				after = maxIQScheduleTime(after, started.Truncate(time.Minute).Add(iqScheduleMinInterval-time.Nanosecond))
			}
			next = nextIQScheduleRun(spec, after)
		}
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	pruneErr := s.PruneScheduleRuns(saveCtx, plan.ID, plan.MaxResults)
	updateErr := s.UpdateScheduleAfterRun(saveCtx, plan.ID, started, next, status)
	return errors.Join(cronErr, pruneErr, updateErr)
}

func maxIQScheduleTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (s *IQTestService) publishIQScheduleRun(ctx context.Context, run *domain.IQTestRun) (*domain.IQTestRun, error) {
	public := true
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	published, err := s.ReviewRun(saveCtx, run.ID, domain.IQTestReview{IsPublic: &public})
	if errors.Is(err, domain.ErrIQTestNotPublishable) {
		// The group or prompt may have changed while the upstream call ran.
		return run, nil
	}
	if err != nil {
		return run, err
	}
	return published, nil
}

type IQTestSchedulerService struct {
	tests     *IQTestService
	cron      *cron.Cron
	cancel    context.CancelFunc
	startOnce sync.Once
	stopOnce  sync.Once
}

func ProvideIQTestSchedulerService(tests *IQTestService) *IQTestSchedulerService {
	ctx, cancel := context.WithCancel(context.Background())
	timer := cron.New(cron.WithLocation(tests.scheduleLocation),
		cron.WithChain(cron.SkipIfStillRunning(cron.DiscardLogger)))
	s := &IQTestSchedulerService{tests: tests, cron: timer, cancel: cancel}
	timer.Schedule(cron.Every(time.Minute), cron.FuncJob(func() { s.scan(ctx, time.Now()) }))
	timer.Schedule(cron.Every(time.Minute), cron.FuncJob(func() { tests.scanIQRecoveries(ctx) }))
	timer.Schedule(cron.Every(15*time.Second), cron.FuncJob(func() {
		if err := tests.DrainIQNotifications(ctx); err != nil && ctx.Err() == nil {
			logger.LegacyPrintf("service.iq_test", "IQ mail: %v", err)
		}
	}))
	s.Start()
	return s
}

func (s *IQTestSchedulerService) Start() {
	s.startOnce.Do(s.cron.Start)
}

func (s *IQTestSchedulerService) Stop() {
	s.stopOnce.Do(func() {
		s.cancel()
		select {
		case <-s.cron.Stop().Done():
		case <-time.After(3 * time.Second):
			logger.LegacyPrintf("service.iq_test_scheduler", "IQ benchmark scheduler stop timed out")
		}
	})
}

func (s *IQTestSchedulerService) scan(ctx context.Context, now time.Time) {
	if err := s.tests.checkIQTestEnabled(ctx); err != nil {
		if infraerrors.Reason(err) != "IQ_TEST_DISABLED" {
			logger.LegacyPrintf("service.iq_test_scheduler", "Read IQ benchmark settings: %v", err)
		}
		return
	}
	plans, err := s.tests.ListDueSchedules(ctx, now)
	if err != nil {
		logger.LegacyPrintf("service.iq_test_scheduler", "List due IQ benchmark schedules: %v", err)
		return
	}
	// One scheduled worker leaves room for other IQ operations.
	for _, plan := range plans {
		if ctx.Err() != nil || s.tests.baseCtx.Err() != nil {
			return
		}
		_, err := s.tests.runIQSchedule(ctx, plan.ID, &now)
		if errors.Is(err, errIQBusy) {
			return
		}
		if err != nil && !errors.Is(err, errIQScheduleRunning) && infraerrors.Reason(err) != "IQ_TEST_DISABLED" {
			logger.LegacyPrintf("service.iq_test_scheduler", "Run IQ benchmark schedule %d: %v", plan.ID, err)
		}
	}
}
