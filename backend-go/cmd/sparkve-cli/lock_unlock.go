// Package main — sparkve-cli lock force-unlock audited confirmation payload emitter (G.4 #10 / G.5 #9.2).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/sparkve/sparkved/pkg/sparkveclient"
)

const (
	maxLockUnlockReasonLen = 500
	lockModeDryRun         = "dry-run"
	lockModeAuditConfirm   = "confirmation-audit-required"
)

var lockVMIDRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

type lockAuditPayload struct {
	Command              string   `json:"command"`
	Action               string   `json:"action"`
	VMID                 string   `json:"vmid"`
	ResourceKey          string   `json:"resourceKey"`
	Mode                 string   `json:"mode"`
	DryRun               bool     `json:"dryRun"`
	Executed             bool     `json:"executed"`
	ConfirmationRequired bool     `json:"confirmationRequired"`
	Reason               string   `json:"reason,omitempty"`
	Operator             string   `json:"operator"`
	RequestedAt          string   `json:"requestedAt"`
	SQLPreview           []string `json:"sqlPreview"`
	AuditChecklist       []string `json:"auditChecklist"`
	Warnings             []string `json:"warnings"`
	Note                 string   `json:"note"`
}

func runLockCommand(args []string, getenv func(string) string, rawDefault bool, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "force-unlock" {
		_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli lock force-unlock <vmid> [--reason TEXT] [--dry-run] [--raw]")
		return 2
	}
	return runLockForceUnlock(args[1:], getenv, rawDefault, stdout, stderr)
}

func runLockForceUnlock(args []string, getenv func(string) string, rawDefault bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lock force-unlock", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		reason  string
		dryRun  bool
		rawFlag bool
	)
	fs.StringVar(&reason, "reason", "", "mandatory operator justification when --dry-run=false")
	fs.BoolVar(&dryRun, "dry-run", true, "emit audit payload without mutating resource_locks (default: true)")
	fs.BoolVar(&rawFlag, "raw", false, "compact JSON output")

	// Support both `lock force-unlock <vmid> [flags]` and `lock force-unlock [flags] <vmid>`.
	var positionalVMID string
	parseArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		positionalVMID = args[0]
		parseArgs = args[1:]
	}

	if err := fs.Parse(parseArgs); err != nil {
		return 2
	}

	if positionalVMID == "" {
		if fs.NArg() != 1 {
			_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli lock force-unlock <vmid> [--reason TEXT] [--dry-run] [--raw]")
			return 2
		}
		positionalVMID = fs.Arg(0)
	} else if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli lock force-unlock <vmid> [--reason TEXT] [--dry-run] [--raw]")
		return 2
	}

	vmid := strings.TrimSpace(positionalVMID)
	if !isValidLockVMID(vmid) {
		_, _ = fmt.Fprintf(stderr, "error: invalid vmid %q (must match ^[a-zA-Z0-9._-]{1,64}$ and not contain '..')\n", vmid)
		return 2
	}

	trimmedReason := strings.TrimSpace(reason)
	if hasASCIIControlChars(trimmedReason) {
		_, _ = fmt.Fprintln(stderr, "error: --reason must not contain control characters")
		return 2
	}
	if len(trimmedReason) > maxLockUnlockReasonLen {
		_, _ = fmt.Fprintf(stderr, "error: --reason exceeds %d characters\n", maxLockUnlockReasonLen)
		return 2
	}
	if !dryRun && trimmedReason == "" {
		_, _ = fmt.Fprintln(stderr, "error: --reason is required when --dry-run=false")
		return 2
	}

	if !dryRun && getenv != nil {
		baseURL := strings.TrimSpace(getenv("SPARKVE_URL"))
		if baseURL == "" {
			baseURL = strings.TrimSpace(getenv("SPARKVE_API_URL"))
		}
		if baseURL != "" {
			return executeRemoteForceUnlock(baseURL, vmid, trimmedReason, getenv, rawDefault || rawFlag, stdout, stderr)
		}
	}

	operator := sanitizeLockOperator(getenv)
	payload := buildLockAuditPayload(vmid, trimmedReason, operator, dryRun)
	raw, err := json.Marshal(payload)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to encode lock audit payload: %v\n", err)
		return 1
	}
	if err := formatOutput(stdout, raw, rawDefault || rawFlag); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", err)
		return 1
	}
	return 0
}

