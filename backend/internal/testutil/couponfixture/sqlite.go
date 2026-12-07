package couponfixture

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

var batchTargetCheck = regexp.MustCompile(`CHECK \(target_type IN \([^()]+\)\)`)

// SQLiteDDL adapts the coupon migrations to SQLite, which cannot change a
// CHECK in place or use IF NOT EXISTS when adding a column.
func SQLiteDDL(t *testing.T, filteredTargets bool) string {
	t.Helper()
	base, err := migrations.FS.ReadFile("262_payment_coupons.sql")
	require.NoError(t, err)
	ddl := string(base)
	if filteredTargets {
		upgrade, err := migrations.FS.ReadFile("263_payment_coupon_filtered_target.sql")
		require.NoError(t, err)
		before := batchTargetCheck.FindAllString(ddl, -1)
		after := batchTargetCheck.FindAllString(string(upgrade), -1)
		require.Len(t, before, 1)
		require.Len(t, after, 1)
		ddl = strings.Replace(ddl, before[0], after[0], 1)
	}
	softDelete, err := migrations.FS.ReadFile("264_payment_coupon_template_soft_delete.sql")
	require.NoError(t, err)
	ddl += "\n" + strings.Replace(string(softDelete), "ADD COLUMN IF NOT EXISTS ", "ADD COLUMN ", 1)
	return strings.NewReplacer(
		"BIGSERIAL PRIMARY KEY", "INTEGER PRIMARY KEY AUTOINCREMENT",
		"'[]'::jsonb", "'[]'",
		"TIMESTAMPTZ", "DATETIME",
		"NOW()", "CURRENT_TIMESTAMP",
	).Replace(ddl)
}
