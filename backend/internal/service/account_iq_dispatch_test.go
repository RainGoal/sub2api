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
	blocked bool
	err     error
}

func (r *iqDispatchRepo) IsIQQuarantined(context.Context, int64) (bool, error) {
	return r.blocked, r.err
}

type iqDispatchTransport struct {
	HTTPUpstream
	calls int
}

func (t *iqDispatchTransport) Do(*http.Request, string, int64, int) (*http.Response, error) {
	t.calls++
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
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
	require.Empty(t, derefAccounts([]*Account{a}))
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
