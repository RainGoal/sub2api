package domain

import (
	"fmt"
	"sort"
)

const (
	PermissionModuleClaudePool = "claude_pool"
	PermClaudePoolNodes        = "claude_pool:nodes"
	PermClaudePoolBalance      = "claude_pool:balance"
	PermClaudePoolRequests     = "claude_pool:requests"
	PermClaudePoolBans         = "claude_pool:bans"
)

type PermissionDefinition struct {
	Code     string   `json:"code"`
	Module   string   `json:"module"`
	Requires []string `json:"requires"`
}

var permissionRegistry = []PermissionDefinition{
	{Code: PermClaudePoolNodes, Module: PermissionModuleClaudePool},
	{Code: PermClaudePoolBalance, Module: PermissionModuleClaudePool, Requires: []string{PermClaudePoolNodes}},
	{Code: PermClaudePoolRequests, Module: PermissionModuleClaudePool},
	{Code: PermClaudePoolBans, Module: PermissionModuleClaudePool},
}

func PermissionDefinitions() []PermissionDefinition {
	out := make([]PermissionDefinition, len(permissionRegistry))
	for i, definition := range permissionRegistry {
		out[i] = definition
		out[i].Requires = append([]string{}, definition.Requires...)
	}
	return out
}

func permissionDefinition(code string) (PermissionDefinition, bool) {
	for _, definition := range permissionRegistry {
		if definition.Code == code {
			return definition, true
		}
	}
	return PermissionDefinition{}, false
}

func IsKnownPermission(code string) bool {
	_, ok := permissionDefinition(code)
	return ok
}

// NormalizePermissions canonicalizes an explicit grant list and adds required grants.
func NormalizePermissions(codes []string) ([]string, error) {
	granted := make(map[string]struct{}, len(codes))
	pending := append([]string(nil), codes...)
	for len(pending) > 0 {
		code := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if _, exists := granted[code]; exists {
			continue
		}
		definition, ok := permissionDefinition(code)
		if !ok {
			return nil, fmt.Errorf("unknown permission %q", code)
		}
		granted[code] = struct{}{}
		pending = append(pending, definition.Requires...)
	}
	out := make([]string, 0, len(granted))
	for code := range granted {
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}
