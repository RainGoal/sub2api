package admin

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type iqQuarantineHandlerRepo struct {
	service.IQTestRepository
	service.IQQuarantineRepository
	filter    domain.IQQuarantineFilter
	id, actor int64
	action    string
	groupID   *int64
}

func (r *iqQuarantineHandlerRepo) OverrideIQAccount(_ context.Context, id, actor int64, action string, groupID *int64, _ func(context.Context, int64) error) error {
	r.groupID = groupID
	r.id, r.actor, r.action = id, actor, action
	return nil
}

func (r *iqQuarantineHandlerRepo) ChangeIQQuarantine(_ context.Context, id, actor int64, action string) (int64, error) {
	r.id, r.actor, r.action = id, actor, action
	return 15, nil
}

func (r *iqQuarantineHandlerRepo) ListIQQuarantines(_ context.Context, f domain.IQQuarantineFilter) ([]domain.IQQuarantine, int64, error) {
	r.filter = f
	if f.GroupID == 9 {
		return []domain.IQQuarantine{{ID: 9, AccountID: 15, GroupID: 9, Scope: domain.IQScopeGroup, Status: "active", Schedulable: true}}, 1, nil
	}
	return []domain.IQQuarantine{{ID: 8, AccountID: 15, Status: "paused", Schedulable: true}}, 101, nil
}

func (*iqQuarantineHandlerRepo) GetIQQuarantine(_ context.Context, id int64) (*domain.IQQuarantine, error) {
	if id != 8 {
		return nil, domain.ErrIQTestNotFound
	}
	return &domain.IQQuarantine{ID: id, Status: "released"}, nil
}

func (*iqQuarantineHandlerRepo) RetryIQQuarantineMail(_ context.Context, id int64) error {
	if id != 8 {
		return sql.ErrNoRows
	}
	return nil
}

type iqQuarantineHandlerAccounts struct{ service.AccountRepository }

func (*iqQuarantineHandlerAccounts) GetByIDs(context.Context, []int64) ([]*service.Account, error) {
	return []*service.Account{{ID: 15, Status: service.StatusActive, Schedulable: true, IQQuarantined: true, GroupIDs: []int64{7, 9}}}, nil
}

