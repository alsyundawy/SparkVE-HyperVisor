// Package console — real confined Unix domain socket QEMU Guest Agent (QGA) JSON-RPC transport (HYP-04).
package console

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// DefaultQGASocketDir is libvirt's standard QEMU Guest Agent channel directory on Debian.
	DefaultQGASocketDir = "/var/lib/libvirt/qemu/channel/target"
	maxQGAResponseBytes = 64 * 1024
)

var validQGAID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

// ErrQGAUnavailable indicates no reachable QGA Unix socket exists for the requested VM.
var ErrQGAUnavailable = errors.New("QEMU Guest Agent socket not found for domain")

func isUnixSocket(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

func findQGASocketInDir(root, id string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", ErrQGAUnavailable
	}
	subdirMatch := ""
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			if name == id+".org.qemu.guest_agent.0" || name == id+".agent" {
				candidate := filepath.Join(root, name)
				if isUnixSocket(candidate) {
					return candidate, nil
				}
			}
			continue
		}
		if subdirMatch == "" && (name == id || strings.HasSuffix(name, "-"+id)) {
			candidate := filepath.Join(root, name, "org.qemu.guest_agent.0")
			if isUnixSocket(candidate) {
				subdirMatch = candidate
			}
		}
	}
	if subdirMatch != "" {
		return subdirMatch, nil
	}
	return "", ErrQGAUnavailable
}

// FindQGASocket safely locates a domain's QGA Unix socket under baseDir without traversal or symlink escape.
func FindQGASocket(baseDir, vmID string) (string, error) {
	id := strings.TrimSpace(vmID)
	if !validQGAID.MatchString(id) || strings.Contains(id, "..") {
		return "", errors.New("invalid domain identifier")
	}
	base := strings.TrimSpace(baseDir)
	if base == "" {
		base = DefaultQGASocketDir
	}
	root := filepath.Clean(base)
	if !filepath.IsAbs(root) || strings.Contains(root, "..") {
		return "", errors.New("invalid QGA socket base directory")
	}
	if err := ValidateBackendTarget("unix://" + filepath.Join(root, "probe")); err != nil {
		return "", err
	}
	return findQGASocketInDir(root, id)
}

// SendQGA transmits one allowlisted QGA frame over a confined Unix socket and decodes the JSON reply.
func SendQGA(ctx context.Context, socketPath string, cmd QGACommand) (json.RawMessage, error) {
	cleaned := filepath.Clean(strings.TrimSpace(socketPath))
	if err := ValidateBackendTarget("unix://" + cleaned); err != nil {
		return nil, err
	}
	info, err := os.Lstat(cleaned)
	if err != nil {
		return nil, ErrQGAUnavailable
	}
	if info.Mode()&os.ModeSocket == 0 {
		return nil, errors.New("target path is not a unix socket")
	}
	if len(cmd.Payload) == 0 {
		return nil, errors.New("empty QGA payload")
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", cleaned)
	if err != nil {
		return nil, ErrQGAUnavailable
	}
	defer func() { _ = conn.Close() }()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(4 * time.Second)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	frame := append(append([]byte(nil), cmd.Payload...), '\n')
	if _, err := conn.Write(frame); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(io.LimitReader(conn, maxQGAResponseBytes))
	line, err := reader.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(line) == 0 || !json.Valid(line) {
		return nil, errors.New("invalid JSON reply from QEMU guest agent")
	}
	return json.RawMessage(strings.TrimSpace(string(line))), nil
}
