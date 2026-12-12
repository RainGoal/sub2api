//go:build integration

package repository

import "testing"

func TestIQQuarantineMailPostgres(t *testing.T) {
	checkIQQuarantineMailPostgres(t, integrationDB)
}
