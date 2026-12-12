package service

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

const (
	iqBaselineMinSamples  = 3
	iqOverviewAverageRuns = 7
	iqDegradationDelta    = -20
)

func (s *IQTestService) applyIQBaseline(ctx context.Context, run *domain.IQTestRun, prompt *domain.IQTestPrompt) error {
	var readErr error
	if run.Status == domain.IQTestStatusSuccess && run.AutoScore != nil && run.TargetType == domain.IQTestTargetGroup &&
		run.GroupID != nil && run.PromptID != nil && run.FinishedAt != nil {
		scores, err := s.ListBaselineScores(ctx, run)
		if err != nil {
			readErr = err
			if ctx.Err() == nil {
				logger.LegacyPrintf("service.iq_test", "Read IQ benchmark baseline for run %d: %v", run.ID, err)
			}
		} else {
			run.BaselineScore, run.BaselineDelta = nil, nil
			if len(scores) >= iqBaselineMinSamples {
				var sum float64
				for _, score := range scores {
					sum += score
				}
				mean := sum / float64(len(scores))
				run.BaselineScore = &mean
			}
		}
	}
	if run.BaselineScore != nil && run.AutoScore != nil {
		delta := *run.AutoScore - *run.BaselineScore
		run.BaselineDelta = &delta
	}
	setIQAutoVerdict(run, prompt)
	return readErr
}

func setIQAutoVerdict(run *domain.IQTestRun, prompt *domain.IQTestPrompt) {
	run.DegradationReason = ""
	switch {
	case run.Status != domain.IQTestStatusSuccess || !run.FormatValid || run.AutoScore == nil || !validIQScore(*run.AutoScore):
		run.AutoVerdict = "abnormal"
	case *run.AutoScore < prompt.PassScore:
		run.AutoVerdict = "degraded"
		run.DegradationReason = fmt.Sprintf("低于及格线 %.1f 分", prompt.PassScore)
	case run.BaselineDelta != nil && *run.BaselineDelta <= iqDegradationDelta:
		run.AutoVerdict = "degraded"
		run.DegradationReason = fmt.Sprintf("较近期基线下降 %.1f 分", -*run.BaselineDelta)
	case *run.AutoScore >= prompt.ExcellentScore:
		run.AutoVerdict = "excellent"
	default:
		run.AutoVerdict = "normal"
	}
}

func (s *IQTestService) GetOverview(ctx context.Context) ([]domain.IQTestOverviewItem, error) {
	runs, err := s.ListOverviewRuns(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]domain.IQTestOverviewItem, 0)
	// The repository returns contiguous groups ordered latest first.
	for first := 0; first < len(runs); {
		last := first + 1
		for last < len(runs) && sameIQOverviewSeries(runs[first], runs[last]) {
			last++
		}
		items = append(items, summarizeIQOverviewSeries(runs[first:last]))
		first = last
	}
	return items, nil
}

func sameIQOverviewSeries(a, b domain.IQTestOverviewRun) bool {
	if a.GroupID != b.GroupID || a.RequestedModel != b.RequestedModel {
		return false
	}
	if a.PromptID == nil || b.PromptID == nil {
		return a.PromptID == b.PromptID
	}
	return *a.PromptID == *b.PromptID
}

func effectiveIQVerdict(run domain.IQTestOverviewRun) string {
	if run.AdminVerdict != "" {
		return run.AdminVerdict
	}
	return run.AutoVerdict
}

func summarizeIQOverviewSeries(runs []domain.IQTestOverviewRun) domain.IQTestOverviewItem {
	latest := runs[0]
	item := domain.IQTestOverviewItem{
		GroupID: latest.GroupID, RequestedModel: latest.RequestedModel, PromptID: latest.PromptID, PromptName: latest.PromptName,
		LatestRunID: latest.ID, LatestScore: latest.AutoScore, EffectiveVerdict: effectiveIQVerdict(latest),
		BaselineDelta: latest.BaselineDelta, Scores: make([]domain.IQTestOverviewScore, len(runs)),
	}
	var sum float64
	var count int
	for i, run := range runs {
		item.Scores[len(runs)-1-i] = domain.IQTestOverviewScore{Score: run.AutoScore, FinishedAt: run.FinishedAt}
		if i < iqOverviewAverageRuns && run.AutoScore != nil {
			sum += *run.AutoScore
			count++
		}
		verdict := effectiveIQVerdict(run)
		if i == item.ConsecutiveDegraded && (verdict == "degraded" || verdict == "abnormal") {
			item.ConsecutiveDegraded++
		}
	}
	if count > 0 {
		mean := sum / float64(count)
		item.AverageScore = &mean
	}
	item.Alert = item.ConsecutiveDegraded >= 2
	return item
}
