package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type iqDispatchRepo struct {
	AccountRepository
	blocked      bool
	blockedGroup int64
	err          error
}

func (r *iqDispatchRepo) IsIQQuarantined(_ context.Context, _ int64, groupID int64) (bool, error) {
	return r.blocked || groupID > 0 && groupID == r.blockedGroup, r.err
}

type iqDispatchTransport struct {
	HTTPUpstream
	calls int
}

func (t *iqDispatchTransport) Do(*http.Request, string, int64, int) (*http.Response, error) {
	t.calls++
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestIQDispatchIsolatesOnlySelectedGroup(t *testing.T) {
	a := &Account{ID: 12, Status: StatusActive, Schedulable: true, GroupIDs: []int64{4, 5}, IQQuarantinedGroupIDs: []int64{4}}
	blocked, allowed := int64(4), int64(5)
	require.True(t, a.IsSchedulable())
	require.True(t, shouldClearStickySessionForGroup(a, "", &blocked))
	require.False(t, shouldClearStickySessionForGroup(a, "", &allowed))
	require.Empty(t, filterIQGroupAccounts(derefSchedulableAccounts([]*Account{a}), &blocked))
	require.Len(t, filterIQGroupAccounts(derefSchedulableAccounts([]*Account{a}), &allowed), 1)
	require.Empty(t, filterIQGroupAccounts([]Account{*a}, &blocked))
	require.Equal(t, []int64{4, 5}, a.GroupIDs)
	direct := &iqDispatchTransport{}
	repo := &iqDispatchRepo{blockedGroup: blocked}
	gateway := guardIQUpstream(direct, repo)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := WithAPIKeyFallbackGroup(req.Context(), &Group{ID: blocked})
	_, err := gateway.Do(req.WithContext(ctx), "", a.ID, 1)
	require.ErrorIs(t, err, errAccountIQQuarantined)
	_, err = gateway.DoWithTLS(req.WithContext(ctx), "", a.ID, 1, nil)
	require.ErrorIs(t, err, errAccountIQQuarantined)
	require.NoError(t, checkIQDispatch(ctx, repo, a.ID, allowed))
	ctx = WithAPIKeyFallbackGroup(ctx, &Group{ID: allowed})
	sel := &AccountSelectionResult{iqDispatchGroupID: blocked}
	_, err = gateway.Do(req.WithContext(sel.DispatchContext(ctx)), "", a.ID, 1)
	require.ErrorIs(t, err, errAccountIQQuarantined)
	require.Equal(t, allowed, iqRequestGroupID(ctx))
	_, err = gateway.Do(req.WithContext(ctx), "", a.ID, 1)
	require.NoError(t, err)
	require.Equal(t, 1, direct.calls)
	a.IQQuarantined = true
	require.True(t, a.IsIQQuarantinedForGroup(allowed))
	require.True(t, a.IsIQQuarantinedForGroup(0))
}

func TestIQDispatchRechecksBeforeRetry(t *testing.T) {
	repo := &iqDispatchRepo{}
	direct := &iqDispatchTransport{}
	gateway := guardIQUpstream(direct, repo)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	_, err := gateway.Do(req, "", 12, 1)
	require.NoError(t, err)
	repo.blocked = true
	_, err = gateway.Do(req, "", 12, 1)
	require.ErrorIs(t, err, errAccountIQQuarantined)
	_, err = gateway.DoWithTLS(req, "", 12, 1, nil)
	require.ErrorIs(t, err, errAccountIQQuarantined)
	require.Equal(t, 1, direct.calls)
	_, err = direct.Do(req, "", 12, 1)
	require.NoError(t, err)
	repo.blocked = false
	repo.err = errors.New("db unavailable")
	_, err = gateway.Do(req, "", 12, 1)
	require.ErrorIs(t, err, repo.err)
	require.Equal(t, 2, direct.calls)
	repo.err = nil
	_, err = gateway.Do(req, "", 12, 1)
	require.NoError(t, err)
	require.Equal(t, 3, direct.calls)
}

func TestIQQuarantineIndependentLimits(t *testing.T) {
	a := &Account{Status: StatusActive, Schedulable: true, IQQuarantined: true}
	require.False(t, a.IsSchedulable())
	require.True(t, shouldClearStickySession(a, ""))
	require.Empty(t, filterIQGroupAccounts(derefSchedulableAccounts([]*Account{a}), nil))
	a.Schedulable = false
	a.IQQuarantined = false
	a.IQManualOverride = true
	require.False(t, a.IsSchedulable())
	a.Schedulable = true
	until := time.Now().Add(time.Hour)
	a.TempUnschedulableUntil = &until
	require.False(t, a.IsSchedulable())
	a.TempUnschedulableUntil = nil
	require.True(t, a.IsSchedulable())
}
