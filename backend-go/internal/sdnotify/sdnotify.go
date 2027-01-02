// Package sdnotify provides a zero-dependency pure-Go client for systemd's
// NOTIFY_SOCKET Unix datagram readiness and watchdog protocol (sd_notify(3)).
package sdnotify

import (
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	writeTimeout   = 2 * time.Second
	maxStatusBytes = 512
)

// Ready notifies systemd that daemon startup is complete and the listener is bound.
func Ready() error {
	return Notify("READY=1")
}

// Watchdog sends a systemd watchdog keepalive heartbeat.
func Watchdog() error {
	return Notify("WATCHDOG=1")
}

// Stopping notifies systemd that graceful shutdown has started.
func Stopping() error {
	return Notify("STOPPING=1")
}

// Status sends a single-line human-readable status update to systemd.
// CR, LF, and NUL bytes are replaced with spaces to prevent protocol-key injection.
func Status(msg string) error {
	sanitized := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\x00' {
			return ' '
		}
		return r
	}, msg)
	sanitized = strings.TrimSpace(sanitized)
	if len(sanitized) > maxStatusBytes {
		sanitized = sanitized[:maxStatusBytes]
	}
	return Notify("STATUS=" + sanitized)
}

// Notify sends a raw sd_notify state payload over $NOTIFY_SOCKET.
// It safely returns nil when NOTIFY_SOCKET is unset.
func Notify(state string) error {
	rawSocket := os.Getenv("NOTIFY_SOCKET")
	if rawSocket == "" {
		return nil
	}
	if state == "" {
		return errors.New("sdnotify state payload must not be empty")
	}
	if strings.ContainsRune(state, '\x00') {
		return errors.New("sdnotify state payload must not contain NUL bytes")
	}
	addr, err := parseSocketAddr(rawSocket)
	if err != nil {
		return err
	}
	conn, err := net.DialUnix("unixgram", nil, addr)
	if err != nil {
		return fmt.Errorf("sdnotify dial failed: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return fmt.Errorf("sdnotify set write deadline failed: %w", err)
	}
	if _, err := conn.Write([]byte(state)); err != nil {
		return fmt.Errorf("sdnotify write failed: %w", err)
	}
	return nil
}

// WatchdogInterval returns the systemd watchdog period configured by WATCHDOG_USEC.
// Callers should send Watchdog() at half of the returned interval.
// It returns (0, false) when NOTIFY_SOCKET or WATCHDOG_USEC is unset, invalid,
// or when WATCHDOG_PID targets a different process.
func WatchdogInterval() (time.Duration, bool) {
	if os.Getenv("NOTIFY_SOCKET") == "" {
		return 0, false
	}
	if pidRaw := strings.TrimSpace(os.Getenv("WATCHDOG_PID")); pidRaw != "" {
		pid, err := strconv.Atoi(pidRaw)
		if err != nil || pid != os.Getpid() {
			return 0, false
		}
	}
	usecRaw := strings.TrimSpace(os.Getenv("WATCHDOG_USEC"))
	if usecRaw == "" {
		return 0, false
	}
	usec, err := strconv.ParseInt(usecRaw, 10, 64)
	if err != nil || usec < 2 || usec > math.MaxInt64/int64(time.Microsecond) {
		return 0, false
	}
	return time.Duration(usec) * time.Microsecond, true
}

// parseSocketAddr converts a systemd NOTIFY_SOCKET path (filesystem or abstract '@')
// into a Unixgram net.UnixAddr.
func parseSocketAddr(raw string) (*net.UnixAddr, error) {
	if strings.ContainsRune(raw, '\x00') {
		return nil, errors.New("NOTIFY_SOCKET must not contain NUL bytes")
	}
	switch {
	case strings.HasPrefix(raw, "@"):
		if len(raw) < 2 {
			return nil, errors.New("abstract NOTIFY_SOCKET name must not be empty")
		}
		return &net.UnixAddr{Name: "\x00" + raw[1:], Net: "unixgram"}, nil
	case strings.HasPrefix(raw, "/"):
		return &net.UnixAddr{Name: raw, Net: "unixgram"}, nil
	default:
		return nil, errors.New("NOTIFY_SOCKET must be an absolute path or abstract '@' socket")
	}
}
