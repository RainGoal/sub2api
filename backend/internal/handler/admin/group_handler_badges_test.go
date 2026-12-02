package admin

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupRequestsDecodeBadges(t *testing.T) {
	var create CreateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"name":"badges","badges":[{"text":"上新","text_en":"New","tone":"accent","is_new":true,"expires_at":"2026-12-09T10:00:00+08:00"}]}`), &create))
	require.Len(t, create.Badges, 1)
	require.Equal(t, "New", create.Badges[0].TextEn)
	require.True(t, create.Badges[0].IsNew)
	require.NotNil(t, create.Badges[0].ExpiresAt)
	sanitizeCreateGroupRequestForSimpleMode(&create)
	require.Len(t, create.Badges, 1)

	var omitted, empty, replacement UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{}`), &omitted))
	require.Nil(t, omitted.Badges)
	require.NoError(t, json.Unmarshal([]byte(`{"badges":[]}`), &empty))
	require.NotNil(t, empty.Badges)
	require.Empty(t, *empty.Badges)
	require.NoError(t, json.Unmarshal([]byte(`{"badges":[{"text":"推荐","tone":"accent"}]}`), &replacement))
	sanitizeUpdateGroupRequestForSimpleMode(&replacement)
	require.NotNil(t, replacement.Badges)
	require.Len(t, *replacement.Badges, 1)
}

func TestSimpleModeGroupResponsePreservesExpiredRawBadges(t *testing.T) {
	expired := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	group := &service.Group{Badges: domain.GroupBadges{{Text: "上新", TextEn: "New", Tone: "accent", IsNew: true, ExpiresAt: &expired}}}
	encoded, err := json.Marshal(groupForSimpleMode(group))
	require.NoError(t, err)
	var response map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &response))
	require.JSONEq(t, `[{"text":"上新","text_en":"New","tone":"accent","is_new":true,"expires_at":"2020-01-01T00:00:00Z"}]`, string(response["badges"]))
}
