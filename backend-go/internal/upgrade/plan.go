// Package upgrade verifies Ed25519 signed package manifests and computes quorum-safe rolling drain plans.
package upgrade

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// Channel represents a signed package release channel.
type Channel string

const (
	// ChannelStable is the production Debian package channel.
	ChannelStable Channel = "stable"
	// ChannelCandidate is the pre-release validation channel.
	ChannelCandidate Channel = "candidate"
	// ChannelDev is the development nightly channel.
	ChannelDev Channel = "dev"
)

// Manifest describes a signed SparkVE upgrade artifact.
type Manifest struct {
	Version   string  `json:"version"`
	Channel   Channel `json:"channel"`
	SHA256    string  `json:"sha256"`
	Signature string  `json:"signature"`
}

// VerifyManifest validates channel, digest format, and Ed25519 signature over version|channel|sha256.
func VerifyManifest(m Manifest, pubKey ed25519.PublicKey) error {
	if len(pubKey) != ed25519.PublicKeySize {
		return errors.New("invalid ed25519 public key")
	}
	if m.Channel != ChannelStable && m.Channel != ChannelCandidate && m.Channel != ChannelDev {
		return errors.New("unsupported release channel")
	}
	if strings.TrimSpace(m.Version) == "" || len(m.SHA256) != 64 {
		return errors.New("invalid manifest version or sha256")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid manifest signature encoding")
	}
	msg := m.Version + "|" + string(m.Channel) + "|" + m.SHA256
	if !ed25519.Verify(pubKey, []byte(msg), sig) {
		return errors.New("manifest ed25519 signature verification failed")
	}
	return nil
}

// ClusterNode identifies a host participating in a rolling upgrade.
type ClusterNode struct {
	ID       string `json:"id"`
	IsLeader bool   `json:"isLeader"`
	Quorate  bool   `json:"quorate"`
}

// RollingPlan orders upgrades non-leader first and enforces maxUnavailable=1 quorum safety.
type RollingPlan struct {
	Allowed        bool     `json:"allowed"`
	MaxUnavailable int      `json:"maxUnavailable"`
	Order          []string `json:"order"`
	Reason         string   `json:"reason,omitempty"`
}

// BuildRollingPlan rejects degraded clusters and sequences non-leader nodes before the leader.
func BuildRollingPlan(nodes []ClusterNode) RollingPlan {
	if len(nodes) == 0 {
		return RollingPlan{Allowed: false, MaxUnavailable: 1, Reason: "no cluster nodes provided"}
	}
	quorate := 0
	for _, n := range nodes {
		if n.Quorate {
			quorate++
		}
	}
	if len(nodes) > 1 && quorate < (len(nodes)/2)+1 {
		return RollingPlan{Allowed: false, MaxUnavailable: 1, Reason: "cluster lacks majority quorum"}
	}
	if len(nodes) > 1 && quorate-1 < (len(nodes)/2)+1 {
		return RollingPlan{Allowed: false, MaxUnavailable: 1, Reason: "draining one node would lose majority quorum"}
	}
	cp := append([]ClusterNode(nil), nodes...)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].IsLeader != cp[j].IsLeader {
			return !cp[i].IsLeader
		}
		return cp[i].ID < cp[j].ID
	})
	order := make([]string, 0, len(cp))
	for _, n := range cp {
		order = append(order, n.ID)
	}
	return RollingPlan{
		Allowed:        true,
		MaxUnavailable: 1,
		Order:          order,
	}
}

// MarshalCanonical serializes a manifest deterministically for signing audits.
func MarshalCanonical(m Manifest) ([]byte, error) {
	return json.Marshal(m)
}
