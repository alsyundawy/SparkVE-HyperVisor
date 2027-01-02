// sparkved-helper is the minimal privileged RPC daemon serving strictly allowlisted
// host operations to the unprivileged sparkved control plane over a SO_PEERCRED-verified
// Unix domain socket (root:sparkve, 0750 dir / 0660 socket).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/sdnotify"
)

const (
	maxConcurrentConns = 64
	connDeadline       = 15 * time.Second
	maxResultBytes     = helperproto.MaxMessageBytes - 4096
)

type peerVerifier func(conn net.Conn, allowedUIDs map[uint32]bool) (uint32, error)

type helperServer struct {
	logger      *log.Logger
	allowedUIDs map[uint32]bool
	verifyPeer  peerVerifier

	subsysMu map[string]*sync.Mutex

	ksmSysfsRoot string
	backupRoots  []string
	dockerSock   string
	podmanSock   string
	vagrantAllow []string

	vagrantCache *orchCache
	connSem      chan struct{}
}

func newHelperServer(logger *log.Logger, allowedUIDs map[uint32]bool) *helperServer {
	if logger == nil {
		logger = log.New(os.Stderr, "[sparkved-helper] ", log.LstdFlags|log.LUTC)
	}
	subsystems := []string{
		"network", "firewall", "sdn", "lxc", "migrate",
		"storage", "backup", "smart", "systemd", "ceph",
		"orch", "ksm", "apt",
	}
	locks := make(map[string]*sync.Mutex, len(subsystems))
	for _, name := range subsystems {
		locks[name] = &sync.Mutex{}
	}
	return &helperServer{
		logger:       logger,
		allowedUIDs:  allowedUIDs,
		verifyPeer:   verifyPeerCred,
		subsysMu:     locks,
		backupRoots:  resolveBackupRoots(),
		dockerSock:   defaultDockerSocket,
		podmanSock:   defaultPodmanSocket,
		vagrantAllow: resolveVagrantAllowlist(),
		vagrantCache: newOrchCache(orchCacheTTL),
		connSem:      make(chan struct{}, maxConcurrentConns),
	}
}

func resolveSocketPath() (string, error) {
	sock := strings.TrimSpace(os.Getenv("SPARKVE_HELPER_SOCKET"))
	if sock == "" {
		sock = helperproto.SocketPath
	}
	if !filepath.IsAbs(sock) || filepath.Clean(sock) != sock || strings.ContainsRune(sock, 0) {
		return "", fmt.Errorf("invalid helper socket path %q", sock)
	}
	dir := filepath.Dir(sock)
	if dir == "/" || dir == "." {
		return "", fmt.Errorf("helper socket must reside in a dedicated directory, got %q", sock)
	}
	return sock, nil
}

func resolveAllowedUIDs(logger *log.Logger) (map[uint32]bool, int, error) {
	allowed := map[uint32]bool{0: true}
	sparkveGID := -1

	if u, err := user.Lookup("sparkve"); err == nil {
		uid, parseErr := strconv.ParseUint(u.Uid, 10, 32)
		if parseErr != nil {
			return nil, -1, fmt.Errorf("parse sparkve uid %q: %w", u.Uid, parseErr)
		}
		allowed[uint32(uid)] = true
		if gid, gErr := strconv.ParseInt(u.Gid, 10, 32); gErr == nil && gid >= 0 {
			sparkveGID = int(gid)
		}
	}

	if envUID := strings.TrimSpace(os.Getenv("SPARKVE_HELPER_ALLOWED_UID")); envUID != "" {
		uid, err := strconv.ParseUint(envUID, 10, 32)
		if err != nil {
			return nil, -1, fmt.Errorf("invalid SPARKVE_HELPER_ALLOWED_UID %q: %w", envUID, err)
		}
		allowed[uint32(uid)] = true
	}

	if len(allowed) == 1 && logger != nil {
		logger.Printf("warning: sparkve user not found and SPARKVE_HELPER_ALLOWED_UID unset; only UID 0 allowed")
	}
	return allowed, sparkveGID, nil
}

