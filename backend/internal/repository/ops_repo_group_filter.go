package repository

import (
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func hasOpsGroupFilter(filter *service.OpsDashboardFilter) bool {
	return len(filter.GroupIDs) > 0 || (filter.GroupID != nil && *filter.GroupID > 0)
}

func opsGroupCondition(column string, index int, groupID *int64, groupIDs []int64) (string, any) {
	if len(groupIDs) > 0 {
		return fmt.Sprintf("%s = ANY($%d)", column, index), pq.Array(groupIDs)
	}
	if groupID != nil && *groupID > 0 {
		return fmt.Sprintf("%s = $%d", column, index), *groupID
	}
	return "", nil
}

func opsHourlyScope(filter *service.OpsDashboardFilter, index int) (string, []any) {
	if filter == nil {
		return "platform IS NULL AND group_id IS NULL", nil
	}
	platform := strings.ToLower(strings.TrimSpace(filter.Platform))
	groupCondition, groupArg := opsGroupCondition("group_id", index, filter.GroupID, filter.GroupIDs)
	if groupCondition != "" {
		args := []any{groupArg}
		if platform != "" {
			groupCondition += fmt.Sprintf(" AND platform = $%d", index+1)
			args = append(args, platform)
		}
		return groupCondition, args
	}
	if platform != "" {
		return fmt.Sprintf("platform = $%d AND group_id IS NULL", index), []any{platform}
	}
	return "platform IS NULL AND group_id IS NULL", nil
}
