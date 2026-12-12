package dto

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestIQQuarantineAccountListProjection(t *testing.T) {
	account := AccountFromService(&service.Account{Schedulable: true, IQQuarantined: true, IQManualOverride: true, IQQuarantinedGroupIDs: []int64{12}})
	item := AccountListItemFromAccount(account)
	require.True(t, item.Schedulable)
	require.True(t, item.IQQuarantined)
	require.Equal(t, []int64{12}, item.IQQuarantinedGroupIDs)
	require.True(t, item.IQManualOverride)
}