func prepareSocketDir(sockPath string, sparkveGID int) error {
	dir := filepath.Dir(sockPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	// #nosec G302 -- intentional 0750 directory owned by root:sparkve for helper IPC.
	if err := os.Chmod(dir, 0o750); err != nil {
		return fmt.Errorf("chmod %s: %w", dir, err)
	}
	if os.Geteuid() == 0 && sparkveGID >= 0 {
		if err := os.Chown(dir, 0, sparkveGID); err != nil {
			return fmt.Errorf("chown dir %s: %w", dir, err)
		}
	}
	if info, err := os.Lstat(sockPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("refusing to replace non-socket path %s", sockPath)
		}
		if err := os.Remove(sockPath); err != nil {
			return fmt.Errorf("remove stale socket %s: %w", sockPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat socket %s: %w", sockPath, err)
	}
	return nil
}

func listenHelperSocket(sockPath string, sparkveGID int) (net.Listener, error) {
	if err := prepareSocketDir(sockPath, sparkveGID); err != nil {
		return nil, err
	}
	oldMask := syscall.Umask(0o007)
	ln, err := net.Listen("unix", sockPath)
	syscall.Umask(oldMask)
	if err != nil {
		return nil, fmt.Errorf("listen unix %s: %w", sockPath, err)
	}
	// #nosec G302 -- intentional 0660 Unix socket owned by root:sparkve for privileged helper IPC.
	if err := os.Chmod(sockPath, 0o660); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, fmt.Errorf("chmod socket %s: %w", sockPath, err)
	}
	if os.Geteuid() == 0 && sparkveGID >= 0 {
		if err := os.Chown(sockPath, 0, sparkveGID); err != nil {
			_ = ln.Close()
			_ = os.Remove(sockPath)
			return nil, fmt.Errorf("chown socket %s: %w", sockPath, err)
		}
	}
	return ln, nil
}

func (s *helperServer) serve(ctx context.Context, ln net.Listener) error {
	var wg sync.WaitGroup
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				wg.Wait()
				return nil
			}
			s.logger.Printf("accept error: %v", err)
			continue
		}

		select {
		case s.connSem <- struct{}{}:
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				defer func() { <-s.connSem }()
				s.handleConn(ctx, c)
			}(conn)
		default:
			s.logger.Printf("rejecting connection: max concurrency (%d) reached", maxConcurrentConns)
			_ = conn.Close()
		}
	}
}

func methodTimeout(method string) time.Duration {
	switch helperproto.Method(method) {
	case helperproto.MethodNetworkApply,
		helperproto.MethodFirewallApply,
		helperproto.MethodSDNApply,
		helperproto.MethodLXCExec,
		helperproto.MethodLXCUsernsExec,
		helperproto.MethodStorageMount:
		return 75 * time.Second
	case helperproto.MethodVirtV2VRun:
		return 11 * time.Minute
	case helperproto.MethodAPTApply:
		return 6 * time.Minute
	default:
		return connDeadline
	}
}

