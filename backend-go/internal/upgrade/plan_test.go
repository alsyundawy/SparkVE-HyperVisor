package upgrade

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func TestVerifyManifestAndRollingPlan(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 64)
	sig := ed25519.Sign(priv, []byte("0.4.0|stable|"+sha))
	m := Manifest{
		Version:   "0.4.0",
		Channel:   ChannelStable,
		SHA256:    sha,
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	if err := VerifyManifest(m, pub); err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	m.Version = "0.4.1"
	if err := VerifyManifest(m, pub); err == nil {
		t.Fatal("expected tampered manifest rejection")
	}
	plan := BuildRollingPlan([]ClusterNode{
		{ID: "node1", IsLeader: true, Quorate: true},
		{ID: "node3", IsLeader: false, Quorate: true},
		{ID: "node2", IsLeader: false, Quorate: true},
	})
	if !plan.Allowed || len(plan.Order) != 3 || plan.Order[2] != "node1" {
		t.Fatalf("expected leader last: %+v", plan)
	}
	degraded := BuildRollingPlan([]ClusterNode{
		{ID: "node1", IsLeader: true, Quorate: true},
		{ID: "node2", IsLeader: false, Quorate: true},
		{ID: "node3", IsLeader: false, Quorate: false},
	})
	if degraded.Allowed {
		t.Fatal("expected degraded drain block")
	}
}
