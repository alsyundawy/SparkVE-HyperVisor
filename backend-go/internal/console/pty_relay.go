// Package console — interactive Linux PTY WebSocket relay backed by creack/pty.
package console

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"
)

const (
	maxPTYSessions  = 4
	ptyIdleTimeout  = 15 * time.Minute
	ptyDefaultCols  = 80
	ptyDefaultRows  = 24
	ptyMinCols      = 20
	ptyMaxCols      = 500
	ptyMinRows      = 5
	ptyMaxRows      = 200
	ptyMaxResizeLen = 256
	ptyReadBufSize  = 16 * 1024
	ptyReapGrace    = 2 * time.Second
)

var (
	// ErrPTYDisabled indicates interactive PTY access is disabled by config or unsupported OS.
	ErrPTYDisabled = errors.New("interactive PTY is disabled or unsupported on this platform")
	// ErrPTYCapacityReached indicates maxPTYSessions concurrent PTY sessions are active.
	ErrPTYCapacityReached = errors.New("interactive PTY session capacity reached")
	// ErrPTYStartFailed indicates the PTY failed to start after hijacking the HTTP connection.
	ErrPTYStartFailed = errors.New("failed to start interactive PTY")

	activePTYSessions atomic.Int32
)

// IsPTYEnabled reports whether interactive host PTY relay is enabled on this host.
func IsPTYEnabled() bool {
	if strings.TrimSpace(os.Getenv("SPARKVE_PTY_ENABLED")) == "0" {
		return false
	}
	return runtime.GOOS == "linux"
}

func resolveAllowedShell() (string, error) {
	for _, candidate := range []string{"/bin/bash", "/usr/bin/bash"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("allowed bash shell (/bin/bash or /usr/bin/bash) not found")
}

func ptyHomeDir() string {
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" || !filepath.IsAbs(home) || strings.ContainsAny(home, "\r\n\x00") {
		if os.Geteuid() == 0 {
			return "/root"
		}
		return "/var/lib/sparkve"
	}
	return home
}

const ptyBashRC = `# Managed by SparkVE-HyperVisor interactive PTY console
[[ -f /etc/profile ]] && source /etc/profile
[[ -f /etc/bash.bashrc ]] && source /etc/bash.bashrc
[[ -f "$HOME/.bashrc" ]] && source "$HOME/.bashrc"
if ! shopt -oq posix; then
  if [[ -f /usr/share/bash-completion/bash_completion ]]; then
    source /usr/share/bash-completion/bash_completion
  elif [[ -f /etc/bash_completion ]]; then
    source /etc/bash_completion
  fi
fi
set -o emacs
bind 'set completion-ignore-case on' 2>/dev/null || true
bind 'set show-all-if-ambiguous on' 2>/dev/null || true
shopt -s histappend checkwinsize cdspell 2>/dev/null || true
export HISTFILE="$HOME/.bash_history"
export HISTSIZE=2000
export HISTFILESIZE=4000
PS1='\[\e[1;36m\]\u@\h\[\e[0m\]:\[\e[1;34m\]\w\[\e[0m\]\$ '
`

