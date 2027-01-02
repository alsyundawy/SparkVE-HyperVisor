// Package orchestrator — shell-free live runtime probes for Docker, Podman, Vagrant & kubectl (ECO-04).
package orchestrator

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/executil"
)

// RuntimeProbe captures real host orchestrator CLI availability and live output.
type RuntimeProbe struct {
	Kind      string `json:"kind"`
	Binary    string `json:"binary"`
	Available bool   `json:"available"`
	Output    string `json:"output,omitempty"`
}

// ProbeRuntime checks docker, podman, vagrant, or kubectl without shell execution.
func ProbeRuntime(ctx context.Context, kind string) (RuntimeProbe, error) {
	var bin string
	var args []string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "docker":
		bin = "docker"
		args = []string{"ps", "--format", "{{.ID}}\t{{.Names}}\t{{.Status}}"}
	case "podman":
		bin = "podman"
		args = []string{"ps", "--format", "{{.ID}}\t{{.Names}}\t{{.Status}}"}
	case "vagrant":
		bin = "vagrant"
		args = []string{"global-status"}
	case "kubernetes":
		bin = "kubectl"
		args = []string{"version", "--client", "-o", "json"}
	default:
		return RuntimeProbe{}, errors.New("unsupported orchestrator kind")
	}
	available, output := executil.RunBoundedProbe(ctx, 5*time.Second, bin, args...)
	return RuntimeProbe{
		Kind:      kind,
		Binary:    bin,
		Available: available,
		Output:    output,
	}, nil
}
