// Package siem formats RFC 5424 structured syslog audit records and evaluates GDPR retention windows (HOSTSEC-02).
package siem

import (
	"fmt"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

func sanitizeSDValue(s string) string {
	r := strings.NewReplacer("\r", " ", "\n", " ", `\`, `\\`, `"`, `\"`, `]`, `\]`)
	return r.Replace(strings.TrimSpace(s))
}

// FormatRFC5424 serializes an AuditEvent into an anti-CRLF RFC 5424 syslog frame (facility local4 / severity info or warning).
func FormatRFC5424(hostname string, evt models.AuditEvent) string {
	sev := 6 // informational
	if evt.Outcome == "denied" || evt.Outcome == "warning" {
		sev = 4 // warning
	}
	pri := 20*8 + sev // local4 (20)
	h := sanitizeSDValue(hostname)
	if h == "" {
		h = "-"
	}
	ts := evt.Timestamp.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	msgID := sanitizeSDValue(evt.Action)
	if msgID == "" {
		msgID = "audit"
	}
	return fmt.Sprintf(
		"<%d>1 %s %s sparkved - %s [sparkve@59999 id=\"%s\" actor=\"%s\" role=\"%s\" outcome=\"%s\" resource=\"%s\"] %s",
		pri,
		ts.Format(time.RFC3339),
		strings.ReplaceAll(h, " ", "-"),
		strings.ReplaceAll(msgID, " ", "_"),
		sanitizeSDValue(evt.ID),
		sanitizeSDValue(evt.Actor),
		sanitizeSDValue(string(evt.Role)),
		sanitizeSDValue(evt.Outcome),
		sanitizeSDValue(evt.Resource),
		sanitizeSDValue(evt.Detail),
	)
}

// ApplyRetention returns audit entries falling within maxAgeDays from now (GDPR storage limitation).
func ApplyRetention(entries []models.AuditEvent, now time.Time, maxAgeDays int) (kept []models.AuditEvent, pruned int) {
	if maxAgeDays <= 0 {
		return entries, 0
	}
	cutoff := now.UTC().Add(-time.Duration(maxAgeDays) * 24 * time.Hour)
	kept = make([]models.AuditEvent, 0, len(entries))
	for _, e := range entries {
		if e.Timestamp.IsZero() || !e.Timestamp.Before(cutoff) {
			kept = append(kept, e)
		} else {
			pruned++
		}
	}
	return kept, pruned
}
