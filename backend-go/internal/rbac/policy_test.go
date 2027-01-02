package rbac

import (
	"testing"

	"github.com/sparkve/sparkved/internal/models"
)

func TestCanPerform(t *testing.T) {
	cases := []struct {
		role   models.Role
		action Action
		want   bool
	}{
		{models.RoleSuperAdmin, ActionManageRBAC, true},
		{models.RoleClusterAdmin, ActionManageRBAC, false},
		{models.RoleClusterAdmin, ActionManageStorage, true},
		{models.RoleVMOperator, ActionMigrateVM, true},
		{models.RoleVMOperator, ActionDeleteVM, false},
		{models.RoleAuditor, ActionReadVM, true},
		{models.RoleAuditor, ActionOperateVM, false},
		{models.Role("unknown"), ActionReadCluster, false},
	}

	for _, tc := range cases {
		if got := CanPerform(tc.role, tc.action); got != tc.want {
			t.Errorf("CanPerform(%q, %q) = %v, want %v", tc.role, tc.action, got, tc.want)
		}
	}
}
