// Package fence provides fencing guards and cluster operational gate validators.
package fence

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ValidateCorosyncQuorumConfig enforces Blueprint v5.1 G.6 #9 invariants on a corosync.conf snippet.
// In particular, combining `two_node: 1` (or true/yes/on) with `quorum.device` is rejected as a
// fatal Corosync startup error. When `quorum.device` or `quorum.device.net` keys are explicitly
// specified, invalid device model, non-positive votes, non-`ffsplit` algorithm, or non-`required`
// TLS mode are also rejected; omitted optional keys are left allowed for partial config snippets.
func ValidateCorosyncQuorumConfig(cfg string) error {
	if strings.TrimSpace(cfg) == "" {
		return errors.New("corosync quorum config is empty")
	}
	tokens, err := tokenizeCorosync(stripCorosyncComments(cfg))
	if err != nil {
		return err
	}

	var (
		stack          []string
		pendingBlock   string
		twoNodeEnabled bool
		hasDevice      bool
		deviceModel    string
		netTLS         string
		netAlgorithm   string
	)

	processDirective := func(stmt string) error {
		key, rawVal, found := strings.Cut(stmt, ":")
		if !found {
			return fmt.Errorf("invalid corosync directive %q", stmt)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val := unquoteCorosyncValue(rawVal)
		path := strings.Join(stack, ".")

		switch path {
		case "quorum":
			if key == "two_node" {
				enabled, parseErr := parseCorosyncBool(val)
				if parseErr != nil {
					return fmt.Errorf("invalid quorum.two_node value %q: %w", val, parseErr)
				}
				if enabled {
					twoNodeEnabled = true
				}
			}
		case "quorum.device":
			switch key {
			case "model":
				deviceModel = val
			case "votes":
				votes, convErr := strconv.Atoi(val)
				if convErr != nil || votes <= 0 {
					return fmt.Errorf("quorum.device.votes must be a positive integer, got %q", val)
				}
			}
		case "quorum.device.net":
			switch key {
			case "tls":
				netTLS = val
			case "algorithm":
				netAlgorithm = val
			}
		}
		return nil
	}

	for _, tok := range tokens {
		switch tok {
		case "{":
			if pendingBlock == "" {
				return errors.New("unexpected '{' without block name in corosync config")
			}
			stack = append(stack, strings.ToLower(pendingBlock))
			pendingBlock = ""
			if strings.Join(stack, ".") == "quorum.device" {
				hasDevice = true
			}
		case "}":
			if pendingBlock != "" {
				if err := processDirective(pendingBlock); err != nil {
					return err
				}
				pendingBlock = ""
			}
			if len(stack) == 0 {
				return errors.New("unexpected '}' without matching '{' in corosync config")
			}
			stack = stack[:len(stack)-1]
		default:
			if strings.Contains(tok, ":") {
				if pendingBlock != "" {
					return fmt.Errorf("unexpected token %q before directive %q", pendingBlock, tok)
				}
				if err := processDirective(tok); err != nil {
					return err
				}
			} else {
				if pendingBlock != "" {
					return fmt.Errorf("unexpected consecutive block identifier %q after %q", tok, pendingBlock)
				}
				pendingBlock = tok
			}
		}
	}

	if pendingBlock != "" {
		return fmt.Errorf("dangling identifier %q at end of corosync config", pendingBlock)
	}
	if len(stack) != 0 {
		return fmt.Errorf("unclosed block %q in corosync config", strings.Join(stack, "."))
	}

	if twoNodeEnabled && hasDevice {
		return errors.New("fatal corosync quorum config (G.6 #9): two_node: 1 cannot be combined with quorum.device")
	}
	if hasDevice {
		if deviceModel != "" && !strings.EqualFold(deviceModel, "net") {
			return fmt.Errorf("quorum.device.model must be 'net' for corosync-qnetd (G.6 #9), got %q", deviceModel)
		}
		if netTLS != "" && !strings.EqualFold(netTLS, "required") {
			return fmt.Errorf("quorum.device.net.tls must be 'required' using NSS certutil (G.6 #9), got %q", netTLS)
		}
		if netAlgorithm != "" && !strings.EqualFold(netAlgorithm, "ffsplit") {
			return fmt.Errorf("quorum.device.net.algorithm must be 'ffsplit' (G.6 #9), got %q", netAlgorithm)
		}
	}
	return nil
}

// ValidateWatchdogExclusivity enforces Blueprint v5.1 G.6 #8: Linux allows only one daemon
// to open /dev/watchdog (subsequent openers fail with EBUSY). Note that sparkved.service's
// WatchdogSec=30s uses systemd sd_notify ($NOTIFY_SOCKET) and does not open /dev/watchdog.
func ValidateWatchdogExclusivity(systemdRuntimeWatchdogSec int, watchdogServiceEnabled, patroniWatchdogEnabled bool) error {
	if systemdRuntimeWatchdogSec < 0 {
		return fmt.Errorf("systemd RuntimeWatchdogSec cannot be negative, got %d", systemdRuntimeWatchdogSec)
	}
	var owners []string
	if systemdRuntimeWatchdogSec > 0 {
		owners = append(owners, "systemd (RuntimeWatchdogSec)")
	}
	if watchdogServiceEnabled {
		owners = append(owners, "watchdog.service")
	}
	if patroniWatchdogEnabled {
		owners = append(owners, "patroni")
	}
	if len(owners) > 1 {
		return fmt.Errorf("watchdog exclusivity violation (G.6 #8): multiple /dev/watchdog owners enabled (%s); only one daemon may open /dev/watchdog (EBUSY)", strings.Join(owners, ", "))
	}
	return nil
}

// ValidateNUTTiming enforces Blueprint v5.1 G.6 #2:
//
//	FINALDELAY > max(SHUTDOWN_TIMEOUT) + PG_stop_timeout + OS_buffer
//
// All four durations must be strictly positive seconds, and overflow is rejected safely.
func ValidateNUTTiming(finalDelay, maxShutdownTimeout, pgStopTimeout, osBuffer int) error {
	if finalDelay <= 0 {
		return fmt.Errorf("NUT FINALDELAY must be positive, got %d", finalDelay)
	}
	if maxShutdownTimeout <= 0 {
		return fmt.Errorf("NUT max(SHUTDOWN_TIMEOUT) must be positive, got %d", maxShutdownTimeout)
	}
	if pgStopTimeout <= 0 {
		return fmt.Errorf("NUT PG_stop_timeout must be positive, got %d", pgStopTimeout)
	}
	if osBuffer <= 0 {
		return fmt.Errorf("NUT OS_buffer must be positive, got %d", osBuffer)
	}
	if maxShutdownTimeout > math.MaxInt-pgStopTimeout || maxShutdownTimeout+pgStopTimeout > math.MaxInt-osBuffer {
		return errors.New("NUT timing sum overflows int")
	}
	required := maxShutdownTimeout + pgStopTimeout + osBuffer
	if finalDelay <= required {
		return fmt.Errorf(
			"NUT timing invariant violated (G.6 #2): FINALDELAY (%d) must be strictly greater than max(SHUTDOWN_TIMEOUT) (%d) + PG_stop_timeout (%d) + OS_buffer (%d) = %d",
			finalDelay, maxShutdownTimeout, pgStopTimeout, osBuffer, required,
		)
	}
	return nil
}

func stripCorosyncComments(cfg string) string {
	var b strings.Builder
	b.Grow(len(cfg))
	inQuote := false
	escaped := false
	inComment := false
	for i := 0; i < len(cfg); i++ {
		ch := cfg[i]
		if inComment {
			if ch == '\n' {
				inComment = false
				b.WriteByte(ch)
			}
			continue
		}
		if inQuote {
			b.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuote = false
			}
			continue
		}
		switch ch {
		case '"':
			inQuote = true
			b.WriteByte(ch)
		case '#':
			inComment = true
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func tokenizeCorosync(cfg string) ([]string, error) {
	var (
		tokens  []string
		cur     strings.Builder
		inQuote bool
		escaped bool
	)
	flush := func() {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" {
			tokens = append(tokens, s)
		}
	}
	for i := 0; i < len(cfg); i++ {
		ch := cfg[i]
		if inQuote {
			cur.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuote = false
			}
			continue
		}
		switch ch {
		case '"':
			inQuote = true
			cur.WriteByte(ch)
		case '{', '}':
			flush()
			tokens = append(tokens, string(ch))
		case '\n', '\r', ';':
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	if inQuote {
		return nil, errors.New("unterminated quote in corosync config")
	}
	flush()
	return tokens, nil
}

func unquoteCorosyncValue(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		return trimmed[1 : len(trimmed)-1]
	}
	return trimmed
}

func parseCorosyncBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, errors.New("expected 0/1, true/false, yes/no, or on/off")
	}
}
