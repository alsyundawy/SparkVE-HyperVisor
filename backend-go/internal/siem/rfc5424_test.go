package siem

import (
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

func TestFormatRFC5424AndRetention(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	line := FormatRFC5424("node1.example.test", models.AuditEvent{
		ID:        "aud-1",
		Timestamp: now,
		Actor:     "admin@sparkve.local",
		Role:      models.RoleSuperAdmin,
		Action:    "auth:login",
		Resource:  "session",
		Outcome:   "denied",
		Detail:    "bad\r\npassword",
	})
	if strings.ContainsAny(line, "\r\n") || !strings.Contains(line, "<164>1 ") || !strings.Contains(line, "sparkve@59999") {
		t.Fatalf("unexpected rfc5424 output: %q", line)
	}
	kept, pruned := ApplyRetention([]models.AuditEvent{
		{ID: "new", Timestamp: now.Add(-10 * 24 * time.Hour)},
		{ID: "old", Timestamp: now.Add(-400 * 24 * time.Hour)},
	}, now, 365)
	if len(kept) != 1 || pruned != 1 || kept[0].ID != "new" {
		t.Fatalf("unexpected retention result: kept=%d pruned=%d", len(kept), pruned)
	}
}
