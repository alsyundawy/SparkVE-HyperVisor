package alerts

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestStepAntiFlapHysteresisAndCooldown(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rec := AlarmRecord{DedupKey: BuildDedupKey("cpu-high", "docker", "node-1", "api")}

	// 1st and 2nd breaches do not fire (RaiseSamples=3).
	r1 := StepAntiFlapAlarm(rec, true, AlarmStepOptions{RaiseSamples: 3, ClearSamples: 2, Now: t0})
	if r1.Record.State != StateOK || r1.ShouldNotify {
		t.Fatalf("sample 1 should remain OK without notify, got %+v", r1)
	}
	r2 := StepAntiFlapAlarm(r1.Record, true, AlarmStepOptions{RaiseSamples: 3, ClearSamples: 2, Now: t0.Add(time.Minute)})
	if r2.Record.State != StateOK || r2.ShouldNotify {
		t.Fatalf("sample 2 should remain OK without notify, got %+v", r2)
	}

	// 3rd breach fires and notifies.
	r3 := StepAntiFlapAlarm(r2.Record, true, AlarmStepOptions{RaiseSamples: 3, ClearSamples: 2, Now: t0.Add(2 * time.Minute)})
	if r3.Record.State != StateFiring || !r3.ShouldNotify || r3.Action != "fire" {
		t.Fatalf("sample 3 should fire and notify, got %+v", r3)
	}

	// Continued breach is deduplicated (no duplicate notification).
	r4 := StepAntiFlapAlarm(r3.Record, true, AlarmStepOptions{RaiseSamples: 3, ClearSamples: 2, Now: t0.Add(3 * time.Minute)})
	if r4.Record.State != StateFiring || r4.ShouldNotify || r4.Action != "none" {
		t.Fatalf("sample 4 should stay firing without notify, got %+v", r4)
	}

	// Single OK sample does not clear (ClearSamples=2).
	r5 := StepAntiFlapAlarm(r4.Record, false, AlarmStepOptions{RaiseSamples: 3, ClearSamples: 2, Now: t0.Add(4 * time.Minute)})
	if r5.Record.State != StateFiring || r5.ShouldNotify {
		t.Fatalf("sample 5 should stay firing during hysteresis clear, got %+v", r5)
	}

	// Second OK sample resolves and notifies.
	r6 := StepAntiFlapAlarm(r5.Record, false, AlarmStepOptions{RaiseSamples: 3, ClearSamples: 2, Now: t0.Add(5 * time.Minute)})
	if r6.Record.State != StateOK || !r6.ShouldNotify || r6.Action != "resolve" {
		t.Fatalf("sample 6 should resolve and notify, got %+v", r6)
	}

	// Rapid re-fire inside default 15m cooldown is suppressed.
	r7 := StepAntiFlapAlarm(r6.Record, true, AlarmStepOptions{RaiseSamples: 1, ClearSamples: 2, Now: t0.Add(10 * time.Minute)})
	if r7.Record.State != StateFiring || r7.ShouldNotify || r7.Action != "suppressed_cooldown" {
		t.Fatalf("re-fire inside cooldown should suppress notify, got %+v", r7)
	}

	// Resolve then re-fire after 15m cooldown notifies again.
	r8 := StepAntiFlapAlarm(r7.Record, false, AlarmStepOptions{RaiseSamples: 1, ClearSamples: 1, Now: t0.Add(12 * time.Minute)})
	r9 := StepAntiFlapAlarm(r8.Record, true, AlarmStepOptions{RaiseSamples: 1, ClearSamples: 1, Now: t0.Add(20 * time.Minute)})
	if r9.Record.State != StateFiring || !r9.ShouldNotify || r9.Action != "fire" {
		t.Fatalf("re-fire after cooldown should notify, got %+v", r9)
	}
}

func TestMaintenanceSilenceAndEngineDispatch(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	var sent []Notification
	notifier := funcNotifier(func(_ context.Context, n Notification) error {
		sent = append(sent, n)
		return nil
	})
	eng := NewEngine(notifier)
	if err := eng.AddSilence(SilenceWindow{
		ID:       "maint-1",
		Matcher:  "disk-full|docker|node-1|*",
		Reason:   "planned maintenance",
		StartsAt: t0,
		EndsAt:   t0.Add(30 * time.Minute),
	}); err != nil {
		t.Fatalf("AddSilence error = %v", err)
	}

	rule := Rule{
		ID:           "disk-full",
		Domain:       "docker",
		Metric:       "docker_disk_pct",
		Comparator:   CmpGTE,
		Threshold:    90,
		Severity:     "critical",
		RaiseSamples: 1,
		ClearSamples: 1,
	}
	res, err := eng.ProcessRule(context.Background(), rule, "node-1", "root", 95, nil, t0.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("ProcessRule error = %v", err)
	}
	if res.Action != "suppressed_silence" || res.ShouldNotify || len(sent) != 0 {
		t.Fatalf("expected silence suppression, got res=%+v sent=%d", res, len(sent))
	}

	// After silence expires on another scope, notification fires.
	res2, err := eng.ProcessRule(context.Background(), rule, "node-2", "root", 95, nil, t0.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("ProcessRule node-2 error = %v", err)
	}
	if !res2.ShouldNotify || len(sent) != 1 || sent[0].Action != "fire" {
		t.Fatalf("expected node-2 fire notification, got res=%+v sent=%v", res2, sent)
	}
}

