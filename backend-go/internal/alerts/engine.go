// Package alerts implements SparkVE's anti-flap hysteresis alarm state machine,
// deduplication, cooldown suppression, maintenance silences, multi-window SLA
// burn-rate evaluation, and SSRF-safe webhook notification dispatch contract.
package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultCooldown suppresses repeated fire notifications for 15 minutes.
	DefaultCooldown = 15 * time.Minute
	// DefaultRaiseSamples is the default consecutive breaching samples required to fire.
	DefaultRaiseSamples = 3
	// DefaultClearSamples is the default consecutive healthy samples required to clear.
	DefaultClearSamples = 3
	// DefaultWebhookTimeout caps outbound notification HTTP delivery time.
	DefaultWebhookTimeout = 5 * time.Second
)

// AlarmState represents the stable hysteresis state of a deduplicated alarm.
type AlarmState string

const (
	// StateOK indicates the alarm is healthy/resolved.
	StateOK AlarmState = "ok"
	// StateFiring indicates the alarm has crossed its raise hysteresis threshold.
	StateFiring AlarmState = "firing"
)

// Comparator selects the deterministic threshold predicate for a Rule.
type Comparator string

// Threshold comparator operators supported by alert Rule definitions.
const (
	CmpGT  Comparator = "gt"
	CmpGTE Comparator = "gte"
	CmpLT  Comparator = "lt"
	CmpLTE Comparator = "lte"
	CmpEQ  Comparator = "eq"
)

// AlarmRecord tracks persisted anti-flap hysteresis state for one deduplicated alarm key.
type AlarmRecord struct {
	DedupKey            string     `json:"dedupKey"`
	State               AlarmState `json:"state"`
	ConsecutiveRaise    int        `json:"consecutiveRaise"`
	ConsecutiveClear    int        `json:"consecutiveClear"`
	LastTransitionAt    time.Time  `json:"lastTransitionAt,omitempty"`
	LastNotifiedAt      time.Time  `json:"lastNotifiedAt,omitempty"`
	LastResolvedAt      time.Time  `json:"lastResolvedAt,omitempty"`
	SuppressedBySilence bool       `json:"suppressedBySilence"`
}

// AlarmStepOptions controls hysteresis sample thresholds, cooldown suppression, and silencing.
type AlarmStepOptions struct {
	RaiseSamples int
	ClearSamples int
	Cooldown     time.Duration
	Silenced     bool
	Now          time.Time
}

// AlarmStepResult describes the next alarm state and notification decision for one evaluation sample.
type AlarmStepResult struct {
	Record       AlarmRecord `json:"record"`
	Transitioned bool        `json:"transitioned"`
	ShouldNotify bool        `json:"shouldNotify"`
	Action       string      `json:"action"` // none | fire | resolve | suppressed_cooldown | suppressed_silence
}

// StepAntiFlapAlarm advances a single alarm through its hysteresis state machine.
// Raise requires RaiseSamples consecutive breaching evaluations; clear requires
// ClearSamples consecutive healthy evaluations. Re-fire notifications within Cooldown
// (default 15m) of the last fire notification are suppressed to avoid paging storms.
func StepAntiFlapAlarm(prev AlarmRecord, breaching bool, opts AlarmStepOptions) AlarmStepResult {
	raiseReq := opts.RaiseSamples
	if raiseReq <= 0 {
		raiseReq = DefaultRaiseSamples
	}
	clearReq := opts.ClearSamples
	if clearReq <= 0 {
		clearReq = DefaultClearSamples
	}
	cooldown := opts.Cooldown
	if cooldown == 0 {
		cooldown = DefaultCooldown
	} else if cooldown < 0 {
		cooldown = 0
	}
	now := opts.Now.UTC()
	if opts.Now.IsZero() {
		now = time.Now().UTC()
	}

	next := prev
	if next.State != StateOK && next.State != StateFiring {
		next.State = StateOK
	}
	res := AlarmStepResult{
		Record: next,
		Action: "none",
	}

	if breaching {
		next.ConsecutiveClear = 0
		next.ConsecutiveRaise++
		if next.State == StateOK && next.ConsecutiveRaise >= raiseReq {
			next.State = StateFiring
			next.LastTransitionAt = now
			res.Transitioned = true
			switch {
			case opts.Silenced:
				next.SuppressedBySilence = true
				res.Action = "suppressed_silence"
			case !next.LastNotifiedAt.IsZero() && cooldown > 0 && now.Sub(next.LastNotifiedAt) < cooldown:
				next.SuppressedBySilence = false
				res.Action = "suppressed_cooldown"
			default:
				next.SuppressedBySilence = false
				next.LastNotifiedAt = now
				res.ShouldNotify = true
				res.Action = "fire"
			}
		} else if next.State == StateFiring {
			next.SuppressedBySilence = opts.Silenced
		}
	} else {
		next.ConsecutiveRaise = 0
		next.ConsecutiveClear++
		if next.State == StateFiring && next.ConsecutiveClear >= clearReq {
			next.State = StateOK
			next.LastTransitionAt = now
			next.SuppressedBySilence = false
			res.Transitioned = true
			if opts.Silenced {
				res.Action = "suppressed_silence"
			} else {
				next.LastResolvedAt = now
				res.ShouldNotify = true
				res.Action = "resolve"
			}
		} else if next.State == StateOK {
			next.SuppressedBySilence = opts.Silenced
		}
	}

	res.Record = next
	return res
}

