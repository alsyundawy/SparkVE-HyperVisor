// Package rbac implements role-based access control and API token scope evaluation.
package rbac

import (
	"strings"

	"github.com/sparkve/sparkved/internal/models"
)

// ScopeKind identifies the resource hierarchy targeted by a ScopeRule.
type ScopeKind string

const (
	// ScopeResourcePool restricts permissions to named resource pools or hierarchical prefixes.
	ScopeResourcePool ScopeKind = "resource_pool"
)

// ScopeRule binds an allow or deny decision to a resource_pool pattern and optional action list.
// An empty Actions slice matches every action permitted by the principal's role.
type ScopeRule struct {
	Kind         ScopeKind `json:"kind,omitempty"`
	ResourcePool string    `json:"resourcePool"`
	Actions      []Action  `json:"actions,omitempty"`
	Allow        bool      `json:"allow"`
}

// CanPerformInScope evaluates role authorization plus optional resource_pool scope rules.
//
// Semantics:
//   - The role matrix in CanPerform is always enforced first (scopes can never escalate a role).
//   - If rules is empty, role authorization stands unchanged.
//   - When resource_pool rules are present, an empty or malformed resourcePool fails closed.
//   - Explicit deny rules (Allow == false) always override allow rules.
//   - If any resource_pool allow rule exists in rules, the target pool and action must match
//     at least one allow rule (allowlist confinement). If only deny rules exist, unmatched
//     pools remain governed by CanPerform(role, action).
func CanPerformInScope(role models.Role, action Action, resourcePool string, rules []ScopeRule) bool {
	if !CanPerform(role, action) {
		return false
	}
	if len(rules) == 0 {
		return true
	}

	pool, ok := normalizePoolScope(resourcePool)
	if !ok {
		return false
	}

	hasPoolRules := false
	hasAllowRule := false
	matchedAllow := false
	for _, rule := range rules {
		if rule.Kind != "" && rule.Kind != ScopeResourcePool {
			continue
		}
		hasPoolRules = true
		if rule.Allow {
			hasAllowRule = true
		}
		if !matchScopeAction(rule.Actions, action) {
			continue
		}
		if !matchPoolScope(rule.ResourcePool, pool) {
			continue
		}
		if !rule.Allow {
			return false
		}
		matchedAllow = true
	}
	if !hasPoolRules {
		return true
	}
	if hasAllowRule {
		return matchedAllow
	}
	return true
}

func normalizePoolScope(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\\?#%\r\n\t ") {
		return "", false
	}
	cleaned := strings.Trim(trimmed, "/")
	if cleaned == "" {
		return "", false
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, "*") {
			return "", false
		}
	}
	return cleaned, true
}

func matchScopeAction(patterns []Action, target Action) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if p == "*" || p == target {
			return true
		}
	}
	return false
}

func matchPoolScope(rawPattern, target string) bool {
	pattern := strings.Trim(strings.TrimSpace(rawPattern), "/")
	if pattern == "" || strings.ContainsAny(pattern, "\\?#%\r\n\t ") {
		return false
	}
	if pattern == "*" {
		return true
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		normPrefix, ok := normalizePoolScope(prefix)
		return ok && strings.HasPrefix(target, normPrefix+"/")
	}
	if strings.HasSuffix(pattern, "/*") {
		prefix := strings.TrimSuffix(pattern, "/*")
		normPrefix, ok := normalizePoolScope(prefix)
		return ok && strings.HasPrefix(target, normPrefix+"/")
	}
	normPattern, ok := normalizePoolScope(pattern)
	return ok && normPattern == target
}
