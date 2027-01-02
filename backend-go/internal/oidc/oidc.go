// Package oidc implements OIDC PKCE helpers, issuer/discovery checks, and JWT verification using Go stdlib.
package oidc

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

// PKCEPair holds an RFC 7636 S256 verifier, challenge, state, and nonce bundle.
type PKCEPair struct {
	Verifier  string `json:"verifier"`
	Challenge string `json:"challenge"`
	Method    string `json:"method"`
	State     string `json:"state"`
	Nonce     string `json:"nonce"`
}

func randomURLToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// GeneratePKCE builds an S256 PKCE verifier/challenge plus CSRF state and OIDC nonce.
func GeneratePKCE() (PKCEPair, error) {
	verifier, err := randomURLToken(32)
	if err != nil {
		return PKCEPair{}, err
	}
	state, err := randomURLToken(24)
	if err != nil {
		return PKCEPair{}, err
	}
	nonce, err := randomURLToken(24)
	if err != nil {
		return PKCEPair{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	return PKCEPair{
		Verifier:  verifier,
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:]),
		Method:    "S256",
		State:     state,
		Nonce:     nonce,
	}, nil
}

// ValidateIssuerURL enforces HTTPS, forbids embedded userinfo, and rejects loopback/private literal IPs.
func ValidateIssuerURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("invalid issuer url")
	}
	if u.Scheme != "https" {
		return nil, errors.New("oidc issuer must use https")
	}
	if u.User != nil {
		return nil, errors.New("oidc issuer must not include userinfo")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("oidc issuer host not permitted")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return nil, errors.New("oidc issuer ip must be public")
		}
	}
	return u, nil
}

// JWK models the subset of RFC 7517 fields required for RS256 and ES256 signature verification.
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv,omitempty"`
	Kid string `json:"kid,omitempty"`
	Alg string `json:"alg,omitempty"`
	N   string `json:"n,omitempty"`
	E   string `json:"e,omitempty"`
	X   string `json:"x,omitempty"`
	Y   string `json:"y,omitempty"`
}

// Claims captures standard OIDC ID Token claims verified by VerifyIDToken.
type Claims struct {
	Issuer    string   `json:"iss"`
	Subject   string   `json:"sub"`
	Audience  any      `json:"aud"`
	ExpiresAt int64    `json:"exp"`
	NotBefore int64    `json:"nbf"`
	IssuedAt  int64    `json:"iat"`
	Nonce     string   `json:"nonce"`
	Email     string   `json:"email"`
	Groups    []string `json:"groups"`
}

func audienceMatches(aud any, expected string) bool {
	switch v := aud.(type) {
	case string:
		return subtle.ConstantTimeCompare([]byte(v), []byte(expected)) == 1
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && subtle.ConstantTimeCompare([]byte(s), []byte(expected)) == 1 {
				return true
			}
		}
	}
	return false
}

func parsePublicKey(jwk JWK) (crypto.PublicKey, error) {
	switch jwk.Kty {
	case "RSA":
		nb, err := base64.RawURLEncoding.DecodeString(jwk.N)
		if err != nil {
			return nil, errors.New("invalid rsa modulus")
		}
		eb, err := base64.RawURLEncoding.DecodeString(jwk.E)
		if err != nil || len(eb) == 0 || len(eb) > 4 {
			return nil, errors.New("invalid rsa exponent")
		}
		exp := 0
		for _, b := range eb {
			exp = (exp << 8) | int(b)
		}
		if exp < 3 {
			return nil, errors.New("weak rsa exponent")
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: exp}
		if pub.N.BitLen() < 2048 {
			return nil, errors.New("rsa key shorter than 2048 bits")
		}
		return pub, nil
	case "EC":
		if jwk.Crv != "P-256" {
			return nil, errors.New("unsupported ec curve")
		}
		xb, err := base64.RawURLEncoding.DecodeString(jwk.X)
		if err != nil {
			return nil, errors.New("invalid ec x coordinate")
		}
		yb, err := base64.RawURLEncoding.DecodeString(jwk.Y)
		if err != nil {
			return nil, errors.New("invalid ec y coordinate")
		}
		if len(xb) > 32 || len(yb) > 32 {
			return nil, errors.New("invalid ec coordinate length")
		}
		uncompressed := make([]byte, 65)
		uncompressed[0] = 0x04
		copy(uncompressed[1+(32-len(xb)):33], xb)
		copy(uncompressed[33+(32-len(yb)):65], yb)
		ecPub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), uncompressed)
		if err != nil {
			return nil, errors.New("ec point not on P-256")
		}
		return ecPub, nil
	default:
		return nil, errors.New("unsupported jwk key type")
	}
}

// VerifyIDToken validates RS256/ES256 signature and standard claims with bounded clock skew.
func VerifyIDToken(token string, jwk JWK, expectedIssuer string, expectedAudience string, expectedNonce string, now time.Time) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("malformed jwt")
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, errors.New("invalid jwt header encoding")
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerRaw, &hdr); err != nil {
		return Claims{}, errors.New("invalid jwt header json")
	}
	if hdr.Alg != "RS256" && hdr.Alg != "ES256" {
		return Claims{}, errors.New("unsupported jwt algorithm")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, errors.New("invalid jwt signature encoding")
	}
	pub, err := parsePublicKey(jwk)
	if err != nil {
		return Claims{}, err
	}
	signedInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signedInput))
	switch hdr.Alg {
	case "RS256":
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return Claims{}, errors.New("algorithm/key mismatch")
		}
		if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, digest[:], sig); err != nil {
			return Claims{}, errors.New("invalid rsa signature")
		}
	case "ES256":
		ecPub, ok := pub.(*ecdsa.PublicKey)
		if !ok || len(sig) != 64 {
			return Claims{}, errors.New("invalid ec signature format")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(ecPub, digest[:], r, s) {
			return Claims{}, errors.New("invalid ec signature")
		}
	}

	claimsRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, errors.New("invalid jwt payload encoding")
	}
	var c Claims
	if err := json.Unmarshal(claimsRaw, &c); err != nil {
		return Claims{}, errors.New("invalid jwt payload json")
	}
	const skew int64 = 60
	ts := now.UTC().Unix()
	if c.Issuer != expectedIssuer || !audienceMatches(c.Audience, expectedAudience) {
		return Claims{}, errors.New("issuer or audience mismatch")
	}
	if expectedNonce != "" && subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(expectedNonce)) != 1 {
		return Claims{}, errors.New("nonce mismatch")
	}
	if c.Subject == "" || c.ExpiresAt <= ts-skew || (c.NotBefore > 0 && c.NotBefore > ts+skew) {
		return Claims{}, errors.New("token expired, not yet valid, or missing subject")
	}
	return c, nil
}

// MapGroupsToRole resolves highest-privilege matching SparkVE role from IdP groups (default Auditor).
func MapGroupsToRole(groups []string, mapping map[string]models.Role) models.Role {
	rank := map[models.Role]int{
		models.RoleAuditor:      1,
		models.RoleVMOperator:   2,
		models.RoleClusterAdmin: 3,
		models.RoleSuperAdmin:   4,
	}
	best := models.RoleAuditor
	for _, g := range groups {
		if r, ok := mapping[g]; ok && rank[r] > rank[best] {
			best = r
		}
	}
	return best
}
