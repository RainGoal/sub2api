package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lookupUserRepo struct {
	service.UserRepository
	users []service.User
}

func (r *lookupUserRepo) GetByID(_ context.Context, id int64) (*service.User, error) {
	if id == 99 {
		return nil, errors.New("database unavailable")
	}
	for _, user := range r.users {
		if user.ID == id {
			return &user, nil
		}
	}
	return nil, service.ErrUserNotFound
}

func (r *lookupUserRepo) GetByEmail(_ context.Context, email string) (*service.User, error) {
	for _, user := range r.users {
		if strings.EqualFold(user.Email, email) {
			return &user, nil
		}
	}
	return nil, service.ErrUserNotFound
}

func (r *lookupUserRepo) GetByExactUsername(_ context.Context, username string) (*service.User, error) {
	var match *service.User
	for _, user := range r.users {
		if user.Username == username {
			if match != nil {
				return nil, service.ErrUserUsernameAmbiguous
			}
			match = &user
		}
	}
	if match == nil {
		return nil, service.ErrUserNotFound
	}
	return match, nil
}

func (*lookupUserRepo) GetLatestUsedAtByUserID(context.Context, int64) (*time.Time, error) {
	return nil, nil
}

func TestAdminUserLookup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &lookupUserRepo{users: []service.User{
		{ID: 7, Email: "Mixed@Example.com", Username: "Exact_Name"},
		{ID: 8, Email: "numeric@example.com", Username: "7"},
		{ID: 9, Email: "fallback@example.com", Username: "42"},
		{ID: 10, Email: "first@example.com", Username: "Duplicate"},
		{ID: 11, Email: "second@example.com", Username: "Duplicate"},
		{ID: 12, Email: "at-sign@example.com", Username: "name@example.com"},
		{ID: 13, Email: "unavailable@example.com", Username: "99"},
		{ID: 14, Email: "numeric-first@example.com", Username: "77"},
		{ID: 15, Email: "numeric-second@example.com", Username: "77"},
	}}
	svc := service.NewAdminService(nil, repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.GET("/api/v1/admin/users/lookup", h.Lookup)

	for _, tc := range []struct {
		query  string
		status int
		id     int64
		reason string
	}{
		{"id=7", 200, 7, ""},
		{"id=42", 404, 0, "USER_NOT_FOUND"},
		{"email=%20MIXED%40example.COM%20", 200, 7, ""},
		{"email=missing%40example.com", 404, 0, "USER_NOT_FOUND"},
		{"username=%20Exact_Name%20", 200, 7, ""},
		{"username=Exact", 404, 0, "USER_NOT_FOUND"},
		{"username=exact_name", 404, 0, "USER_NOT_FOUND"},
		{"username=7", 200, 8, ""},
		{"username=name%40example.com", 200, 12, ""},
		{"username=Duplicate", 409, 0, "USER_USERNAME_AMBIGUOUS"},
		{"identifier=%20mixed%40EXAMPLE.COM%20", 200, 7, ""},
		{"identifier=name%40example.com", 404, 0, "USER_NOT_FOUND"},
		{"identifier=7", 200, 7, ""},
		{"identifier=%2042%20", 200, 9, ""},
		{"identifier=77", 409, 0, "USER_USERNAME_AMBIGUOUS"},
		{"identifier=99", 500, 0, ""},
		{"identifier=Exact_Name", 200, 7, ""},
		{"identifier=Duplicate", 409, 0, "USER_USERNAME_AMBIGUOUS"},
		{"identifier=missing", 404, 0, "USER_NOT_FOUND"},
		{"", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=0", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=-1", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=1.5", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=9223372036854775808", 400, 0, "INVALID_USER_LOOKUP"},
		{"email=", 400, 0, "INVALID_USER_LOOKUP"},
		{"username=%20", 400, 0, "INVALID_USER_LOOKUP"},
		{"identifier=%09", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=7&email=", 400, 0, "INVALID_USER_LOOKUP"},
		{"username=Exact_Name&identifier=7", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=7&id=7", 400, 0, "INVALID_USER_LOOKUP"},
		{"id=7&username=%ZZ", 400, 0, "INVALID_USER_LOOKUP"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/lookup?"+tc.query, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			var got struct {
				Code   int    `json:"code"`
				Reason string `json:"reason"`
				Data   *struct {
					ID int64 `json:"id"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			require.Equal(t, tc.reason, got.Reason)
			if tc.status == http.StatusOK {
				require.Zero(t, got.Code)
				require.NotNil(t, got.Data)
				require.Equal(t, tc.id, got.Data.ID)
			} else {
				require.Equal(t, tc.status, got.Code)
				require.Nil(t, got.Data)
			}
		})
	}
}
