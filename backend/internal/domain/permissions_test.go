package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizePermissions(t *testing.T) {
	grants, err := NormalizePermissions([]string{PermClaudePoolRequests, PermClaudePoolBalance, PermClaudePoolRequests})
	require.NoError(t, err)
	require.Equal(t, []string{PermClaudePoolBalance, PermClaudePoolNodes, PermClaudePoolRequests}, grants)

	grants, err = NormalizePermissions(nil)
	require.NoError(t, err)
	require.Equal(t, []string{}, grants)

	_, err = NormalizePermissions([]string{PermClaudePoolNodes, "claude_pool:unknown"})
	require.ErrorContains(t, err, "unknown permission")
}

func TestPermissionDefinitionsAreIndependent(t *testing.T) {
	definitions := PermissionDefinitions()
	require.Len(t, definitions, 4)
	for _, definition := range definitions {
		require.NotNil(t, definition.Requires)
		if definition.Code == PermClaudePoolBalance {
			require.Equal(t, []string{PermClaudePoolNodes}, definition.Requires)
			definition.Requires[0] = "modified"
		}
	}
	grants, err := NormalizePermissions([]string{PermClaudePoolBalance})
	require.NoError(t, err)
	require.Equal(t, []string{PermClaudePoolBalance, PermClaudePoolNodes}, grants)
}
