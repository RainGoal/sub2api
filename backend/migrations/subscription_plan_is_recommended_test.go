package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubscriptionPlanIsRecommendedMigration(t *testing.T) {
	content, err := FS.ReadFile("260_subscription_plan_is_recommended.sql")
	require.NoError(t, err)
	require.Equal(t, "ALTER TABLE subscription_plans ADD COLUMN IF NOT EXISTS is_recommended BOOLEAN NOT NULL DEFAULT FALSE;",
		strings.Join(strings.Fields(string(content)), " "))
}
