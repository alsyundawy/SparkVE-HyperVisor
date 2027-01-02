// Package reconcile implements SparkVE's ADR-007 desired vs observed VM state reconciler.
// Observed hypervisor state is never silently overwritten with desired state.
package reconcile

// DesiredSpec captures persistent control-plane intent for a single VM.
type DesiredSpec struct {
	VMID       string
	Name       string
	NodeID     string
	PowerState string // "running" | "stopped"
	VCPUs      int
	MemoryGB   int
	Generation int64
}

// ObservedState captures live runtime state returned by libvirt/QMP.
type ObservedState struct {
	VMID     string
	Name     string
	NodeID   string
	Status   string // "running" | "stopped" | "paused" | "crashed"
	VCPUs    int
	MemoryGB int
}

// ActionKind enumerates deterministic reconciliation actions.
type ActionKind string

// Supported reconciliation action kinds.
const (
	ActionStart         ActionKind = "start"
	ActionStop          ActionKind = "stop"
	ActionCreateMissing ActionKind = "create_missing"
	ActionResize        ActionKind = "resize"
	ActionReportUnknown ActionKind = "report_unmanaged"
)

// Action describes a single non-destructive reconciliation step produced by Plan.
type Action struct {
	Kind       ActionKind `json:"kind"`
	VMID       string     `json:"vmId"`
	Name       string     `json:"name"`
	NodeID     string     `json:"nodeId"`
	Generation int64      `json:"generation"`
	Reason     string     `json:"reason"`
}

// Plan computes deterministic drift actions without mutating observed state.
func Plan(desired []DesiredSpec, observed []ObservedState) []Action {
	obsByID := make(map[string]ObservedState, len(observed))
	for _, o := range observed {
		obsByID[o.VMID] = o
	}
	seen := make(map[string]bool, len(desired))
	actions := make([]Action, 0)

	for _, d := range desired {
		seen[d.VMID] = true
		obs, exists := obsByID[d.VMID]
		if !exists {
			actions = append(actions, Action{
				Kind:       ActionCreateMissing,
				VMID:       d.VMID,
				Name:       d.Name,
				NodeID:     d.NodeID,
				Generation: d.Generation,
				Reason:     "desired VM missing from observed hypervisor inventory",
			})
			continue
		}
		if d.PowerState == "running" && obs.Status != "running" {
			actions = append(actions, Action{
				Kind:       ActionStart,
				VMID:       d.VMID,
				Name:       d.Name,
				NodeID:     obs.NodeID,
				Generation: d.Generation,
				Reason:     "desired power state is running; observed is " + obs.Status,
			})
		} else if d.PowerState == "stopped" && obs.Status == "running" {
			actions = append(actions, Action{
				Kind:       ActionStop,
				VMID:       d.VMID,
				Name:       d.Name,
				NodeID:     obs.NodeID,
				Generation: d.Generation,
				Reason:     "desired power state is stopped; observed is running",
			})
		}
		if (d.VCPUs > 0 && obs.VCPUs != d.VCPUs) || (d.MemoryGB > 0 && obs.MemoryGB != d.MemoryGB) {
			actions = append(actions, Action{
				Kind:       ActionResize,
				VMID:       d.VMID,
				Name:       d.Name,
				NodeID:     obs.NodeID,
				Generation: d.Generation,
				Reason:     "CPU or memory allocation differs from desired generation",
			})
		}
	}

	for _, o := range observed {
		if !seen[o.VMID] {
			actions = append(actions, Action{
				Kind:   ActionReportUnknown,
				VMID:   o.VMID,
				Name:   o.Name,
				NodeID: o.NodeID,
				Reason: "observed domain is not yet tracked in desired state",
			})
		}
	}
	return actions
}
