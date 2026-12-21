package service

import (
	"context"
	"errors"
	"net/http"
)

type timeoutDispatchKey struct{}

func checkSelectedTimeout(ctx context.Context, id int64) error {
	svc, _ := ctx.Value(timeoutDispatchKey{}).(*TimeoutService)
	return checkTimeoutDispatch(ctx, svc, 0, id)
}

const (
	groupTimeoutReason GatewayFailureReason = "group_first_output_timeout"
	groupBlockedReason GatewayFailureReason = "group_timeout_isolation"
)

func (e *UpstreamFailoverError) IsGroupTimeout() bool {
	return e != nil && e.Reason == groupTimeoutReason
}

func isTimeoutDispatchError(err error) bool {
	var e *UpstreamFailoverError
	return errors.As(err, &e) && (e.IsGroupTimeout() || e.Reason == groupBlockedReason)
}

func checkTimeoutDispatch(ctx context.Context, svc *TimeoutService, groupID, accountID int64) error {
	if svc == nil || accountID <= 0 {
		return nil
	}
	if groupID <= 0 {
		groupID = iqRequestGroupID(ctx)
	}
	if groupID <= 0 {
		return nil
	}
	blocked, err := svc.Blocked(ctx, groupID, accountID)
	if err == nil && !blocked {
		return nil
	}
	// A stale sticky/cache hit isn't an upstream failure. Never penalize the account.
	return &UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable, Reason: groupBlockedReason, RequestScopedTransient: true}
}

// Keep the shared snapshot immutable. A binding can disappear between selection
// and dispatch, so the transport checks it again without using this projection.
func filterTimeoutAccounts(ctx context.Context, svc *TimeoutService, groupID *int64, accounts []Account) []Account {
	if svc == nil || groupID == nil || *groupID <= 0 || len(accounts) == 0 {
		return accounts
	}
	blocked, err := svc.BlockedAccounts(ctx, *groupID)
	if trace := ProbeTraceFromContext(ctx); trace != nil {
		exhausted := len(accounts) > 0
		for i := range accounts {
			if !blocked[accounts[i].ID] {
				exhausted = false
				break
			}
		}
		trace.timeoutFilter(*groupID, blocked, exhausted, err)
	}
	if err != nil {
		return nil
	}
	if len(blocked) == 0 {
		return accounts
	}
	var kept []Account
	for i := range accounts {
		if blocked[accounts[i].ID] {
			if kept == nil {
				kept = make([]Account, 0, len(accounts))
				kept = append(kept, accounts[:i]...)
			}
		} else if kept != nil {
			kept = append(kept, accounts[i])
		}
	}
	if kept == nil {
		return accounts
	}
	return kept
}

func (s *OpenAIGatewayService) checkWSDispatch(ctx context.Context, accountID, groupID int64) error {
	if err := checkIQDispatch(ctx, s.accountRepo, accountID, groupID); err != nil {
		return err
	}
	return checkTimeoutDispatch(ctx, s.timeoutService, groupID, accountID)
}