// BuildDedupKey constructs a canonical collision-safe deduplication key.
func BuildDedupKey(ruleID, domain, nodeID, scope string) string {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.ReplaceAll(s, "|", "_")
		if s == "" {
			return "-"
		}
		return s
	}
	return strings.Join([]string{norm(ruleID), norm(domain), norm(nodeID), norm(scope)}, "|")
}

// SilenceWindow suppresses alert notifications matching Matcher during [StartsAt, EndsAt).
type SilenceWindow struct {
	ID        string    `json:"id"`
	Matcher   string    `json:"matcher"` // exact dedup key, "*", or prefix ending in "*"
	Reason    string    `json:"reason,omitempty"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	CreatedBy string    `json:"createdBy,omitempty"`
}

// IsSilenced reports whether dedupKey is covered by any active maintenance silence window at now.
func IsSilenced(silences []SilenceWindow, dedupKey string, now time.Time) (bool, string) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	key := strings.ToLower(strings.TrimSpace(dedupKey))
	for _, w := range silences {
		if w.EndsAt.IsZero() || now.Before(w.StartsAt) || !now.Before(w.EndsAt) {
			continue
		}
		m := strings.ToLower(strings.TrimSpace(w.Matcher))
		if m == "" {
			continue
		}
		if m == "*" || m == key {
			return true, w.ID
		}
		if strings.HasSuffix(m, "*") && strings.HasPrefix(key, strings.TrimSuffix(m, "*")) {
			return true, w.ID
		}
	}
	return false, ""
}

// SLABurnSpec configures Google-SRE-style multi-window SLA error-budget burn evaluation.
type SLABurnSpec struct {
	SLO               float64 `json:"slo"`               // e.g. 0.999
	BurnRateThreshold float64 `json:"burnRateThreshold"` // e.g. 14.4 (fast) or 6.0 (slow)
}

// SLABurnObservation provides short-window and long-window error rates (0..1).
type SLABurnObservation struct {
	ShortWindowErrorRate float64 `json:"shortWindowErrorRate"`
	LongWindowErrorRate  float64 `json:"longWindowErrorRate"`
}

// EvaluateSLABurn returns whether both short and long windows exceed the configured burn rate.
func EvaluateSLABurn(spec SLABurnSpec, obs SLABurnObservation) (breaching bool, shortBurn, longBurn float64, err error) {
	if isBadFloat(spec.SLO) || spec.SLO <= 0 || spec.SLO >= 1 {
		return false, 0, 0, errors.New("alerts: SLO must be strictly between 0 and 1")
	}
	if isBadFloat(spec.BurnRateThreshold) || spec.BurnRateThreshold <= 0 {
		return false, 0, 0, errors.New("alerts: burn rate threshold must be positive")
	}
	if isBadFloat(obs.ShortWindowErrorRate) || obs.ShortWindowErrorRate < 0 ||
		isBadFloat(obs.LongWindowErrorRate) || obs.LongWindowErrorRate < 0 {
		return false, 0, 0, errors.New("alerts: SLA error rates must be non-negative finite numbers")
	}
	errorBudget := 1.0 - spec.SLO
	shortBurn = obs.ShortWindowErrorRate / errorBudget
	longBurn = obs.LongWindowErrorRate / errorBudget
	breaching = shortBurn >= spec.BurnRateThreshold && longBurn >= spec.BurnRateThreshold
	return breaching, shortBurn, longBurn, nil
}

// Rule defines a metric threshold or multi-window SLA burn alert rule.
type Rule struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Domain       string        `json:"domain"`
	Metric       string        `json:"metric"`
	Comparator   Comparator    `json:"comparator"`
	Threshold    float64       `json:"threshold"`
	Severity     string        `json:"severity"` // info | warning | critical
	RaiseSamples int           `json:"raiseSamples"`
	ClearSamples int           `json:"clearSamples"`
	Cooldown     time.Duration `json:"cooldown"`
	SLABurn      *SLABurnSpec  `json:"slaBurn,omitempty"`
}

// RuleEvaluation captures the deterministic predicate outcome for one Rule sample.
type RuleEvaluation struct {
	RuleID    string  `json:"ruleId"`
	DedupKey  string  `json:"dedupKey"`
	Breaching bool    `json:"breaching"`
	Observed  float64 `json:"observed"`
	Threshold float64 `json:"threshold"`
	BurnShort float64 `json:"burnShort,omitempty"`
	BurnLong  float64 `json:"burnLong,omitempty"`
	Summary   string  `json:"summary"`
}

// EvaluateRule checks either a multi-window SLA burn specification (when rule.SLABurn != nil)
// or a direct numeric threshold comparison against value.
func EvaluateRule(rule Rule, nodeID, scope string, value float64, slaObs *SLABurnObservation) (RuleEvaluation, error) {
	if strings.TrimSpace(rule.ID) == "" {
		return RuleEvaluation{}, errors.New("alerts: rule ID must not be empty")
	}
	dedupKey := BuildDedupKey(rule.ID, rule.Domain, nodeID, scope)

	if rule.SLABurn != nil {
		if slaObs == nil {
			return RuleEvaluation{}, errors.New("alerts: SLA burn rule requires observation")
		}
		breaching, shortBurn, longBurn, err := EvaluateSLABurn(*rule.SLABurn, *slaObs)
		if err != nil {
			return RuleEvaluation{}, err
		}
		return RuleEvaluation{
			RuleID:    rule.ID,
			DedupKey:  dedupKey,
			Breaching: breaching,
			Observed:  shortBurn,
			Threshold: rule.SLABurn.BurnRateThreshold,
			BurnShort: shortBurn,
			BurnLong:  longBurn,
			Summary:   fmt.Sprintf("SLA burn short=%.2fx long=%.2fx (threshold=%.2fx)", shortBurn, longBurn, rule.SLABurn.BurnRateThreshold),
		}, nil
	}

	if isBadFloat(value) || isBadFloat(rule.Threshold) {
		return RuleEvaluation{}, errors.New("alerts: metric value and threshold must be finite numbers")
	}
	var breaching bool
	switch rule.Comparator {
	case CmpGT:
		breaching = value > rule.Threshold
	case CmpGTE:
		breaching = value >= rule.Threshold
	case CmpLT:
		breaching = value < rule.Threshold
	case CmpLTE:
		breaching = value <= rule.Threshold
	case CmpEQ:
		breaching = value == rule.Threshold
	default:
		return RuleEvaluation{}, fmt.Errorf("alerts: unsupported comparator %q", rule.Comparator)
	}
	return RuleEvaluation{
		RuleID:    rule.ID,
		DedupKey:  dedupKey,
		Breaching: breaching,
		Observed:  value,
		Threshold: rule.Threshold,
		Summary:   fmt.Sprintf("%s %.2f %s %.2f", rule.Metric, value, rule.Comparator, rule.Threshold),
	}, nil
}

// Notification is the outbound event payload passed to a Notifier implementation.
type Notification struct {
	DedupKey  string    `json:"dedupKey"`
	RuleID    string    `json:"ruleId"`
	Severity  string    `json:"severity"`
	Action    string    `json:"action"` // fire | resolve
	Summary   string    `json:"summary"`
	Timestamp time.Time `json:"timestamp"`
}

// Notifier dispatches alert lifecycle notifications.
type Notifier interface {
	Send(ctx context.Context, n Notification) error
}

// Engine manages thread-safe alarm state, maintenance silences, and optional notification dispatch.
type Engine struct {
	mu       sync.Mutex
	records  map[string]AlarmRecord
	silences []SilenceWindow
	notifier Notifier
}

// NewEngine constructs an Engine with optional Notifier (may be nil).
func NewEngine(notifier Notifier) *Engine {
	return &Engine{
		records:  make(map[string]AlarmRecord),
		silences: make([]SilenceWindow, 0),
		notifier: notifier,
	}
}

// AddSilence registers a maintenance silence window.
func (e *Engine) AddSilence(w SilenceWindow) error {
	if strings.TrimSpace(w.ID) == "" || strings.TrimSpace(w.Matcher) == "" {
		return errors.New("alerts: silence id and matcher are required")
	}
	if !w.EndsAt.After(w.StartsAt) {
		return errors.New("alerts: silence endsAt must be after startsAt")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.silences = append(e.silences, w)
	return nil
}

// ProcessRule evaluates one sample, advances hysteresis state, and dispatches outside the mutex.
func (e *Engine) ProcessRule(ctx context.Context, rule Rule, nodeID, scope string, value float64, slaObs *SLABurnObservation, now time.Time) (AlarmStepResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ev, err := EvaluateRule(rule, nodeID, scope, value, slaObs)
	if err != nil {
		return AlarmStepResult{}, err
	}

	e.mu.Lock()
	prev := e.records[ev.DedupKey]
	prev.DedupKey = ev.DedupKey
	silenced, _ := IsSilenced(e.silences, ev.DedupKey, now)
	res := StepAntiFlapAlarm(prev, ev.Breaching, AlarmStepOptions{
		RaiseSamples: rule.RaiseSamples,
		ClearSamples: rule.ClearSamples,
		Cooldown:     rule.Cooldown,
		Silenced:     silenced,
		Now:          now,
	})
	e.records[ev.DedupKey] = res.Record
	notifier := e.notifier
	e.mu.Unlock()

	if res.ShouldNotify && notifier != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := notifier.Send(ctx, Notification{
			DedupKey:  ev.DedupKey,
			RuleID:    rule.ID,
			Severity:  rule.Severity,
			Action:    res.Action,
			Summary:   ev.Summary,
			Timestamp: now.UTC(),
		}); err != nil {
			return res, fmt.Errorf("alerts: notification dispatch failed: %w", err)
		}
	}
	return res, nil
}

// SnapshotRecords returns a deterministically sorted copy of tracked alarm records.
func (e *Engine) SnapshotRecords() []AlarmRecord {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]AlarmRecord, 0, len(e.records))
	for _, rec := range e.records {
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b AlarmRecord) int {
		return strings.Compare(a.DedupKey, b.DedupKey)
	})
	return out
}

// WebhookConfig configures the SSRF-safe HTTPS notification webhook dispatcher.
type WebhookConfig struct {
	URL          string
	AllowPrivate bool
	Timeout      time.Duration
}

// WebhookNotifier delivers notifications over HTTPS with strict SSRF and redirect protections.
type WebhookNotifier struct {
	target *url.URL
	client *http.Client
}

var _ Notifier = (*WebhookNotifier)(nil)

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// ValidateWebhookURL checks scheme, userinfo, forbidden hostnames, and literal IP safety.
func ValidateWebhookURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("alerts: invalid webhook URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("alerts: webhook URL must use https scheme")
	}
	if u.User != nil {
		return nil, errors.New("alerts: webhook URL must not embed userinfo")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return nil, errors.New("alerts: webhook URL host is required")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "metadata.google.internal" {
		return nil, errors.New("alerts: webhook URL targets a forbidden host")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !isAllowedWebhookIP(addr, allowPrivate) {
			return nil, fmt.Errorf("alerts: webhook IP %s is blocked by SSRF policy", addr)
		}
	}
	return u, nil
}

// NewSafeWebhookNotifier creates a Notifier that enforces HTTPS, blocks redirects,
// resolves DNS inside DialContext, and rejects forbidden destination IPs (preventing DNS rebinding).
func NewSafeWebhookNotifier(cfg WebhookConfig) (*WebhookNotifier, error) {
	u, err := ValidateWebhookURL(cfg.URL, cfg.AllowPrivate)
	if err != nil {
		return nil, err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultWebhookTimeout
	}
	resolver := &net.Resolver{}
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: timeout,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			host, port, sErr := net.SplitHostPort(addr)
			if sErr != nil {
				return nil, sErr
			}
			ips, rErr := resolver.LookupNetIP(dCtx, "ip", host)
			if rErr != nil {
				return nil, fmt.Errorf("alerts: resolve webhook host: %w", rErr)
			}
			if len(ips) == 0 {
				return nil, errors.New("alerts: webhook host resolved to no addresses")
			}
			for _, ip := range ips {
				if !isAllowedWebhookIP(ip, cfg.AllowPrivate) {
					return nil, fmt.Errorf("alerts: resolved webhook IP %s blocked by SSRF policy", ip)
				}
			}
			return dialer.DialContext(dCtx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &WebhookNotifier{
		target: u,
		client: client,
	}, nil
}

// Send posts n as JSON to the validated HTTPS webhook endpoint without following redirects.
func (w *WebhookNotifier) Send(ctx context.Context, n Notification) error {
	if ctx == nil {
		ctx = context.Background()
	}
	body, err := json.Marshal(n)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("alerts: webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func isAllowedWebhookIP(addr netip.Addr, allowPrivate bool) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return false
	}
	if !allowPrivate && (addr.IsPrivate() || cgnatPrefix.Contains(addr)) {
		return false
	}
	return true
}

func isBadFloat(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0)
}
