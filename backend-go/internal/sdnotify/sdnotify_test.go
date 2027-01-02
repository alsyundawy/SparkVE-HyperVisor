package sdnotify

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNotifyNoopWhenUnset(t *testing.T) {
	t.Setenv("NOTIFY_SOCKET", "")
	if err := Ready(); err != nil {
		t.Fatalf("Ready() with unset NOTIFY_SOCKET failed: %v", err)
	}
	if err := Watchdog(); err != nil {
		t.Fatalf("Watchdog() with unset NOTIFY_SOCKET failed: %v", err)
	}
	if err := Stopping(); err != nil {
		t.Fatalf("Stopping() with unset NOTIFY_SOCKET failed: %v", err)
	}
	if err := Status("ok"); err != nil {
		t.Fatalf("Status() with unset NOTIFY_SOCKET failed: %v", err)
	}
	if d, ok := WatchdogInterval(); ok || d != 0 {
		t.Fatalf("expected (0, false) when NOTIFY_SOCKET unset, got (%v, %t)", d, ok)
	}
}

func TestNotifyUnixgramSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "sdn-")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	sockPath := filepath.Join(dir, "n.sock")
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: sockPath, Net: "unixgram"})
	if err != nil {
		t.Fatalf("ListenUnixgram(%q) failed: %v", sockPath, err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	t.Setenv("NOTIFY_SOCKET", sockPath)

	readMsg := func(t *testing.T) string {
		t.Helper()
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatalf("SetReadDeadline failed: %v", err)
		}
		buf := make([]byte, 1024)
		n, _, err := conn.ReadFromUnix(buf)
		if err != nil {
			t.Fatalf("ReadFromUnix failed: %v", err)
		}
		return string(buf[:n])
	}

	if err := Ready(); err != nil {
		t.Fatalf("Ready() failed: %v", err)
	}
	if got := readMsg(t); got != "READY=1" {
		t.Fatalf("got %q, want READY=1", got)
	}

	if err := Watchdog(); err != nil {
		t.Fatalf("Watchdog() failed: %v", err)
	}
	if got := readMsg(t); got != "WATCHDOG=1" {
		t.Fatalf("got %q, want WATCHDOG=1", got)
	}

	if err := Status("serving\nMAINPID=1\r\nEXTRA=2"); err != nil {
		t.Fatalf("Status() failed: %v", err)
	}
	gotStatus := readMsg(t)
	if strings.ContainsAny(gotStatus, "\r\n\x00") || gotStatus != "STATUS=serving MAINPID=1  EXTRA=2" {
		t.Fatalf("unexpected sanitized status payload: %q", gotStatus)
	}

	if err := Stopping(); err != nil {
		t.Fatalf("Stopping() failed: %v", err)
	}
	if got := readMsg(t); got != "STOPPING=1" {
		t.Fatalf("got %q, want STOPPING=1", got)
	}
}

func TestParseSocketAddr(t *testing.T) {
	abs, err := parseSocketAddr("@org.sparkve.notify")
	if err != nil || abs.Name != "\x00org.sparkve.notify" || abs.Net != "unixgram" {
		t.Fatalf("unexpected abstract addr: %+v, err=%v", abs, err)
	}
	fsAddr, err := parseSocketAddr("/run/systemd/notify")
	if err != nil || fsAddr.Name != "/run/systemd/notify" || fsAddr.Net != "unixgram" {
		t.Fatalf("unexpected filesystem addr: %+v, err=%v", fsAddr, err)
	}
	for _, bad := range []string{"relative.sock", "@", "/run/a\x00b", "@bad\x00name"} {
		if _, err := parseSocketAddr(bad); err == nil {
			t.Fatalf("expected error for invalid NOTIFY_SOCKET %q", bad)
		}
	}
}

func TestNotifyAbstractSocketLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("abstract Unix sockets are Linux-only")
	}
	name := "sparkve-sdnotify-test-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: "\x00" + name, Net: "unixgram"})
	if err != nil {
		t.Fatalf("ListenUnixgram abstract socket failed: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	t.Setenv("NOTIFY_SOCKET", "@"+name)
	if err := Ready(); err != nil {
		t.Fatalf("Ready() over abstract socket failed: %v", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	buf := make([]byte, 64)
	n, _, err := conn.ReadFromUnix(buf)
	if err != nil {
		t.Fatalf("ReadFromUnix failed: %v", err)
	}
	if got := string(buf[:n]); got != "READY=1" {
		t.Fatalf("got %q, want READY=1", got)
	}
}

func TestWatchdogInterval(t *testing.T) {
	t.Setenv("NOTIFY_SOCKET", "/run/systemd/notify")
	t.Setenv("WATCHDOG_USEC", "30000000")
	t.Setenv("WATCHDOG_PID", strconv.Itoa(os.Getpid()))

	d, ok := WatchdogInterval()
	if !ok || d != 30*time.Second {
		t.Fatalf("got (%v, %t), want (30s, true)", d, ok)
	}

	t.Setenv("WATCHDOG_PID", strconv.Itoa(os.Getpid()+1))
	if d, ok := WatchdogInterval(); ok || d != 0 {
		t.Fatalf("expected mismatch WATCHDOG_PID rejection, got (%v, %t)", d, ok)
	}

	t.Setenv("WATCHDOG_PID", "")
	for _, bad := range []string{"", "0", "1", "-5", "abc", "99999999999999999"} {
		t.Setenv("WATCHDOG_USEC", bad)
		if d, ok := WatchdogInterval(); ok || d != 0 {
			t.Fatalf("WATCHDOG_USEC=%q: got (%v, %t), want (0, false)", bad, d, ok)
		}
	}
}
