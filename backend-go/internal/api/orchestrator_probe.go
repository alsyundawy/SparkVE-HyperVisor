// Package api — helper-backed orchestrator runtime summary and honest CLI probe reasons.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/orchestrator"
)

func firstLineBounded(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	var clean strings.Builder
	clean.Grow(len(s))
	for _, r := range sanitizeLine(s) {
		if r >= 0x20 && r != 0x7f {
			clean.WriteRune(r)
		}
	}
	out := strings.TrimSpace(clean.String())
	runes := []rune(out)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "..."
	}
	return out
}

func formatOrchContainersResult(raw json.RawMessage) (string, bool) {
	var resp struct {
		Data []struct {
			ID     string   `json:"Id"`
			Names  []string `json:"Names"`
			Status string   `json:"Status"`
			State  string   `json:"State"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", false
	}
	if len(resp.Data) == 0 {
		return "", true
	}
	var b strings.Builder
	for i, c := range resp.Data {
		if i > 0 {
			b.WriteByte('\n')
		}
		id := c.ID
		if len(id) > 12 {
			id = id[:12]
		}
		name := "-"
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		status := c.Status
		if status == "" {
			status = c.State
		}
		fmt.Fprintf(&b, "%s\t%s\t%s", id, name, status)
	}
	return b.String(), true
}

func probeOrchContainersViaHelper(ctx context.Context, kind string) (string, bool) {
	var raw json.RawMessage
	// Decode into RawMessage because helperclient.Call uses DisallowUnknownFields().
	if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, helperproto.OrchProbeParams{
		Kind: kind,
		Path: "/containers/json?all=1",
	}, &raw); err != nil {
		return "", false
	}
	return formatOrchContainersResult(raw)
}

func probeOrchVagrantViaHelper(ctx context.Context) (string, bool) {
	var raw json.RawMessage
	if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, helperproto.OrchProbeParams{
		Kind: "vagrant",
	}, &raw); err != nil {
		return "", false
	}
	var resp struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", false
	}
	return resp.Output, true
}

func probeOrchestratorSummary(ctx context.Context, kind string) (available bool, reason, source string) {
	helperNote := ""
	if kind == "vagrant" {
		if out, ok := probeOrchVagrantViaHelper(ctx); ok {
			if summary := firstLineBounded(out, 140); summary != "" {
				return true, "vagrant global-status reachable via sparkved-helper", "sparkved-helper"
			}
			return true, "vagrant runtime reachable via sparkved-helper", "sparkved-helper"
		}
		helperNote = "sparkved-helper probe unavailable"
	}
	if kind == "docker" || kind == "podman" {
		var raw json.RawMessage
		if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, helperproto.OrchProbeParams{
			Kind: kind,
			Path: "/info",
		}, &raw); err == nil {
			var info struct {
				Data struct {
					ServerVersion string `json:"ServerVersion"`
					Version       struct {
						Version string `json:"Version"`
					} `json:"version"`
				} `json:"data"`
			}
			ver := ""
			if json.Unmarshal(raw, &info) == nil {
				ver = info.Data.ServerVersion
				if ver == "" {
					ver = info.Data.Version.Version
				}
			}
			if ver != "" {
				return true, fmt.Sprintf("%s daemon %s reachable via sparkved-helper (/info)", kind, sanitizeLine(ver)), "sparkved-helper"
			}
			return true, fmt.Sprintf("%s daemon reachable via sparkved-helper (/info)", kind), "sparkved-helper"
		} else {
			helperNote = "sparkved-helper probe unavailable"
		}
	}

	probe, pErr := orchestrator.ProbeRuntime(ctx, kind)
	if pErr != nil {
		return false, firstLineBounded(pErr.Error(), 220), "probe"
	}
	if probe.Available {
		if kind == "kubernetes" {
			return true, "kubectl client binary verified (cluster/kubeconfig not probed)", "host-cli"
		}
		return true, fmt.Sprintf("%s CLI runtime available", probe.Binary), "host-cli"
	}

	if _, lookErr := exec.LookPath(probe.Binary); lookErr != nil {
		return false, fmt.Sprintf("%s CLI not found in host PATH", probe.Binary), "host-cli"
	}
	if out := firstLineBounded(probe.Output, 220); out != "" {
		return false, fmt.Sprintf("%s CLI installed, runtime check failed: %s", probe.Binary, out), "host-cli"
	}
	if helperNote != "" {
		return false, fmt.Sprintf("%s CLI installed, daemon unavailable: %s", probe.Binary, helperNote), "sparkved-helper"
	}
	return false, fmt.Sprintf("%s CLI installed, but runtime daemon is inactive or access was denied", probe.Binary), "host-cli"
}
