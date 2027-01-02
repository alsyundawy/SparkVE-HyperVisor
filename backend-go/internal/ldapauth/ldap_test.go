package ldapauth

import (
	"testing"

	"github.com/sparkve/sparkved/internal/models"
)

func TestLDAPValidationAndEscaping(t *testing.T) {
	okCfg := Config{
		URL:           "ldaps://ad.example.com:636",
		BaseDN:        "dc=example,dc=com",
		BindSecretRef: "env:SPARKVE_LDAP_BIND_SECRET",
	}
	if err := ValidateConfig(okCfg); err != nil {
		t.Fatalf("valid ldaps rejected: %v", err)
	}
	badCfg := okCfg
	badCfg.URL = "ldap://ad.example.com:389"
	if err := ValidateConfig(badCfg); err == nil {
		t.Fatal("expected plaintext ldap rejection")
	}
	got := BuildUserFilter("uid", "admin)(|(uid=*")
	want := `(&(uid=admin\29\28|\28uid=\2a)(objectClass=person))`
	if got != want {
		t.Fatalf("filter mismatch: got %q want %q", got, want)
	}
	if esc := EscapeDN(" Doe, John "); esc != `\ Doe\, John\ ` {
		t.Fatalf("unexpected DN escape: %q", esc)
	}
	if role := ResolveRole([]string{"cn=admins,dc=example,dc=com"}, map[string]models.Role{"cn=admins,dc=example,dc=com": models.RoleSuperAdmin}); role != models.RoleSuperAdmin {
		t.Fatalf("unexpected role: %s", role)
	}
}
