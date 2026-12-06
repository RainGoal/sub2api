//go:build unit

package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSubscriptionPlanRecommendationAPIContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:plan_recommendation_contract?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	settings := newStubSettingRepo()
	settings.SetAll(map[string]string{service.SettingPaymentEnabled: "true"})
	payments := service.NewPaymentConfigService(client, settings, nil)
	admin := adminhandler.NewPaymentHandler(nil, payments)
	user := handler.NewPaymentHandler(nil, payments)
	router := gin.New()
	router.POST("/admin/plans", admin.CreatePlan)
	router.PUT("/admin/plans/:id", admin.UpdatePlan)
	router.GET("/admin/plans", admin.ListPlans)
	router.GET("/payment/checkout", user.GetCheckoutInfo)
	router.GET("/payment/checkout-info", user.GetCheckoutInfo)
	router.GET("/payment/public/plans", user.GetPublicPlans)

	request := func(method, path, body string, wantStatus int) json.RawMessage {
		t.Helper()
		status, response := doRequest(t, router, method, path, body, map[string]string{"Content-Type": "application/json"})
		require.Equal(t, wantStatus, status, response)
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(response), &envelope))
		return envelope.Data
	}
	assertRecommended := func(raw json.RawMessage, want bool) int64 {
		t.Helper()
		var plan struct {
			ID            int64 `json:"id"`
			IsRecommended *bool `json:"is_recommended"`
		}
		require.NoError(t, json.Unmarshal(raw, &plan))
		require.NotNil(t, plan.IsRecommended, string(raw))
		require.Equal(t, want, *plan.IsRecommended)
		return plan.ID
	}
	create := func(extra string) int64 {
		t.Helper()
		body := `{"name":"Plan","group_id":1,"price":10,"validity_days":30,"validity_unit":"day","for_sale":true,"is_public":true` + extra + `}`
		return assertRecommended(request(http.MethodPost, "/admin/plans", body, http.StatusCreated), extra != "")
	}
	defaultID := create("")
	firstID := create(`,"is_recommended":true`)
	secondID := create(`,"is_recommended":true`)
	assertRecommended(request(http.MethodPut, fmt.Sprintf("/admin/plans/%d", firstID), `{"name":"Renamed"}`, http.StatusOK), true)
	assertRecommended(request(http.MethodPut, fmt.Sprintf("/admin/plans/%d", firstID), `{"is_recommended":false}`, http.StatusOK), false)
	assertRecommended(request(http.MethodPut, fmt.Sprintf("/admin/plans/%d", firstID), `{"is_recommended":true}`, http.StatusOK), true)
	plan, err := payments.GetPlan(ctx, firstID)
	require.NoError(t, err)
	require.True(t, plan.IsRecommended)

	for _, path := range []string{"/admin/plans", "/payment/checkout", "/payment/checkout-info", "/payment/public/plans"} {
		t.Run(path, func(t *testing.T) {
			raw := request(http.MethodGet, path, "", http.StatusOK)
			if path != "/admin/plans" {
				var result struct {
					Plans json.RawMessage `json:"plans"`
				}
				require.NoError(t, json.Unmarshal(raw, &result))
				raw = result.Plans
			}
			var plans []json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &plans))
			require.Len(t, plans, 3)
			for _, rawPlan := range plans {
				var identity struct {
					ID int64 `json:"id"`
				}
				require.NoError(t, json.Unmarshal(rawPlan, &identity))
				require.Contains(t, []int64{defaultID, firstID, secondID}, identity.ID)
				assertRecommended(rawPlan, identity.ID != defaultID)
			}
		})
	}
}
