// Package rbac enforces server-side role-based access control permissions.
package rbac

import (
	"github.com/sparkve/sparkved/internal/models"
)

// Action identifies a discrete control-plane permission.
type Action string

const (
	// ActionReadCluster grants read access to cluster state and telemetry.
	ActionReadCluster Action = "cluster:read"
	// ActionManageCluster grants mutating cluster, quorum, and integration operations.
	ActionManageCluster Action = "cluster:manage"
	// ActionReadVM grants read access to virtual machine inventory.
	ActionReadVM Action = "vm:read"
	// ActionOperateVM grants start, stop, reboot, suspend, resume, and snapshot operations.
	ActionOperateVM Action = "vm:operate"
	// ActionCreateVM grants virtual machine creation and provisioning operations.
	ActionCreateVM Action = "vm:create"
	// ActionDeleteVM grants virtual machine removal operations.
	ActionDeleteVM Action = "vm:delete"
	// ActionMigrateVM grants virtual machine migration operations.
	ActionMigrateVM Action = "vm:migrate"
	// ActionManageStorage grants storage, RBD, image, and Cloud-Init management.
	ActionManageStorage Action = "storage:manage"
	// ActionManageNetwork grants bridge, VLAN, IPAM, and firewall management.
	ActionManageNetwork Action = "network:manage"
	// ActionManageBackup grants backup schedule and archive operations.
	ActionManageBackup Action = "backup:manage"
	// ActionManageRBAC grants user and API token administration.
	ActionManageRBAC Action = "rbac:manage"
)

var roleMatrix = map[models.Role]map[Action]bool{
	models.RoleSuperAdmin: {
		ActionReadCluster:   true,
		ActionManageCluster: true,
		ActionReadVM:        true,
		ActionOperateVM:     true,
		ActionCreateVM:      true,
		ActionDeleteVM:      true,
		ActionMigrateVM:     true,
		ActionManageStorage: true,
		ActionManageNetwork: true,
		ActionManageBackup:  true,
		ActionManageRBAC:    true,
	},
	models.RoleClusterAdmin: {
		ActionReadCluster:   true,
		ActionManageCluster: true,
		ActionReadVM:        true,
		ActionOperateVM:     true,
		ActionCreateVM:      true,
		ActionDeleteVM:      true,
		ActionMigrateVM:     true,
		ActionManageStorage: true,
		ActionManageNetwork: true,
		ActionManageBackup:  true,
		ActionManageRBAC:    false,
	},
	models.RoleVMOperator: {
		ActionReadCluster:   true,
		ActionManageCluster: false,
		ActionReadVM:        true,
		ActionOperateVM:     true,
		ActionCreateVM:      true,
		ActionDeleteVM:      false,
		ActionMigrateVM:     true,
		ActionManageStorage: false,
		ActionManageNetwork: false,
		ActionManageBackup:  false,
		ActionManageRBAC:    false,
	},
	models.RoleAuditor: {
		ActionReadCluster:   true,
		ActionManageCluster: false,
		ActionReadVM:        true,
		ActionOperateVM:     false,
		ActionCreateVM:      false,
		ActionDeleteVM:      false,
		ActionMigrateVM:     false,
		ActionManageStorage: false,
		ActionManageNetwork: false,
		ActionManageBackup:  false,
		ActionManageRBAC:    false,
	},
}

// CanPerform evaluates least-privilege RBAC authorization strictly server-side.
func CanPerform(role models.Role, action Action) bool {
	perms, ok := roleMatrix[role]
	if !ok {
		return false
	}
	return perms[action]
}
