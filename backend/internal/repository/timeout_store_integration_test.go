//go:build integration

package repository

import "testing"

func TestTimeoutStorePostgres(t *testing.T) {
	checkTimeoutStorePostgres(t, integrationDB)
}
