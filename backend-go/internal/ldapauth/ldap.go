// Package ldapauth provides RFC 4514/4515 escaping, LDAPS validation, and group-to-role mapping.
package ldapauth

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/sparkve/sparkved/internal/models"
)

// Config defines an LDAPS / Active Directory directory connector using secret references only.
type Config struct {
	URL            string                 `json:"url"`
	BaseDN         string                 `json:"baseDn"`
	BindDN         string                 `json:"bindDn"`
	BindSecretRef  string                 `json:"bindSecretRef"`
	UserAttr       string                 `json:"userAttr"`
	GroupRoleMap   map[string]models.Role `json:"groupRoleMap"`
	RequireTLS12Up bool                   `json:"requireTls12Up"`
}

// ValidateConfig enforces ldaps://, secretRef-only credentials, and non-empty BaseDN.
func ValidateConfig(cfg Config) error {
	u, err := url.Parse(strings.TrimSpace(cfg.URL))
	if err != nil || u.Scheme != "ldaps" || u.Hostname() == "" || u.User != nil {
		return errors.New("ldap url must use ldaps:// without embedded credentials")
	}
	if strings.TrimSpace(cfg.BaseDN) == "" || strings.ContainsAny(cfg.BaseDN, "\r\n\x00") {
		return errors.New("invalid ldap baseDn")
	}
	if !strings.HasPrefix(cfg.BindSecretRef, "env:") && !strings.HasPrefix(cfg.BindSecretRef, "vault:") {
		return errors.New("bindSecretRef must use env: or vault: scheme")
	}
	if cfg.UserAttr != "" && strings.ContainsAny(cfg.UserAttr, "\r\n\x00()=*\\") {
		return errors.New("invalid ldap userAttr")
	}
	return nil
}

// EscapeFilter encodes a user value according to RFC 4515 to prevent LDAP filter injection (CWE-90).
func EscapeFilter(val string) string {
	var b strings.Builder
	for i := 0; i < len(val); i++ {
		c := val[i]
		switch c {
		case '\\', '*', '(', ')', 0:
			_, _ = fmt.Fprintf(&b, "\\%02x", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// EscapeDN encodes a distinguished-name value per RFC 4514.
func EscapeDN(val string) string {
	var b strings.Builder
	for i := 0; i < len(val); i++ {
		c := val[i]
		switch c {
		case ',', '+', '"', '\\', '<', '>', ';', '=':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '#':
			if i == 0 {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		case ' ':
			if i == 0 || i == len(val)-1 {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		default:
			if c == 0 {
				b.WriteString(`\00`)
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

// BuildUserFilter creates a safe RFC 4515 search filter for uid/sAMAccountName lookup.
func BuildUserFilter(attr string, username string) string {
	if attr == "" {
		attr = "sAMAccountName"
	}
	return fmt.Sprintf("(&(%s=%s)(objectClass=person))", attr, EscapeFilter(username))
}

// ResolveRole maps Active Directory memberOf DNs to the highest-ranked SparkVE RBAC role.
func ResolveRole(memberOf []string, groupMap map[string]models.Role) models.Role {
	rank := map[models.Role]int{
		models.RoleAuditor:      1,
		models.RoleVMOperator:   2,
		models.RoleClusterAdmin: 3,
		models.RoleSuperAdmin:   4,
	}
	best := models.RoleAuditor
	for _, dn := range memberOf {
		if r, ok := groupMap[dn]; ok && rank[r] > rank[best] {
			best = r
		}
	}
	return best
}
