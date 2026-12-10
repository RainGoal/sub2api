package admin

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestParseOpsGroupFilter(t *testing.T) {
	many := make([]string, service.OpsMaxSelectedGroups+1)
	for i := range many {
		many[i] = strconv.Itoa(i + 1)
	}
	for _, tc := range []struct {
		name    string
		query   string
		groupID int64
		ids     []int64
		err     string
	}{
		{name: "unfiltered"},
		{name: "legacy", query: "?group_id=4", groupID: 4},
		{name: "normalize repeated lists and merge legacy", query: "?group_ids=9,3&group_ids=3,%205&group_id=2", groupID: 2, ids: []int64{2, 3, 5, 9}},
		{name: "known ID listed twice", query: "?group_ids=4&group_id=4", groupID: 4, ids: []int64{4}},
		{name: "empty", query: "?group_ids=", err: "invalid group_ids"},
		{name: "blank member", query: "?group_ids=1,,2", err: "invalid group_ids"},
		{name: "negative", query: "?group_ids=-1", err: "invalid group_ids"},
		{name: "zero", query: "?group_ids=0", err: "invalid group_ids"},
		{name: "fraction", query: "?group_ids=2.5", err: "invalid group_ids"},
		{name: "overflow", query: "?group_ids=9223372036854775808", err: "invalid group_ids"},
		{name: "validate legacy with list", query: "?group_ids=1,2&group_id=x", err: "Invalid group_id"},
		{name: "too many distinct IDs", query: "?group_ids=" + strings.Join(many, ","), err: "too many group_ids"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/"+tc.query, nil)
			id, ids, err := parseOpsGroupFilter(c)
			if tc.err != "" {
				require.EqualError(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.ids, ids)
			if tc.groupID == 0 {
				require.Nil(t, id)
			} else {
				require.NotNil(t, id)
				require.Equal(t, tc.groupID, *id)
			}
		})
	}
}

func TestOpsDashboardSnapshotV2CacheKeyIncludesNormalizedGroups(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	keyFor := func(query string) string {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
		id, ids, err := parseOpsGroupFilter(c)
		require.NoError(t, err)
		return buildOpsDashboardSnapshotV2CacheKey(&service.OpsDashboardFilter{
			StartTime: start,
			EndTime:   start.Add(time.Hour),
			GroupID:   id,
			GroupIDs:  ids,
		}, 60)
	}

	multi := keyFor("group_ids=3,2,3&group_ids=1")
	require.Equal(t, keyFor("group_ids=1,2,3"), multi)
	require.NotEqual(t, keyFor("group_ids=1,2,4"), multi)
	require.NotEqual(t, keyFor("group_id=1"), multi)
	require.NotEqual(t, keyFor(""), multi)
}