func TestEvaluateRuleThresholdAndMultiWindowSLABurn(t *testing.T) {
	rule := Rule{
		ID:       "api-sla",
		Domain:   "cluster",
		Metric:   "error_rate",
		Severity: "critical",
		SLABurn:  &SLABurnSpec{SLO: 0.999, BurnRateThreshold: 14.4},
	}

	// Short spike only (long window healthy) must NOT breach.
	ev1, err := EvaluateRule(rule, "node-1", "api", 0, &SLABurnObservation{
		ShortWindowErrorRate: 0.02,  // 20x burn
		LongWindowErrorRate:  0.005, // 5x burn
	})
	if err != nil {
		t.Fatalf("EvaluateRule error = %v", err)
	}
	if ev1.Breaching {
		t.Fatalf("expected no breach when only short window exceeds threshold: %+v", ev1)
	}

	// Both windows exceed 14.4x -> breach!
	ev2, err := EvaluateRule(rule, "node-1", "api", 0, &SLABurnObservation{
		ShortWindowErrorRate: 0.02,
		LongWindowErrorRate:  0.015,
	})
	if err != nil {
		t.Fatalf("EvaluateRule error = %v", err)
	}
	if !ev2.Breaching {
		t.Fatalf("expected breach when both windows exceed threshold: %+v", ev2)
	}

	// Direct threshold rule.
	ev3, err := EvaluateRule(Rule{
		ID: "mem-high", Domain: "podman", Metric: "mem_pct", Comparator: CmpGT, Threshold: 85,
	}, "node-1", "web", 88.5, nil)
	if err != nil || !ev3.Breaching {
		t.Fatalf("expected direct threshold breach, got ev=%+v err=%v", ev3, err)
	}
}

func TestValidateWebhookURLSSRF(t *testing.T) {
	blocked := []string{
		"http://hooks.example.com/alert",
		"https://" + "user" + ":" + "pass" + "@hooks.example.com/alert",
		"https://127.0.0.1/alert",
		"https://[::1]/alert",
		"https://169.254.169.254/latest/meta-data/",
		"https://10.0.0.5/alert",
		"https://192.168.1.10/alert",
		"https://100.64.0.1/alert",
		"https://localhost/alert",
		"https://metadata.google.internal/alert",
		"https://[::ffff:127.0.0.1]/alert",
	}
	for _, raw := range blocked {
		if _, err := ValidateWebhookURL(raw, false); err == nil {
			t.Errorf("expected SSRF block for %q", raw)
		}
	}
	if _, err := ValidateWebhookURL("https://hooks.example.com/sparkve", false); err != nil {
		t.Fatalf("expected public HTTPS URL to pass, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://10.10.0.5/alert", true); err != nil {
		t.Fatalf("expected RFC1918 HTTPS URL to pass when allowPrivate=true, got %v", err)
	}
	if _, err := ValidateWebhookURL("https://169.254.169.254/latest/meta-data/", true); err == nil {
		t.Fatalf("expected metadata link-local IP to stay blocked even when allowPrivate=true")
	}
}

func TestNewSafeWebhookNotifierRejectsInvalid(t *testing.T) {
	if _, err := NewSafeWebhookNotifier(WebhookConfig{URL: "http://127.0.0.1:8080/hook"}); err == nil {
		t.Fatalf("expected error for insecure loopback URL")
	}
	n, err := NewSafeWebhookNotifier(WebhookConfig{URL: "https://hooks.example.com/alert"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n.client.CheckRedirect == nil {
		t.Fatalf("expected redirect blocker to be configured")
	}
	if !errors.Is(n.client.CheckRedirect(nil, nil), http.ErrUseLastResponse) {
		t.Fatalf("expected http.ErrUseLastResponse from CheckRedirect")
	}
}

type funcNotifier func(ctx context.Context, n Notification) error

func (f funcNotifier) Send(ctx context.Context, n Notification) error {
	return f(ctx, n)
}
