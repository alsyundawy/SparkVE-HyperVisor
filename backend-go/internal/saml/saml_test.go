package saml

import (
	"strings"
	"testing"
	"time"
)

func TestBuildAndValidateSAML(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	reqID, raw, err := BuildAuthnRequest("https://sparkve.example.com", "https://sparkve.example.com/acs", "https://idp.example.com/sso", now)
	if err != nil || !strings.Contains(raw, reqID) {
		t.Fatalf("BuildAuthnRequest failed: %v", err)
	}
	resp := `<Response InResponseTo="` + reqID + `"><Assertion><Issuer>https://idp.example.com</Issuer><Subject><NameID>alice@example.com</NameID></Subject><Conditions NotBefore="2027-01-01T11:55:00Z" NotOnOrAfter="2027-01-01T12:10:00Z"><AudienceRestriction><Audience>https://sparkve.example.com</Audience></AudienceRestriction></Conditions></Assertion></Response>`
	sum, err := ParseAndValidateResponse([]byte(resp), "https://idp.example.com", "https://sparkve.example.com", reqID, now)
	if err != nil || sum.NameID != "alice@example.com" {
		t.Fatalf("ParseAndValidateResponse failed: %v %+v", err, sum)
	}
	xxe := `<!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]>` + resp
	if _, err := ParseAndValidateResponse([]byte(xxe), "https://idp.example.com", "https://sparkve.example.com", reqID, now); err == nil {
		t.Fatal("expected XXE rejection")
	}
}
