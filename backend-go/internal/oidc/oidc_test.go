package oidc

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

func TestPKCEAndIssuerValidation(t *testing.T) {
	p, err := GeneratePKCE()
	if err != nil || len(p.Verifier) < 32 || p.Method != "S256" {
		t.Fatalf("unexpected pkce: %v %+v", err, p)
	}
	if _, err := ValidateIssuerURL("https://idp.example.com/realms/sparkve"); err != nil {
		t.Fatalf("valid issuer rejected: %v", err)
	}
	if _, err := ValidateIssuerURL("http://idp.example.com"); err == nil {
		t.Fatal("expected http rejection")
	}
	if _, err := ValidateIssuerURL("https://127.0.0.1/realm"); err == nil {
		t.Fatal("expected loopback rejection")
	}
}

func TestVerifyES256IDTokenAndRoleMapping(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	xBytes := make([]byte, 32)
	yBytes := make([]byte, 32)
	key.X.FillBytes(xBytes)
	key.Y.FillBytes(yBytes)
	jwk := JWK{
		Kty: "EC",
		Crv: "P-256",
		X:   base64.RawURLEncoding.EncodeToString(xBytes),
		Y:   base64.RawURLEncoding.EncodeToString(yBytes),
	}
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	hdr, _ := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT"})
	pld, _ := json.Marshal(Claims{
		Issuer:    "https://idp.example.com",
		Subject:   "user-123",
		Audience:  "sparkve-ui",
		ExpiresAt: now.Add(5 * time.Minute).Unix(),
		Nonce:     "n-1",
		Groups:    []string{"ops", "vm-users"},
	})
	signing := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pld)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	tok := signing + "." + base64.RawURLEncoding.EncodeToString(sig)

	claims, err := VerifyIDToken(tok, jwk, "https://idp.example.com", "sparkve-ui", "n-1", now)
	if err != nil {
		t.Fatalf("VerifyIDToken failed: %v", err)
	}
	role := MapGroupsToRole(claims.Groups, map[string]models.Role{"ops": models.RoleClusterAdmin, "vm-users": models.RoleVMOperator})
	if role != models.RoleClusterAdmin {
		t.Fatalf("got role %s", role)
	}
	if _, err := VerifyIDToken(tok, jwk, "https://idp.example.com", "sparkve-ui", "wrong", now); err == nil {
		t.Fatal("expected nonce rejection")
	}
}
