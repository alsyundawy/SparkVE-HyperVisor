package abac

import "testing"

func TestEvaluateDenyOverridesAllowAndTenantIsolation(t *testing.T) {
	bindings := []Binding{
		{Effect: EffectAllow, Actions: []string{"vm:*"}, Scope: "dc1/prod/**", TenantID: "t-acme"},
		{Effect: EffectDeny, Actions: []string{"vm:delete"}, Scope: "dc1/prod/node1/vm-db-01", TenantID: "t-acme"},
	}

	if !Evaluate(bindings, Request{Action: "vm:start", Scope: "dc1/prod/node1/vm-db-01", TenantID: "t-acme"}) {
		t.Fatal("expected vm:start allowed for tenant t-acme")
	}
	if Evaluate(bindings, Request{Action: "vm:delete", Scope: "dc1/prod/node1/vm-db-01", TenantID: "t-acme"}) {
		t.Fatal("expected explicit deny to override allow for vm:delete")
	}
	if Evaluate(bindings, Request{Action: "vm:start", Scope: "dc1/prod/node1/vm-db-01", TenantID: "t-other"}) {
		t.Fatal("expected cross-tenant request denied")
	}
	if Evaluate(bindings, Request{Action: "storage:delete", Scope: "dc1/prod/node1/pool0", TenantID: "t-acme"}) {
		t.Fatal("expected unmatched action denied")
	}
}
