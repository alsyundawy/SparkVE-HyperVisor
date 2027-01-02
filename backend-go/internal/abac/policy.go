// Package abac implements deny-overrides-allow fine-grained scope authorization (IAM-03).
// Scopes follow datacenter/cluster/node/resource hierarchies (e.g. "dc1/prod/node1/vm-101").
package abac

import "strings"

// Effect specifies whether a binding permits or denies matching requests.
type Effect string

// Supported ABAC rule effects.
const (
	EffectAllow Effect = "allow"
	EffectDeny  Effect = "deny"
)

// Binding grants or denies an action pattern over a hierarchical scope pattern.
type Binding struct {
	Effect   Effect   `json:"effect"`
	Actions  []string `json:"actions"`
	Scope    string   `json:"scope"`
	TenantID string   `json:"tenantId,omitempty"`
}

// Request represents a single server-verified authorization query.
type Request struct {
	Action   string
	Scope    string
	TenantID string
}

// Evaluate decides whether bindings permit req. Explicit deny always overrides allow.
// If no allow binding matches, access is denied (fail-closed).
func Evaluate(bindings []Binding, req Request) bool {
	if strings.TrimSpace(req.Action) == "" || strings.TrimSpace(req.Scope) == "" {
		return false
	}
	allowed := false
	for _, b := range bindings {
		if b.TenantID != "" && b.TenantID != req.TenantID {
			continue
		}
		if !matchAction(b.Actions, req.Action) || !matchScope(b.Scope, req.Scope) {
			continue
		}
		if b.Effect == EffectDeny {
			return false
		}
		if b.Effect == EffectAllow {
			allowed = true
		}
	}
	return allowed
}

func matchAction(patterns []string, target string) bool {
	for _, p := range patterns {
		if p == "*" || p == target {
			return true
		}
		if strings.HasSuffix(p, ":*") && strings.HasPrefix(target, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

func matchScope(pattern, target string) bool {
	pParts := strings.Split(strings.Trim(pattern, "/"), "/")
	tParts := strings.Split(strings.Trim(target, "/"), "/")
	if len(pParts) == 1 && pParts[0] == "*" {
		return true
	}
	for i, p := range pParts {
		if p == "**" {
			return true
		}
		if i >= len(tParts) {
			return false
		}
		if p != "*" && p != tParts[i] {
			return false
		}
	}
	return len(pParts) == len(tParts)
}
