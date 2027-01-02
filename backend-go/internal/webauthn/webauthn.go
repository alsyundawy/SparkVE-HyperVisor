// Package webauthn provides bare-domain RP ID validation, HTTPS origin matching,
// ceremony challenge lifecycle validation, credential record models, and a
// provider adapter boundary ready for github.com/go-webauthn/webauthn without
// adding external dependencies to go.mod.
package webauthn

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultChallengeBytes is the default entropy size for generated challenges.
	DefaultChallengeBytes = 32
	// MinChallengeBytes is the minimum acceptable decoded challenge length (128 bits).
	MinChallengeBytes = 16
	// MaxChallengeBytes is the maximum acceptable decoded challenge length.
	MaxChallengeBytes = 128
	// DefaultCeremonyTimeout is the default lifetime for a WebAuthn ceremony challenge.
	DefaultCeremonyTimeout = 5 * time.Minute
	// MaxCeremonyTimeout caps ceremony challenge lifetime to limit replay windows.
	MaxCeremonyTimeout = 15 * time.Minute
	// MaxRPIDLength is the maximum RFC 1035 / RFC 1123 hostname length in bytes.
	MaxRPIDLength = 253
	// MaxUserHandleBytes matches the WebAuthn Level 2 user.id upper bound.
	MaxUserHandleBytes = 64
)

// CeremonyKind identifies whether a challenge belongs to registration or authentication.
type CeremonyKind string

const (
	// CeremonyRegistration represents a credential creation ceremony.
	CeremonyRegistration CeremonyKind = "registration"
	// CeremonyAuthentication represents a credential assertion ceremony.
	CeremonyAuthentication CeremonyKind = "authentication"
)

// COSE algorithm identifiers commonly supported by WebAuthn authenticators.
const (
	COSEAlgES256 = -7
	COSEAlgEdDSA = -8
	COSEAlgRS256 = -257
)

var (
	// ErrInvalidRPID is returned when an RP ID is not a bare DNS domain string.
	ErrInvalidRPID = errors.New("webauthn: invalid relying party ID")
	// ErrInvalidOrigin is returned when an origin fails URL/scheme/host validation.
	ErrInvalidOrigin = errors.New("webauthn: invalid origin")
	// ErrOriginRPIDMismatch is returned when a valid origin does not belong to the RP ID.
	ErrOriginRPIDMismatch = errors.New("webauthn: origin does not match relying party ID")
	// ErrInvalidChallenge is returned when a ceremony challenge is malformed or weak.
	ErrInvalidChallenge = errors.New("webauthn: invalid challenge")
	// ErrChallengeExpired is returned when a ceremony challenge is past its expiration time.
	ErrChallengeExpired = errors.New("webauthn: challenge expired")
	// ErrChallengeMismatch is returned when the presented challenge does not match expected bytes.
	ErrChallengeMismatch = errors.New("webauthn: challenge mismatch")
	// ErrInvalidUser is returned when a WebAuthn user entity fails validation.
	ErrInvalidUser = errors.New("webauthn: invalid user entity")
	// ErrSignCountRegression is returned when an authenticator counter does not strictly advance.
	ErrSignCountRegression = errors.New("webauthn: authenticator sign count regression detected")
	// ErrAdapterNotConfigured is returned when no cryptographic WebAuthn verifier is wired.
	ErrAdapterNotConfigured = errors.New("webauthn: verification adapter is not configured")
)

// RelyingPartyConfig defines the WebAuthn Relying Party identity and allowed origins.
type RelyingPartyConfig struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	Origins     []string `json:"origins"`
}