func executeRemoteForceUnlock(baseURL, vmid, reason string, getenv func(string) string, compact bool, stdout, stderr io.Writer) int {
	client, err := sparkveclient.New(sparkveclient.Config{
		BaseURL: baseURL,
		Token:   getenv("SPARKVE_TOKEN"),
		CAFile:  getenv("SPARKVE_CA_FILE"),
		Timeout: 15 * time.Second,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var respMap map[string]any
	reqBody := map[string]any{
		"vmid":    vmid,
		"reason":  reason,
		"confirm": true,
	}
	err = client.DoJSON(ctx, http.MethodPost, "/api/cluster/locks/force-unlock", reqBody, &respMap)
	var apiErr *sparkveclient.APIError
	if errors.As(err, &apiErr) {
		if fmtErr := formatOutput(stdout, []byte(apiErr.Body), compact); fmtErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", fmtErr)
			return 1
		}
		_, _ = fmt.Fprintf(stderr, "error: server returned HTTP %d\n", apiErr.StatusCode)
		return 1
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: request failed: %v\n", err)
		return 1
	}
	if respMap == nil {
		respMap = map[string]any{}
	}
	respMap["executed"] = true
	raw, err := json.Marshal(respMap)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to encode server response: %v\n", err)
		return 1
	}
	if err := formatOutput(stdout, raw, compact); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", err)
		return 1
	}
	return 0
}

func isValidLockVMID(vmid string) bool {
	if !lockVMIDRe.MatchString(vmid) {
		return false
	}
	if vmid == "." || vmid == ".." || strings.Contains(vmid, "..") {
		return false
	}
	return true
}

func hasASCIIControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func sanitizeLockOperator(getenv func(string) string) string {
	if getenv == nil {
		return "unknown"
	}
	for _, key := range []string{"USER", "LOGNAME"} {
		candidate := strings.TrimSpace(getenv(key))
		if candidate != "" && lockVMIDRe.MatchString(candidate) && candidate != "." && candidate != ".." {
			return candidate
		}
	}
	return "unknown"
}

func buildLockAuditPayload(vmid, reason, operator string, dryRun bool) lockAuditPayload {
	resourceKey := "vm:" + vmid
	mode := lockModeDryRun
	note := "Dry-run audit preview only; no database row was modified."
	if !dryRun {
		mode = lockModeAuditConfirm
		note = "No destructive database mutation was executed automatically. Review this confirmation audit payload, verify the lock holder is inactive, and execute the gated SQL transaction under change control."
	}

	return lockAuditPayload{
		Command:              "lock force-unlock",
		Action:               "force-unlock",
		VMID:                 vmid,
		ResourceKey:          resourceKey,
		Mode:                 mode,
		DryRun:               dryRun,
		Executed:             false,
		ConfirmationRequired: true,
		Reason:               reason,
		Operator:             operator,
		RequestedAt:          time.Now().UTC().Format(time.RFC3339),
		SQLPreview: []string{
			fmt.Sprintf("SELECT resource_key, lock_kind, holder_id, task_id, acquired_at, expires_at FROM resource_locks WHERE resource_key = '%s';", resourceKey),
			"BEGIN;",
			fmt.Sprintf("DELETE FROM resource_locks WHERE resource_key = '%s';", resourceKey),
			"-- Confirm row count == 1 and holder task is terminated before COMMIT; otherwise ROLLBACK;",
			"COMMIT;",
		},
		AuditChecklist: []string{
			"Confirm no active backup, live migration, snapshot, resize, or clone task references this VM.",
			"Verify the lock holder node/PID in holder_id and task_id is stopped or fenced.",
			"Record this JSON confirmation audit payload and ticket reference before running the transaction.",
			"Run sparkve-cli audit-verify and confirm guest health after clearing the stale lock.",
		},
		Warnings: []string{
			"Removing an active lock can corrupt disk state or race concurrent backup/migration jobs.",
			"sparkve-cli never executes destructive resource_locks mutations blindly.",
		},
		Note: note,
	}
}