func ensurePTYRCFile(home string) (string, error) {
	if home == "" || !filepath.IsAbs(home) || strings.ContainsAny(home, "\r\n\x00") {
		return "", errors.New("invalid PTY home directory")
	}
	const rcName = ".sparkve-pty.bashrc"
	root, err := os.OpenRoot(home)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	if info, lErr := root.Lstat(rcName); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("refusing to overwrite symlinked PTY rcfile")
	}
	tmp, err := os.CreateTemp(home, ".sparkve-pty-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return "", err
	}
	if _, err := tmp.WriteString(ptyBashRC); err != nil {
		cleanup()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	rcPath := filepath.Join(home, rcName)
	if err := os.Rename(tmpPath, rcPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return rcPath, nil
}

func buildMinimalPTYEnv() []string {
	home := ptyHomeDir()
	user := strings.TrimSpace(os.Getenv("USER"))
	if user == "" || strings.ContainsAny(user, "\r\n\x00=") {
		user = "sparkve"
	}
	return []string{
		"HOME=" + home,
		"USER=" + user,
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"TERM=xterm-256color",
		"LANG=C.UTF-8",
	}
}

func clampDim(v, minV, maxV int) uint16 {
	if v < minV {
		v = minV
	}
	if v > maxV {
		v = maxV
	}
	return uint16(v) // #nosec G115 -- value is clamped to [minV, maxV] within uint16 bounds.
}

func parseResizeMessage(data []byte) (cols, rows uint16, ok bool) {
	if len(data) == 0 || len(data) > ptyMaxResizeLen || data[0] != '{' {
		return 0, 0, false
	}
	var msg struct {
		Type string `json:"type"`
		Cols *int   `json:"cols"`
		Rows *int   `json:"rows"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		return 0, 0, false
	}
	if msg.Type != "resize" || msg.Cols == nil || msg.Rows == nil {
		return 0, 0, false
	}
	return clampDim(*msg.Cols, ptyMinCols, ptyMaxCols), clampDim(*msg.Rows, ptyMinRows, ptyMaxRows), true
}

func acquirePTYSlot() bool {
	if activePTYSessions.Add(1) > maxPTYSessions {
		activePTYSessions.Add(-1)
		return false
	}
	return true
}

// ServePTYWebSocket upgrades an HTTP request to RFC 6455 WebSocket and relays it to an interactive Linux PTY.
// Pre-hijack errors return a non-nil error without writing headers; post-hijack termination returns nil.
func ServePTYWebSocket(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	if !IsPTYEnabled() {
		return ErrPTYDisabled
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return errors.New("expected Upgrade: websocket header")
	}
	accept, err := ComputeAcceptKey(r.Header.Get("Sec-WebSocket-Key"))
	if err != nil {
		return err
	}
	shell, err := resolveAllowedShell()
	if err != nil {
		return err
	}
	if !acquirePTYSlot() {
		return ErrPTYCapacityReached
	}
	defer activePTYSessions.Add(-1)

	hj, ok := w.(http.Hijacker)
	if !ok {
		return errors.New("http hijacking unsupported")
	}
	clientConn, clientRW, err := hj.Hijack()
	if err != nil {
		return err
	}
	defer func() { _ = clientConn.Close() }()
	_ = clientConn.SetDeadline(time.Time{})

	idleCtx, cancelIdle := context.WithCancel(ctx)
	defer cancelIdle()

	home := ptyHomeDir()
	args := []string{"-i"}
	if rcPath, rcErr := ensurePTYRCFile(home); rcErr == nil {
		args = []string{"--rcfile", rcPath, "-i"}
	} else {
		log.Printf("console: unable to write PTY rcfile: %v", rcErr)
	}
	cmd := exec.CommandContext(idleCtx, shell, args...) // #nosec G204 -- shell is strictly allowlisted to /bin/bash or /usr/bin/bash.
	cmd.Dir = home
	cmd.Env = buildMinimalPTYEnv()
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: ptyDefaultRows,
		Cols: ptyDefaultCols,
	})
	if err != nil {
		log.Printf("console: pty start failed: %v", err)
		_, _ = clientRW.WriteString("HTTP/1.1 503 Service Unavailable\r\nContent-Type: text/plain\r\nConnection: close\r\n\r\nfailed to start PTY\n")
		_ = clientRW.Flush()
		return ErrPTYStartFailed
	}

	waitCh := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(waitCh)
	}()
	defer func() {
		_ = ptmx.Close()
		if cmd.Process != nil {
			// Signal the PTY process group (creack/pty starts with setsid) so child jobs are reaped too.
			if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
				_ = cmd.Process.Signal(syscall.SIGTERM)
			}
		}
		timer := time.NewTimer(ptyReapGrace)
		defer timer.Stop()
		select {
		case <-waitCh:
		case <-timer.C:
			if cmd.Process != nil {
				if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
					_ = cmd.Process.Kill()
				}
			}
			<-waitCh
		}
	}()

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := clientRW.WriteString(resp); err != nil {
		return nil
	}
	if err := clientRW.Flush(); err != nil {
		return nil
	}

	var writeMu sync.Mutex
	sendFrame := func(opcode byte, payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = clientConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		defer func() { _ = clientConn.SetWriteDeadline(time.Time{}) }()
		return WriteServerFrame(clientConn, opcode, payload)
	}

	var lastActivity atomic.Int64
	lastActivity.Store(time.Now().UnixNano())

	done := make(chan struct{}, 2)

	// Idle watchdog
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-idleCtx.Done():
				return
			case <-ticker.C:
				if time.Since(time.Unix(0, lastActivity.Load())) >= ptyIdleTimeout {
					_ = sendFrame(0x8, nil)
					cancelIdle()
					return
				}
			}
		}
	}()

	// Client -> PTY
	go func() {
		defer func() { done <- struct{}{} }()
		reader := bufio.NewReader(clientRW.Reader)
		for {
			op, data, readErr := ReadMaskedClientFrame(reader)
			if readErr != nil || op == 0x8 {
				return
			}
			lastActivity.Store(time.Now().UnixNano())
			if op == 0x9 {
				if err := sendFrame(0xA, data); err != nil {
					return
				}
				continue
			}
			if op == 0x1 {
				if cols, rows, ok := parseResizeMessage(data); ok {
					_ = pty.Setsize(ptmx, &pty.Winsize{Rows: rows, Cols: cols})
					continue
				}
			}
			if len(data) > 0 && (op == 0x1 || op == 0x2) {
				if _, wErr := ptmx.Write(data); wErr != nil {
					return
				}
			}
		}
	}()

	// PTY -> Client
	go func() {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, ptyReadBufSize)
		for {
			n, readErr := ptmx.Read(buf)
			if n > 0 {
				lastActivity.Store(time.Now().UnixNano())
				if wErr := sendFrame(0x2, buf[:n]); wErr != nil {
					return
				}
			}
			if readErr != nil {
				_ = sendFrame(0x8, nil)
				return
			}
		}
	}()

	select {
	case <-idleCtx.Done():
	case <-done:
	}
	return nil
}
