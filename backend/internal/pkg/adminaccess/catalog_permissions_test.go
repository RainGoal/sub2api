package adminaccess

import "testing"

func TestScopedPermissionCatalogRequiresExplicitGrant(t *testing.T) {
	for _, id := range []string{"accounts.identity.read", "accounts.usage.read", "accounts.options.write", "accounts.rate.write", "groups.list.read", "groups.capacity.read", "openai.tokens.refresh"} {
		found := false
		for _, entry := range PermissionCatalog() {
			if entry.ID == id {
				found = true
			}
		}
		if !found {
			t.Errorf("权限未登记: %s", id)
		}
	}
	if RouteAllowed(Policy{}, "POST", "/api/v1/admin/openai/refresh-token") {
		t.Fatal("旧策略不得继承新增权限")
	}
}

func TestUserLookupAndRedeemFulfillmentPermissions(t *testing.T) {
	const lookup = "/api/v1/admin/users/lookup"
	const fulfill = "/api/v1/admin/redeem-codes/create-and-redeem"
	read := Policy{GlobalPermissions: []string{"users.read"}}
	redeem := Policy{GlobalPermissions: []string{"redeem.fulfill"}}
	if err := ValidatePolicy(redeem); err != nil {
		t.Fatal(err)
	}
	if !RouteAllowed(read, "GET", lookup) || !RouteAllowed(redeem, "POST", fulfill) {
		t.Fatal("explicit grants must authorize their routes")
	}
	for _, tc := range []struct {
		policy       Policy
		method, path string
	}{
		{redeem, "GET", lookup},
		{read, "POST", fulfill},
		{Policy{GlobalPermissions: []string{"payment.fulfill", "users.balance.write", "subscriptions.assign"}}, "POST", fulfill},
		{redeem, "GET", fulfill},
		{redeem, "GET", "/api/v1/admin/redeem-codes"},
		{redeem, "POST", "/api/v1/admin/redeem-codes/generate"},
		{redeem, "DELETE", "/api/v1/admin/redeem-codes/:id"},
	} {
		if RouteAllowed(tc.policy, tc.method, tc.path) {
			t.Errorf("unexpected permission for %s %s with %v", tc.method, tc.path, tc.policy.GlobalPermissions)
		}
	}
}
