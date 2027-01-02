package rbac

import (
	"testing"

	"github.com/sparkve/sparkved/internal/models"
)

func TestCanPerformInScope(t *testing.T) {
	allowDev := []ScopeRule{
		{Kind: ScopeResourcePool, ResourcePool: "dev", Allow: true},
	}
	if !CanPerformInScope(models.RoleVMOperator, ActionOperateVM, "dev", allowDev) {
		t.Fatal("expected VMOperator allowed to operate VM in dev pool")
	}
	if CanPerformInScope(models.RoleVMOperator, ActionOperateVM, "prod", allowDev) {
		t.Fatal("expected VMOperator denied outside allowed dev pool")
	}
	if CanPerformInScope(models.RoleVMOperator, ActionReadVM, "prod", allowDev) {
		t.Fatal("expected allowlist confinement to deny read outside allowed dev pool")
	}
	if CanPerformInScope(models.RoleVMOperator, ActionOperateVM, "", allowDev) {
		t.Fatal("expected empty resource pool denied when scope rules exist")
	}
	// Role ceiling cannot be escalated by an allow rule.
	escalate := []ScopeRule{
		{Kind: ScopeResourcePool, ResourcePool: "dev", Actions: []Action{ActionDeleteVM}, Allow: true},
	}
	if CanPerformInScope(models.RoleAuditor, ActionDeleteVM, "dev", escalate) {
		t.Fatal("expected scope rule not to escalate Auditor role")
	}

	// Explicit deny overrides wildcard allow and prevents prefix collision (prod/* != prod2/app).
	hierarchical := []ScopeRule{
		{Kind: ScopeResourcePool, ResourcePool: "prod/*", Allow: true},
		{Kind: ScopeResourcePool, ResourcePool: "prod/restricted", Allow: false},
	}
	if !CanPerformInScope(models.RoleClusterAdmin, ActionManageStorage, "prod/app-1", hierarchical) {
		t.Fatal("expected prod/app-1 allowed by prod/*")
	}
	if CanPerformInScope(models.RoleClusterAdmin, ActionManageStorage, "prod/restricted", hierarchical) {
		t.Fatal("expected explicit deny to override prod/* allow")
	}
	if CanPerformInScope(models.RoleClusterAdmin, ActionManageStorage, "prod2/app-1", hierarchical) {
		t.Fatal("expected prod/* not to match prod2/app-1")
	}

	// Deny-only rules keep unmatched pools governed by base role matrix.
	denyOnly := []ScopeRule{
		{Kind: ScopeResourcePool, ResourcePool: "prod", Actions: []Action{ActionDeleteVM}, Allow: false},
	}
	if CanPerformInScope(models.RoleClusterAdmin, ActionDeleteVM, "prod", denyOnly) {
		t.Fatal("expected deny-only rule to block delete in prod")
	}
	if !CanPerformInScope(models.RoleClusterAdmin, ActionReadVM, "prod", denyOnly) {
		t.Fatal("expected non-denied action to remain allowed in prod")
	}
	if !CanPerformInScope(models.RoleClusterAdmin, ActionDeleteVM, "staging", denyOnly) {
		t.Fatal("expected unmatched pool to remain allowed under deny-only rules")
	}

	// Empty rules preserve existing CanPerform semantics.
	if !CanPerformInScope(models.RoleSuperAdmin, ActionManageRBAC, "prod", nil) {
		t.Fatal("expected empty scope rules to defer to CanPerform")
	}
	if CanPerformInScope(models.RoleVMOperator, ActionDeleteVM, "dev", nil) {
		t.Fatal("expected role denial to stand when rules are empty")
	}

	// Traversal or malformed pool fails closed.
	if CanPerformInScope(models.RoleSuperAdmin, ActionReadVM, "prod/../secret", allowDev) {
		t.Fatal("expected traversal resource pool denied")
	}
	if CanPerformInScope(models.RoleSuperAdmin, ActionReadVM, "prod/*", allowDev) {
		t.Fatal("expected wildcard target resource pool denied")
	}
}
