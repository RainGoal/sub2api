package admin

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// parseOpsGroupFilter keeps the legacy ID for response metadata and uses the
// union of both parameters when the multi-group parameter is present.
func parseOpsGroupFilter(c *gin.Context) (*int64, []int64, error) {
	var groupID *int64
	if value := strings.TrimSpace(c.Query("group_id")); value != "" {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			return nil, nil, errors.New("Invalid group_id") //nolint:staticcheck // Preserve the legacy HTTP error message.
		}
		groupID = &id
	}

	var groupIDs []int64
	for _, value := range c.QueryArray("group_ids") {
		for _, part := range strings.Split(value, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id <= 0 {
				return nil, nil, errors.New("invalid group_ids")
			}
			groupIDs = append(groupIDs, id)
		}
	}
	if len(groupIDs) > 0 && groupID != nil {
		groupIDs = append(groupIDs, *groupID)
	}
	slices.Sort(groupIDs)
	groupIDs = slices.Compact(groupIDs)
	if len(groupIDs) > service.OpsMaxSelectedGroups {
		return nil, nil, errors.New("too many group_ids")
	}
	return groupID, groupIDs, nil
}
