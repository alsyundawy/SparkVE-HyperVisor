package helperclient

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/helperproto"
)

func TestClientRejectsDisallowedMethod(t *testing.T) {
	c := New(filepath.Join(t.TempDir(), "missing.sock"), time.Second)
	err := c.Call(context.Background(), helperproto.Method("shell.exec"), nil, nil)
	if !errors.Is(err, helperproto.ErrMethodNotAllowed) {
		t.Fatalf("expected ErrMethodNotAllowed, got %v", err)
	}
}

func TestClientRoundTripUnixSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer func() { _ = ln.Close() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var req helperproto.Request
		if decErr := helperproto.DecodeStrict(conn, &req); decErr != nil {
			return
		}
		res, _ := json.Marshal(map[string]any{"healthy": true})
		resp, _ := json.Marshal(helperproto.Response{
			Version: helperproto.ProtocolVersion,
			ID:      req.ID,
			OK:      true,
			Result:  res,
		})
		_, _ = conn.Write(append(resp, '\n'))
	}()

	c := New(sock, 2*time.Second)
	var out struct {
		Healthy bool `json:"healthy"`
	}
	if err := c.Call(context.Background(), helperproto.MethodSmartProbe, map[string]string{}, &out); err != nil {
		t.Fatalf("call failed: %v", err)
	}
	if !out.Healthy {
		t.Fatalf("expected healthy=true, got false")
	}
	<-done
}

func TestClientUnavailableSocketSentinel(t *testing.T) {
	c := New(filepath.Join(t.TempDir(), "absent.sock"), time.Second)
	err := c.Call(context.Background(), helperproto.MethodCephStats, nil, nil)
	if !errors.Is(err, ErrHelperUnavailable) {
		t.Fatalf("expected ErrHelperUnavailable, got %v", err)
	}
}