// Validate checks that the RP ID is a bare DNS domain and every origin matches it.
func (c RelyingPartyConfig) Validate() error {
	if err := ValidateRPID(c.ID); err != nil {
		return err
	}
	if strings.TrimSpace(c.DisplayName) == "" {
		return fmt.Errorf("%w: displayName must not be empty", ErrInvalidRPID)
	}
	if len(c.Origins) == 0 {
		return fmt.Errorf("%w: at least one origin is required", ErrInvalidOrigin)
	}
	for _, origin := range c.Origins {
		if err := ValidateOriginMatchesRPID(origin, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// CredentialRecord stores the server-side public metadata for a registered passkey.
type CredentialRecord struct {
	ID             string    `json:"id"`
	UserID         string    `json:"userId"`
	PublicKeyCOSE  []byte    `json:"publicKeyCose,omitempty"`
	SignCount      uint32    `json:"signCount"`
	AAGUID         string    `json:"aaguid,omitempty"`
	Transports     []string  `json:"transports,omitempty"`
	BackupEligible bool      `json:"backupEligible"`
	BackupState    bool      `json:"backupState"`
	Label          string    `json:"label,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	LastUsedAt     time.Time `json:"lastUsedAt,omitempty"`
	Revoked        bool      `json:"revoked,omitempty"`
}

// ChallengeRecord captures a single-use server-issued WebAuthn ceremony challenge.
type ChallengeRecord struct {
	Challenge string       `json:"challenge"`
	Kind      CeremonyKind `json:"kind"`
	UserID    string       `json:"userId"`
	RPID      string       `json:"rpid"`
	CreatedAt time.Time    `json:"createdAt"`
	ExpiresAt time.Time    `json:"expiresAt"`
}

// PublicKeyCredentialRP represents the relying party object in WebAuthn options.
type PublicKeyCredentialRP struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PublicKeyCredentialUserEntity represents the user object in registration options.
type PublicKeyCredentialUserEntity struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

// PubKeyCredParam specifies an allowed credential type and COSE algorithm.
type PubKeyCredParam struct {
	Type string `json:"type"`
	Alg  int    `json:"alg"`
}

// PublicKeyCredentialDescriptor identifies an existing or allowed credential.
type PublicKeyCredentialDescriptor struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Transports []string `json:"transports,omitempty"`
}

// AuthenticatorSelection constrains authenticator attachment and verification behavior.
type AuthenticatorSelection struct {
	AuthenticatorAttachment string `json:"authenticatorAttachment,omitempty"`
	ResidentKey             string `json:"residentKey,omitempty"`
	UserVerification        string `json:"userVerification,omitempty"`
}

// RegistrationOptions mirrors WebAuthn PublicKeyCredentialCreationOptions for JSON delivery.
type RegistrationOptions struct {
	Challenge              string                          `json:"challenge"`
	RP                     PublicKeyCredentialRP           `json:"rp"`
	User                   PublicKeyCredentialUserEntity   `json:"user"`
	PubKeyCredParams       []PubKeyCredParam               `json:"pubKeyCredParams"`
	TimeoutMs              int64                           `json:"timeout"`
	ExcludeCredentials     []PublicKeyCredentialDescriptor `json:"excludeCredentials,omitempty"`
	AuthenticatorSelection AuthenticatorSelection          `json:"authenticatorSelection"`
	Attestation            string                          `json:"attestation"`
}

// AuthenticationOptions mirrors WebAuthn PublicKeyCredentialRequestOptions for JSON delivery.
type AuthenticationOptions struct {
	Challenge        string                          `json:"challenge"`
	RPID             string                          `json:"rpId"`
	TimeoutMs        int64                           `json:"timeout"`
	AllowCredentials []PublicKeyCredentialDescriptor `json:"allowCredentials,omitempty"`
	UserVerification string                          `json:"userVerification"`
}

// Provider defines the adapter boundary for a real cryptographic WebAuthn verifier
// such as github.com/go-webauthn/webauthn.
type Provider interface {
	BeginRegistration(ctx context.Context, user PublicKeyCredentialUserEntity, existing []CredentialRecord) (RegistrationOptions, ChallengeRecord, error)
	FinishRegistration(ctx context.Context, challenge ChallengeRecord, origin string, responseJSON []byte) (CredentialRecord, error)
	BeginAuthentication(ctx context.Context, userID string, allowed []CredentialRecord) (AuthenticationOptions, ChallengeRecord, error)
	FinishAuthentication(ctx context.Context, challenge ChallengeRecord, origin string, responseJSON []byte, stored CredentialRecord) (uint32, error)
}

// UnconfiguredProvider is a fail-closed Provider placeholder used until a real
// cryptographic WebAuthn implementation is wired in go.mod.
type UnconfiguredProvider struct{}

// BeginRegistration returns ErrAdapterNotConfigured.
func (UnconfiguredProvider) BeginRegistration(_ context.Context, _ PublicKeyCredentialUserEntity, _ []CredentialRecord) (RegistrationOptions, ChallengeRecord, error) {
	return RegistrationOptions{}, ChallengeRecord{}, ErrAdapterNotConfigured
}

// FinishRegistration returns ErrAdapterNotConfigured.
func (UnconfiguredProvider) FinishRegistration(_ context.Context, _ ChallengeRecord, _ string, _ []byte) (CredentialRecord, error) {
	return CredentialRecord{}, ErrAdapterNotConfigured
}

// BeginAuthentication returns ErrAdapterNotConfigured.
func (UnconfiguredProvider) BeginAuthentication(_ context.Context, _ string, _ []CredentialRecord) (AuthenticationOptions, ChallengeRecord, error) {
	return AuthenticationOptions{}, ChallengeRecord{}, ErrAdapterNotConfigured
}

// FinishAuthentication returns ErrAdapterNotConfigured.
func (UnconfiguredProvider) FinishAuthentication(_ context.Context, _ ChallengeRecord, _ string, _ []byte, _ CredentialRecord) (uint32, error) {
	return 0, ErrAdapterNotConfigured
}

// ValidateRPID enforces that rpid is a bare ASCII DNS domain name with no scheme,
// port, path, query, fragment, userinfo, wildcard, trailing/leading dot, whitespace,
// or IP address literal (including decimal/hex/octal IPv4 encodings).
func ValidateRPID(rpid string) error {
	if rpid == "" || rpid != strings.TrimSpace(rpid) {
		return fmt.Errorf("%w: must not be empty or contain surrounding whitespace", ErrInvalidRPID)
	}
	if len(rpid) > MaxRPIDLength {
		return fmt.Errorf("%w: exceeds %d characters", ErrInvalidRPID, MaxRPIDLength)
	}
	if strings.Contains(rpid, "://") || strings.ContainsAny(rpid, "/\\:?#@*%[]") {
		return fmt.Errorf("%w: must be a bare domain without scheme, port, path, wildcard, or URI delimiters", ErrInvalidRPID)
	}
	if strings.HasPrefix(rpid, ".") || strings.HasSuffix(rpid, ".") {
		return fmt.Errorf("%w: must not start or end with a dot", ErrInvalidRPID)
	}
	if net.ParseIP(rpid) != nil {
		return fmt.Errorf("%w: IP literals are not permitted", ErrInvalidRPID)
	}
	if _, err := netip.ParseAddr(rpid); err == nil {
		return fmt.Errorf("%w: IP literals are not permitted", ErrInvalidRPID)
	}

	labels := strings.Split(rpid, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return fmt.Errorf("%w: invalid DNS label length", ErrInvalidRPID)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("%w: DNS labels must not start or end with a hyphen", ErrInvalidRPID)
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' {
				continue
			}
			return fmt.Errorf("%w: invalid character in DNS label", ErrInvalidRPID)
		}
	}

	// Reject numeric-only or hex-prefixed final labels (e.g. "127.1", "2130706433", "0x7f000001").
	last := strings.ToLower(labels[len(labels)-1])
	if isAllDigits(last) || isHexLabel(last) {
		return fmt.Errorf("%w: numeric IP literal encodings are not permitted", ErrInvalidRPID)
	}
	return nil
}

// ValidateOriginMatchesRPID verifies that origin is a canonical HTTP(S) origin
// matching rpid or a valid subdomain of rpid. HTTPS is mandatory for every origin
// except bare localhost (for example "http://localhost:5173").
func ValidateOriginMatchesRPID(origin, rpid string) error {
	if err := ValidateRPID(rpid); err != nil {
		return err
	}
	if origin == "" || origin != strings.TrimSpace(origin) {
		return fmt.Errorf("%w: origin must not be empty or contain surrounding whitespace", ErrInvalidOrigin)
	}
	for i := 0; i < len(origin); i++ {
		if origin[i] <= 0x20 || origin[i] == 0x7f || origin[i] == '\\' {
			return fmt.Errorf("%w: origin contains disallowed characters", ErrInvalidOrigin)
		}
	}
	u, err := url.Parse(origin)
	if err != nil {
		return fmt.Errorf("%w: malformed URL", ErrInvalidOrigin)
	}
	if u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		strings.HasSuffix(origin, "?") || strings.HasSuffix(origin, "#") {
		return fmt.Errorf("%w: origin must contain only scheme, host, and optional port", ErrInvalidOrigin)
	}
	if u.Host == "" || strings.HasSuffix(u.Host, ":") {
		return fmt.Errorf("%w: missing or incomplete host/port", ErrInvalidOrigin)
	}
	if portStr := u.Port(); portStr != "" {
		port, pErr := strconv.Atoi(portStr)
		if pErr != nil || port < 1 || port > 65535 {
			return fmt.Errorf("%w: port out of range", ErrInvalidOrigin)
		}
	}

	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	rp := strings.ToLower(rpid)

	if err := ValidateRPID(host); err != nil {
		return fmt.Errorf("%w: origin host must be a bare DNS domain", ErrInvalidOrigin)
	}

	switch scheme {
	case "https":
		// Permitted for any valid bare DNS RP ID.
	case "http":
		if host != "localhost" || rp != "localhost" {
			return fmt.Errorf("%w: HTTPS is required except for localhost", ErrInvalidOrigin)
		}
	default:
		return fmt.Errorf("%w: scheme must be https (or http for localhost)", ErrInvalidOrigin)
	}

	if host != rp && !strings.HasSuffix(host, "."+rp) {
		return fmt.Errorf("%w: origin host %q is outside RP ID %q", ErrOriginRPIDMismatch, host, rp)
	}
	return nil
}

// NewChallenge mints a cryptographically random base64url ceremony challenge bound
// to kind, userID, and rpid with a bounded expiration window.
func NewChallenge(kind CeremonyKind, userID, rpid string, now time.Time, ttl time.Duration) (ChallengeRecord, error) {
	if kind != CeremonyRegistration && kind != CeremonyAuthentication {
		return ChallengeRecord{}, fmt.Errorf("%w: unsupported ceremony kind", ErrInvalidChallenge)
	}
	cleanUser := strings.TrimSpace(userID)
	if cleanUser == "" {
		return ChallengeRecord{}, fmt.Errorf("%w: userId must not be empty", ErrInvalidUser)
	}
	if err := ValidateRPID(rpid); err != nil {
		return ChallengeRecord{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if ttl <= 0 {
		ttl = DefaultCeremonyTimeout
	}
	if ttl > MaxCeremonyTimeout {
		ttl = MaxCeremonyTimeout
	}

	buf := make([]byte, DefaultChallengeBytes)
	if _, err := rand.Read(buf); err != nil {
		return ChallengeRecord{}, fmt.Errorf("webauthn: generate challenge: %w", err)
	}
	return ChallengeRecord{
		Challenge: base64.RawURLEncoding.EncodeToString(buf),
		Kind:      kind,
		UserID:    cleanUser,
		RPID:      strings.ToLower(rpid),
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}, nil
}

// ValidateChallenge verifies challenge format, expiry, origin/RP ID binding, and
// constant-time byte equality between expected and presented base64url challenges.
func ValidateChallenge(expected ChallengeRecord, presentedChallenge, expectedOrigin string, now time.Time) error {
	if expected.Kind != CeremonyRegistration && expected.Kind != CeremonyAuthentication {
		return fmt.Errorf("%w: unsupported ceremony kind", ErrInvalidChallenge)
	}
	if err := ValidateOriginMatchesRPID(expectedOrigin, expected.RPID); err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if expected.ExpiresAt.IsZero() || !now.Before(expected.ExpiresAt) {
		return ErrChallengeExpired
	}
	wantBytes, err := decodeChallengeBytes(expected.Challenge)
	if err != nil {
		return err
	}
	gotBytes, err := decodeChallengeBytes(presentedChallenge)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(wantBytes, gotBytes) != 1 {
		return ErrChallengeMismatch
	}
	return nil
}

// BuildRegistrationOptions constructs validated WebAuthn creation options ready
// to be returned to a browser or adapted into go-webauthn/webauthn.
func BuildRegistrationOptions(cfg RelyingPartyConfig, user PublicKeyCredentialUserEntity, challenge ChallengeRecord, excludeIDs []string) (RegistrationOptions, error) {
	if err := cfg.Validate(); err != nil {
		return RegistrationOptions{}, err
	}
	if strings.TrimSpace(user.ID) == "" || len(user.ID) > MaxUserHandleBytes {
		return RegistrationOptions{}, fmt.Errorf("%w: id must be 1..%d bytes", ErrInvalidUser, MaxUserHandleBytes)
	}
	if strings.TrimSpace(user.Name) == "" {
		return RegistrationOptions{}, fmt.Errorf("%w: name must not be empty", ErrInvalidUser)
	}
	displayName := strings.TrimSpace(user.DisplayName)
	if displayName == "" {
		displayName = strings.TrimSpace(user.Name)
	}
	if challenge.Kind != CeremonyRegistration {
		return RegistrationOptions{}, fmt.Errorf("%w: expected registration challenge", ErrInvalidChallenge)
	}
	if !strings.EqualFold(challenge.RPID, cfg.ID) {
		return RegistrationOptions{}, fmt.Errorf("%w: challenge RP ID mismatch", ErrOriginRPIDMismatch)
	}
	if _, err := decodeChallengeBytes(challenge.Challenge); err != nil {
		return RegistrationOptions{}, err
	}
	timeoutMs := DefaultCeremonyTimeout.Milliseconds()
	if !challenge.CreatedAt.IsZero() && challenge.ExpiresAt.After(challenge.CreatedAt) {
		timeoutMs = challenge.ExpiresAt.Sub(challenge.CreatedAt).Milliseconds()
	}

	var excluded []PublicKeyCredentialDescriptor
	if len(excludeIDs) > 0 {
		excluded = make([]PublicKeyCredentialDescriptor, 0, len(excludeIDs))
		for _, id := range excludeIDs {
			cleanID := strings.TrimSpace(id)
			if cleanID == "" {
				return RegistrationOptions{}, fmt.Errorf("%w: empty exclude credential ID", ErrInvalidChallenge)
			}
			if _, err := base64.RawURLEncoding.Strict().DecodeString(cleanID); err != nil {
				return RegistrationOptions{}, fmt.Errorf("%w: invalid exclude credential ID encoding", ErrInvalidChallenge)
			}
			excluded = append(excluded, PublicKeyCredentialDescriptor{
				Type: "public-key",
				ID:   cleanID,
			})
		}
	}

	return RegistrationOptions{
		Challenge: challenge.Challenge,
		RP: PublicKeyCredentialRP{
			ID:   strings.ToLower(cfg.ID),
			Name: strings.TrimSpace(cfg.DisplayName),
		},
		User: PublicKeyCredentialUserEntity{
			ID:          user.ID,
			Name:        strings.TrimSpace(user.Name),
			DisplayName: displayName,
		},
		PubKeyCredParams: []PubKeyCredParam{
			{Type: "public-key", Alg: COSEAlgES256},
			{Type: "public-key", Alg: COSEAlgEdDSA},
			{Type: "public-key", Alg: COSEAlgRS256},
		},
		TimeoutMs:          timeoutMs,
		ExcludeCredentials: excluded,
		AuthenticatorSelection: AuthenticatorSelection{
			ResidentKey:      "preferred",
			UserVerification: "preferred",
		},
		Attestation: "none",
	}, nil
}

// CheckSignCount flags potential credential cloning when an authenticator that
// tracks counters fails to strictly advance its signature counter.
func CheckSignCount(stored, presented uint32) error {
	if (stored > 0 || presented > 0) && presented <= stored {
		return fmt.Errorf("%w: stored=%d presented=%d", ErrSignCountRegression, stored, presented)
	}
	return nil
}

func decodeChallengeBytes(raw string) ([]byte, error) {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return nil, fmt.Errorf("%w: empty or padded challenge", ErrInvalidChallenge)
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid base64url encoding", ErrInvalidChallenge)
	}
	if len(decoded) < MinChallengeBytes || len(decoded) > MaxChallengeBytes {
		return nil, fmt.Errorf("%w: decoded length must be %d..%d bytes", ErrInvalidChallenge, MinChallengeBytes, MaxChallengeBytes)
	}
	return decoded, nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isHexLabel(s string) bool {
	if len(s) < 3 || !strings.HasPrefix(s, "0x") {
		return false
	}
	for i := 2; i < len(s); i++ {
		ch := s[i]
		if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') {
			continue
		}
		return false
	}
	return true
}
