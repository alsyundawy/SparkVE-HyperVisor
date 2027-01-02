// Package helperclient connects the unprivileged sparkved control plane to
// sparkved-helper over its isolated root:sparkve Unix domain socket.
package helperclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/helperproto"
)

const defaultTimeout = 10 * time.Second

// ErrHelperUnavailable indicates the privileged helper socket is absent or unreachable.
var ErrHelperUnavailable = errors.New("sparkved-helper socket unavailable")

// Client sends strictly allowlisted JSON RPC frames to sparkved-helper.
type Client struct {
	socketPath string
	timeout    time.Duration
}

// New constructs a Client targeting socketPath (defaults to SPARKVE_HELPER_SOCKET or SocketPath).
func New(socketPath string, timeout time.Duration) *Client {
	if strings.TrimSpace(socketPath) == "" {
		socketPath = strings.TrimSpace(os.Getenv("SPARKVE_HELPER_SOCKET"))
	}
	if socketPath == "" {
		socketPath = helperproto.SocketPath
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &Client{socketPath: socketPath, timeout: timeout}
}

// SocketPath returns the configured Unix socket path.
func (c *Client) SocketPath() string {
	return c.socketPath
}

// Call executes a single allowlisted RPC operation and decodes the JSON result into out (optional).
func (c *Client) Call(ctx context.Context, method helperproto.Method, params, out any) error {
	if !helperproto.IsAllowedMethod(method) {
		return fmt.Errorf("%w: %q", helperproto.ErrMethodNotAllowed, method)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	subCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("marshal helper params: %w", err)
		}
		if len(b) > helperproto.MaxMessageBytes {
			return errors.New("helper request exceeds maximum message size")
		}
		rawParams = b
	}

	reqID, err := randomReqID()
	if err != nil {
		return err
	}
	req := helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      reqID,
		Method:  method,
		Params:  rawParams,
	}
	if err := req.Validate(); err != nil {
		return err
	}
	frame, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal helper request: %w", err)
	}
	frame = append(frame, '\n')

	dialer := net.Dialer{}
	conn, err := dialer.DialContext(subCtx, "unix", c.socketPath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrHelperUnavailable, err)
	}
	defer func() { _ = conn.Close() }()

	if deadline, ok := subCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(frame); err != nil {
		return fmt.Errorf("write helper request: %w", err)
	}
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}

	var resp helperproto.Response
	if err := helperproto.DecodeStrict(conn, &resp); err != nil {
		return fmt.Errorf("decode helper response: %w", err)
	}
	if resp.ID != reqID {
		return errors.New("helper response id mismatch")
	}
	if !resp.OK {
		if resp.Error != "" {
			return fmt.Errorf("helper RPC %s failed (%s): %s", method, resp.Code, resp.Error)
		}
		return fmt.Errorf("helper RPC %s failed (%s)", method, resp.Code)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := helperproto.DecodeStrict(bytes.NewReader(resp.Result), out); err != nil {
			return fmt.Errorf("decode helper result: %w", err)
		}
	}
	return nil
}

func randomReqID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "rpc-" + hex.EncodeToString(buf[:]), nil
}