func TestIQQuarantineHandler(t *testing.T) {
	repo := &iqQuarantineHandlerRepo{}
	config := &iqHandlerSettings{values: map[string]string{service.SettingKeySMTPHost: "smtp.example.org", service.SettingKeySMTPFrom: "admin@example.org"}}
	settings := service.NewSettingService(config, nil)
	h := NewIQTestHandler(service.NewIQTestService(repo, &iqQuarantineHandlerAccounts{}, nil, settings, nil, nil), settings)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42}) })
	router.GET("/quarantines", h.ListQuarantines)
	router.PATCH("/quarantines/:id", h.ChangeQuarantine)
	router.POST("/quarantines/:id/retest", h.RetestQuarantine)
	router.POST("/quarantines/:id/resend", h.ResendNotification)
	router.POST("/accounts/:id/override", h.OverrideAccount)
	router.POST("/notifications/test", h.TestNotification)
	router.GET("/settings", h.GetSettings)
	router.PUT("/settings", h.UpdateSettings)
	call := func(method, path, body string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, status, rec.Code, "%s %s: %s", method, path, rec.Body.String())
		return rec.Body.String()
	}

	for _, query := range []string{"group_id=0", "account_id=no", "status=invalid"} {
		call(http.MethodGet, "/quarantines?"+query, "", http.StatusBadRequest)
	}
	result := call(http.MethodGet, "/quarantines?account_id=15&group_id=7&status=paused&page=2&page_size=150", "", http.StatusOK)
	require.Equal(t, domain.IQQuarantineFilter{AccountID: 15, GroupID: 7, Status: "paused", Page: 2, PageSize: 100}, repo.filter)
	require.Contains(t, result, `"affected_group_ids":[7,9]`)
	require.Contains(t, result, `"effective_schedulable":false`)
	require.Contains(t, result, `"total":101`)
	require.NotContains(t, result, "snapshot")
	result = call(http.MethodGet, "/quarantines?group_id=9", "", http.StatusOK)
	require.Contains(t, result, `"scope":"group"`)
	require.Contains(t, result, `"affected_group_ids":[9]`)
	require.Contains(t, result, `"effective_schedulable":false`)

	// The feature switch blocks retesting, but must never trap an account in quarantine.
	call(http.MethodPost, "/quarantines/8/retest", "", http.StatusForbidden)
	call(http.MethodPost, "/quarantines/0/retest", "", http.StatusBadRequest)
	call(http.MethodPost, "/quarantines/8/resend", "", http.StatusOK)
	call(http.MethodPost, "/quarantines/9/resend", "", http.StatusBadRequest)
	call(http.MethodPatch, "/quarantines/8", `{"action":"release"}`, http.StatusBadRequest)
	call(http.MethodPost, "/accounts/15/override", `{"action":"resume"}`, http.StatusBadRequest)
	call(http.MethodPost, "/accounts/15/override", `{}`, http.StatusBadRequest)
	call(http.MethodPost, "/accounts/15/override", `{"action":"hold","group_id":7}`, http.StatusBadRequest)
	call(http.MethodPost, "/accounts/15/override", `{"action":"release","group_id":0}`, http.StatusBadRequest)
	require.Empty(t, repo.action)
	call(http.MethodPost, "/accounts/15/override", `{"action":"release","group_id":7}`, http.StatusOK)
	require.Equal(t, int64(7), *repo.groupID)
	for _, action := range []string{"release", "hold", "auto", "pause", "resume"} {
		method, path, id := http.MethodPost, "/accounts/15/override", int64(15)
		if action == "pause" || action == "resume" {
			method, path, id = http.MethodPatch, "/quarantines/8", 8
		}
		result = call(method, path, `{"action":"`+action+`"}`, http.StatusOK)
		require.Contains(t, result, `"success":true`)
		if id == 15 {
			require.Nil(t, repo.groupID)
			require.Contains(t, result, `"effective_schedulable":false`)
		}
		require.Equal(t, id, repo.id)
		require.Equal(t, int64(42), repo.actor)
		require.Equal(t, action, repo.action)
	}

	require.Contains(t, call(http.MethodGet, "/settings", "", http.StatusOK), `"iq_test_smtp_ready":true`)
	const base = `{"iq_test_enabled":true,"iq_test_public_enabled":false,"iq_test_public_require_auth":true`
	call(http.MethodPut, "/settings", base+`,"iq_test_notify_emails":["invalid"]}`, http.StatusBadRequest)
	require.Empty(t, config.values[service.SettingKeyIQTestNotifyEmails])
	call(http.MethodPut, "/settings", base+`,"iq_test_notify_emails":[" ops@example.org ","Ops@example.org"]}`, http.StatusOK)
	call(http.MethodPut, "/settings", base+"}", http.StatusOK)
	require.JSONEq(t, `["ops@example.org"]`, config.values[service.SettingKeyIQTestNotifyEmails])
	call(http.MethodPost, "/quarantines/8/retest", "", http.StatusConflict)
	call(http.MethodPost, "/quarantines/9/retest", "", http.StatusNotFound)
	for _, input := range []string{`{}`, `{"event":"released","emails":["invalid"]}`, `{"event":"other","emails":["ops@example.org"]}`} {
		call(http.MethodPost, "/notifications/test", input, http.StatusBadRequest)
	}
	result = call(http.MethodPost, "/notifications/test", `{"event":"quarantined","emails":["ops@example.org"]}`, http.StatusServiceUnavailable)
	require.Contains(t, result, "IQ_TEST_NOTIFICATION_FAILED")
}
