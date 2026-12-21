package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

// Record returns nil for an event with no transition, or one of Case and Review.
type TimeoutRecord struct {
	Case   *TimeoutCase
	Review *TimeoutReview
}

type TimeoutReview struct {
	Event               TimeoutEvent
	EventID, LatestCase int64
}

type TimeoutScope struct {
	Model    string
	Endpoint OpenAIEndpointCapability
}

// Only IDs and version stamps cross the transaction boundary. Each scope
// must independently meet the minimum after intersecting with live accounts.
type TimeoutCapacity struct {
	GroupVersion   time.Time
	ChannelVersion time.Time
	ChannelID      int64
	Monitors       []TimeoutScope
	RouteVersions  map[int64]time.Time
	Versions       map[int64]time.Time
	Candidates     map[TimeoutScope][]int64
}

var ErrTimeoutCapacityChanged = errors.New("timeout capacity snapshot changed")

type TimeoutProtectionDetail struct {
	TriggerID    int64                    `json:"trigger_id"`
	Minimum      int                      `json:"min_available"`
	Remaining    *int                     `json:"remaining"`
	LimitedModel string                   `json:"limited_model,omitempty"`
	Endpoint     OpenAIEndpointCapability `json:"endpoint,omitempty"`
}
type TimeoutProtectionEvent struct {
	ID          int64     `json:"id"`
	GroupID     int64     `json:"group_id"`
	AccountID   int64     `json:"account_id"`
	GroupName   string    `json:"group_name"`
	AccountName string    `json:"account_name"`
	Model       string    `json:"model"`
	Reason      string    `json:"reason"`
	At          time.Time `json:"at"`
	Revision    int64     `json:"revision"`
	TimeoutProtectionDetail
}

// Only the admin policy editor needs this estimate. Keep it off the gateway path.
func (s *TimeoutService) BaseAvailable(ctx context.Context, groupID int64) (int, error) {
	return s.store.BaseAvailable(ctx, groupID)
}

func (s *TimeoutService) ProtectionEvents(ctx context.Context, f TimeoutFilter, reason string) ([]TimeoutProtectionEvent, int64, error) {
	return s.store.ProtectionEvents(ctx, f, reason)
}

// Bound expensive scans per replica. Concurrent requests may share a read-only
// snapshot, but every write is serialized and revalidated in PostgreSQL.
type timeoutCapacityChecks struct {
	scans    singleflight.Group
	slots    chan struct{}
	warnings *cache.Cache
}

func newTimeoutCapacityChecks() timeoutCapacityChecks {
	return timeoutCapacityChecks{slots: make(chan struct{}, 8), warnings: cache.New(time.Minute, time.Minute)}
}

func (s *TimeoutService) sharedTimeoutCapacity(ctx context.Context, e TimeoutEvent) (*TimeoutCapacity, error) {
	key := fmt.Sprintf("%d/%d/%d/%s/%q/%q", e.GroupID, e.AccountID, e.Revision, e.Endpoint, e.PublicModel, e.Model)
	result := s.capacity.scans.DoChan(key, func() (any, error) {
		if s.capacity.slots != nil {
			select {
			case s.capacity.slots <- struct{}{}:
				defer func() { <-s.capacity.slots }()
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return s.timeoutCapacity(ctx, e)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-result:
		snapshot, _ := res.Val.(*TimeoutCapacity)
		return snapshot, res.Err
	}
}

func (s *TimeoutService) reviewTimeout(ctx context.Context, review TimeoutReview) (*TimeoutCase, error) {
	// Keep part of the event budget for the decision even if a dependency stalls.
	deadline := time.Now().Add(1400 * time.Millisecond)
	if end, ok := ctx.Deadline(); ok && end.Add(-400*time.Millisecond).Before(deadline) {
		deadline = end.Add(-400 * time.Millisecond)
	}
	// Do not pin unrelated models to the triggering request's composite route,
	// sticky selection or proxy bypass. Only its cancellation and budget apply.
	prep, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	cause := "snapshot_changed"
	for attempt := 0; attempt < 2 && prep.Err() == nil; attempt++ {
		snapshot, err := s.sharedTimeoutCapacity(prep, review.Event)
		if err != nil || prep.Err() != nil {
			cause = "lookup_failed"
			break
		}
		c, err := s.store.DecideIsolation(ctx, review, snapshot)
		if !errors.Is(err, ErrTimeoutCapacityChanged) {
			return c, err
		}
	}
	if prep.Err() != nil {
		cause = "budget_exhausted"
	}
	e := review.Event
	if s.capacity.warnings == nil || s.capacity.warnings.Add(fmt.Sprintf("%d/%d", e.GroupID, e.AccountID), true, cache.DefaultExpiration) == nil {
		slog.Warn("timeout capacity unavailable", "group_id", e.GroupID, "account_id", e.AccountID, "reason", cause)
	}
	return s.store.DecideIsolation(ctx, review, nil)
}