func (s *helperServer) handleConn(baseCtx context.Context, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	start := time.Now()
	_ = conn.SetDeadline(time.Now().Add(connDeadline))

	peerUID, err := s.verifyPeer(conn, s.allowedUIDs)
	if err != nil {
		s.logger.Printf("peer rejected uid=%d err=%v", peerUID, err)
		return
	}

	var req helperproto.Request
	if err := helperproto.DecodeStrict(conn, &req); err != nil {
		s.logger.Printf("invalid frame peer_uid=%d err=%v", peerUID, err)
		s.writeResponse(conn, errResponse("", "INVALID_FRAME", "invalid or oversized helper RPC frame"))
		return
	}
	if err := req.Validate(); err != nil {
		code := "INVALID_REQUEST"
		if errors.Is(err, helperproto.ErrMethodNotAllowed) {
			code = "METHOD_NOT_ALLOWED"
		}
		s.logger.Printf("rejected request id=%q peer_uid=%d method=%q code=%s err=%v", req.ID, peerUID, req.Method, code, err)
		s.writeResponse(conn, errResponse(req.ID, code, err.Error()))
		return
	}

	timeout := methodTimeout(string(req.Method))
	_ = conn.SetDeadline(time.Now().Add(timeout))
	callTimeout := timeout - time.Second
	if callTimeout <= 0 {
		callTimeout = timeout
	}
	callCtx, cancel := context.WithTimeout(baseCtx, callTimeout)
	defer cancel()

	resp := s.dispatch(callCtx, req)
	s.writeResponse(conn, resp)
	s.logger.Printf("id=%s peer_uid=%d method=%s ok=%t code=%s dur=%s",
		req.ID, peerUID, req.Method, resp.OK, resp.Code, time.Since(start).Truncate(time.Millisecond))
}

func (s *helperServer) writeResponse(conn net.Conn, resp helperproto.Response) {
	raw, err := json.Marshal(resp)
	if err != nil {
		fallback, _ := json.Marshal(errResponse(resp.ID, "INTERNAL", "failed to marshal helper response"))
		_, _ = conn.Write(append(fallback, '\n'))
		return
	}
	if len(raw) > helperproto.MaxMessageBytes {
		oversize, _ := json.Marshal(errResponse(resp.ID, "RESPONSE_TOO_LARGE", "helper response exceeded maximum frame size"))
		_, _ = conn.Write(append(oversize, '\n'))
		return
	}
	_, _ = conn.Write(append(raw, '\n'))
}

func okResponse(id string, result any) helperproto.Response {
	var raw json.RawMessage
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return errResponse(id, "INTERNAL", "failed to encode result")
		}
		if len(b) > maxResultBytes {
			return errResponse(id, "RESPONSE_TOO_LARGE", "helper result exceeded maximum frame size")
		}
		raw = b
	}
	return helperproto.Response{
		Version: helperproto.ProtocolVersion,
		ID:      id,
		OK:      true,
		Result:  raw,
	}
}

func errResponse(id, code, msg string) helperproto.Response {
	return helperproto.Response{
		Version: helperproto.ProtocolVersion,
		ID:      id,
		OK:      false,
		Code:    code,
		Error:   msg,
	}
}

func main() {
	logger := log.New(os.Stderr, "[sparkved-helper] ", log.LstdFlags|log.LUTC)
	sockPath, err := resolveSocketPath()
	if err != nil {
		logger.Fatalf("socket configuration error: %v", err)
	}
	allowedUIDs, sparkveGID, err := resolveAllowedUIDs(logger)
	if err != nil {
		logger.Fatalf("peer allowlist error: %v", err)
	}
	ln, err := listenHelperSocket(sockPath, sparkveGID)
	if err != nil {
		logger.Fatalf("failed to bind helper socket: %v", err)
	}
	defer func() {
		_ = ln.Close()
		if info, statErr := os.Lstat(sockPath); statErr == nil && info.Mode()&os.ModeSocket != 0 {
			_ = os.Remove(sockPath)
		}
	}()

	srv := newHelperServer(logger, allowedUIDs)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if wdInterval, ok := sdnotify.WatchdogInterval(); ok {
		go func() {
			ticker := time.NewTicker(wdInterval / 2)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_ = sdnotify.Watchdog()
				}
			}
		}()
	}
	_ = sdnotify.Ready()
	_ = sdnotify.Status("serving helper RPC socket")

	logger.Printf("listening on %s (allowed_uid_count=%d)", sockPath, len(allowedUIDs))
	if err := srv.serve(ctx, ln); err != nil {
		logger.Fatalf("server exited with error: %v", err)
	}
	_ = sdnotify.Stopping()
	logger.Printf("shutdown complete")
}
