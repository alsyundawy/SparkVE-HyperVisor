// Package orchestrator builds validated argv-only commands for Docker, Podman, Vagrant, and K3s runtimes.
package orchestrator

import (
	"errors"
	"regexp"
	"strings"
)

var validTarget = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,62}$`)

// CommandSpec represents a shell-free executable invocation for an orchestrator runtime.
type CommandSpec struct {
	Binary string   `json:"binary"`
	Args   []string `json:"args"`
}

// BuildInspectCommand returns an allowlisted read-only inspection command (zero shell exec).
func BuildInspectCommand(kind string, name string) (CommandSpec, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	n := strings.TrimSpace(name)
	if !validTarget.MatchString(n) || strings.Contains(n, "..") {
		return CommandSpec{}, errors.New("invalid orchestrator target name")
	}
	switch k {
	case "docker":
		return CommandSpec{Binary: "docker", Args: []string{"inspect", "--", n}}, nil
	case "podman":
		return CommandSpec{Binary: "podman", Args: []string{"inspect", "--", n}}, nil
	case "vagrant":
		return CommandSpec{Binary: "vagrant", Args: []string{"status", "--machine-readable", n}}, nil
	case "kubernetes", "k3s":
		return CommandSpec{Binary: "kubectl", Args: []string{"get", "nodes", "-o", "json"}}, nil
	default:
		return CommandSpec{}, errors.New("unsupported orchestrator kind")
	}
}
