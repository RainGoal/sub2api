package handler

import (
	"context"
	"sort"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type claudePoolAccess interface {
	AccessStatus(context.Context) error
}

func effectivePermissions(ctx context.Context, user *service.User, pool claudePoolAccess) []string {
	out := []string{}
	if user == nil || (len(user.Permissions) == 0 && !user.IsAdmin()) {
		return out
	}
	ready := pool != nil && pool.AccessStatus(ctx) == nil
	for _, definition := range domain.PermissionDefinitions() {
		if definition.Module == domain.PermissionModuleClaudePool {
			if ready && hasClaudePoolPermission(user, definition.Code) {
				out = append(out, definition.Code)
			}
		} else if user.HasPermission(definition.Code) {
			out = append(out, definition.Code)
		}
	}
	sort.Strings(out)
	return out
}

func hasClaudePoolPermission(user *service.User, code string) bool {
	// Keep a malformed or legacy balance-only grant from bypassing the registry dependency.
	return user.IsAdmin() || (user.HasPermission(code) &&
		(code != domain.PermClaudePoolBalance || user.HasPermission(domain.PermClaudePoolNodes)))
}

func authUserDTO(ctx context.Context, user *service.User, pool claudePoolAccess) *dto.User {
	out := dto.UserFromService(user)
	if out != nil {
		out.Permissions = effectivePermissions(ctx, user, pool)
	}
	return out
}
