// Package helperproto defines the strictly allowlisted JSON-over-Unix-socket RPC protocol
// between the unprivileged sparkved control plane and the privileged sparkved-helper daemon.
package helperproto

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// SocketPath is the canonical root:sparkve (0660) helper socket outside /run/sparkve.
	SocketPath = "/run/sparkve-helper/helper.sock"
	// MaxMessageBytes caps single RPC request and response frames.
	MaxMessageBytes = 1 << 20 // 1 MiB
	// ProtocolVersion identifies the helper RPC wire contract.
	ProtocolVersion = "1"
)

// Method enumerates every privileged RPC operation permitted on sparkved-helper.
type Method string

// Privileged RPC method identifiers accepted by sparkved-helper.
const (
	MethodNetworkApply       Method = "network.apply"
	MethodFirewallApply      Method = "firewall.apply"
	MethodSDNApply           Method = "sdn.apply"
	MethodLXCExec            Method = "lxc.exec"
	MethodLXCUsernsExec      Method = "lxc.usernsexec"
	MethodVirtV2VRun         Method = "virtv2v.run"
	MethodVMAExtract         Method = "vma.extract"
	MethodStorageMount       Method = "storage.mount"
	MethodBackupFileBrowse   Method = "backup.file_browse"
	MethodSmartProbe         Method = "smart.probe"
	MethodSystemdFailedUnits Method = "systemd.failed_units"
	MethodCephStats          Method = "ceph.stats"
	MethodCephRBD            Method = "ceph.rbd"
	MethodOrchProbe          Method = "orch.probe"
	MethodKSMSet             Method = "ksm.set"
	MethodAPTApply           Method = "apt.apply"
)

var allowedMethods = map[Method]bool{
	MethodNetworkApply:       true,
	MethodFirewallApply:      true,
	MethodSDNApply:           true,
	MethodLXCExec:            true,
	MethodLXCUsernsExec:      true,
	MethodVirtV2VRun:         true,
	MethodVMAExtract:         true,
	MethodStorageMount:       true,
	MethodBackupFileBrowse:   true,
	MethodSmartProbe:         true,
	MethodSystemdFailedUnits: true,
	MethodCephStats:          true,
	MethodCephRBD:            true,
	MethodOrchProbe:          true,
	MethodKSMSet:             true,
	MethodAPTApply:           true,
}

// ErrMethodNotAllowed is returned for any RPC method outside the static allowlist.
var ErrMethodNotAllowed = errors.New("helper RPC method not in allowlist")

// IsAllowedMethod reports whether m is part of the static helper RPC allowlist.
func IsAllowedMethod(m Method) bool {
	return allowedMethods[m]
}

// Request represents one framed RPC invocation sent from sparkved to sparkved-helper.
type Request struct {
	Version string          `json:"version"`
	ID      string          `json:"id"`
	Method  Method          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response represents one framed RPC reply sent from sparkved-helper to sparkved.
type Response struct {
	Version string          `json:"version"`
	ID      string          `json:"id"`
	OK      bool            `json:"ok"`
	Code    string          `json:"code,omitempty"`
	Error   string          `json:"error,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
}

// Validate checks protocol version, request ID bounds, and static method allowlist.
func (r Request) Validate() error {
	if r.Version != ProtocolVersion {
		return fmt.Errorf("unsupported helper protocol version %q", r.Version)
	}
	if id := strings.TrimSpace(r.ID); id == "" || len(id) > 64 {
		return errors.New("helper request id must be 1..64 characters")
	}
	if !IsAllowedMethod(r.Method) {
		return fmt.Errorf("%w: %q", ErrMethodNotAllowed, r.Method)
	}
	if len(r.Params) > MaxMessageBytes {
		return errors.New("helper request params exceed maximum size")
	}
	return nil
}

// DecodeStrict unmarshals a single bounded JSON value rejecting unknown fields and trailing data.
func DecodeStrict(r io.Reader, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r, MaxMessageBytes+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing data in helper RPC frame")
	}
	return nil
}

// OrchProbeParams configures a strictly read-only orchestrator probe in sparkved-helper.
type OrchProbeParams struct {
	Kind      string `json:"kind"` // docker | podman | vagrant | kubernetes
	Path      string `json:"path,omitempty"`
	Container string `json:"container,omitempty"`
}

// CephRBDParams configures an allowlisted RBD command executed by sparkved-helper.
type CephRBDParams struct {
	Action string `json:"action"` // ls | create | rm | info | export-diff | scrub
	Pool   string `json:"pool"`
	Image  string `json:"image,omitempty"`
	SizeMB int64  `json:"sizeMb,omitempty"`
}

// KSMParams configures adaptive KSM tuning values.
type KSMParams struct {
	Run            int `json:"run"`
	PagesToScan    int `json:"pagesToScan,omitempty"`
	SleepMillisecs int `json:"sleepMillisecs,omitempty"`
}
