// Package saml builds SAML 2.0 AuthnRequests and parses assertions with strict XXE protection.
package saml

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"strings"
	"time"
)

// AuthnRequest represents a minimal SAML 2.0 Web Browser SSO AuthnRequest.
type AuthnRequest struct {
	XMLName                     xml.Name `xml:"urn:oasis:names:tc:SAML:2.0:protocol AuthnRequest"`
	ID                          string   `xml:"ID,attr"`
	Version                     string   `xml:"Version,attr"`
	IssueInstant                string   `xml:"IssueInstant,attr"`
	AssertionConsumerServiceURL string   `xml:"AssertionConsumerServiceURL,attr"`
	Destination                 string   `xml:"Destination,attr"`
	Issuer                      string   `xml:"urn:oasis:names:tc:SAML:2.0:assertion Issuer"`
}

// BuildAuthnRequest marshals a safe XML AuthnRequest without string template injection.
func BuildAuthnRequest(issuer string, acsURL string, destination string, now time.Time) (string, string, error) {
	if strings.TrimSpace(issuer) == "" || !strings.HasPrefix(acsURL, "https://") || !strings.HasPrefix(destination, "https://") {
		return "", "", errors.New("issuer and https acs/destination urls required")
	}
	rawID := make([]byte, 16)
	if _, err := rand.Read(rawID); err != nil {
		return "", "", err
	}
	id := "id-" + hex.EncodeToString(rawID)
	req := AuthnRequest{
		ID:                          id,
		Version:                     "2.0",
		IssueInstant:                now.UTC().Format(time.RFC3339),
		AssertionConsumerServiceURL: acsURL,
		Destination:                 destination,
		Issuer:                      issuer,
	}
	out, err := xml.Marshal(req)
	if err != nil {
		return "", "", err
	}
	return id, xml.Header + string(out), nil
}

// AssertionSummary contains validated core attributes from a SAML 2.0 response.
type AssertionSummary struct {
	Issuer       string
	NameID       string
	Audience     string
	InResponseTo string
	NotBefore    time.Time
	NotOnOrAfter time.Time
}

// ParseAndValidateResponse rejects DTD/ENTITY (XXE CWE-611) and checks issuer, audience, InResponseTo, and time bounds.
func ParseAndValidateResponse(rawXML []byte, expectedIssuer string, expectedAudience string, expectedRequestID string, now time.Time) (AssertionSummary, error) {
	if len(rawXML) == 0 || len(rawXML) > 256*1024 {
		return AssertionSummary{}, errors.New("invalid saml xml payload size")
	}
	upper := strings.ToUpper(string(rawXML))
	if strings.Contains(upper, "<!DOCTYPE") || strings.Contains(upper, "<!ENTITY") {
		return AssertionSummary{}, errors.New("xml entity/doctype declarations are forbidden")
	}
	var env struct {
		InResponseTo string `xml:"InResponseTo,attr"`
		Assertion    struct {
			Issuer  string `xml:"Issuer"`
			Subject struct {
				NameID string `xml:"NameID"`
			} `xml:"Subject"`
			Conditions struct {
				NotBefore           string `xml:"NotBefore,attr"`
				NotOnOrAfter        string `xml:"NotOnOrAfter,attr"`
				AudienceRestriction struct {
					Audience string `xml:"Audience"`
				} `xml:"AudienceRestriction"`
			} `xml:"Conditions"`
		} `xml:"Assertion"`
	}
	if err := xml.Unmarshal(rawXML, &env); err != nil {
		return AssertionSummary{}, errors.New("malformed saml xml")
	}
	a := env.Assertion
	nb, err := time.Parse(time.RFC3339, a.Conditions.NotBefore)
	if err != nil {
		return AssertionSummary{}, errors.New("invalid saml NotBefore")
	}
	noa, err := time.Parse(time.RFC3339, a.Conditions.NotOnOrAfter)
	if err != nil {
		return AssertionSummary{}, errors.New("invalid saml NotOnOrAfter")
	}
	ts := now.UTC()
	if a.Issuer != expectedIssuer || a.Conditions.AudienceRestriction.Audience != expectedAudience {
		return AssertionSummary{}, errors.New("saml issuer or audience mismatch")
	}
	if expectedRequestID != "" && env.InResponseTo != expectedRequestID {
		return AssertionSummary{}, errors.New("saml InResponseTo mismatch")
	}
	if ts.Before(nb.Add(-60*time.Second)) || !ts.Before(noa.Add(60*time.Second)) {
		return AssertionSummary{}, errors.New("saml assertion outside validity window")
	}
	if strings.TrimSpace(a.Subject.NameID) == "" {
		return AssertionSummary{}, errors.New("saml NameID missing")
	}
	return AssertionSummary{
		Issuer:       a.Issuer,
		NameID:       a.Subject.NameID,
		Audience:     a.Conditions.AudienceRestriction.Audience,
		InResponseTo: env.InResponseTo,
		NotBefore:    nb,
		NotOnOrAfter: noa,
	}, nil
}
