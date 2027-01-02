package smartclient

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"

	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/smart"
)

func TestProbeHostDevicesViaHelper(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer func() { _ = ln.Close() }()
	t.Setenv("SPARKVE_HELPER_SOCKET", sock)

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
		if req.Method != helperproto.MethodSmartProbe {
			return
		}
		res, _ := json.Marshal([]smart.DiskHealth{{Device: "/dev/sda", Model: "SSD", Healthy: true}})
		resp, _ := json.Marshal(helperproto.Response{
			Version: helperproto.ProtocolVersion,
			ID:      req.ID,
			OK:      true,
			Result:  res,
		})
		_, _ = conn.Write(append(resp, '\n'))
	}()

	disks, err := ProbeHostDevicesViaHelper(context.Background())
	if err != nil || len(disks) != 1 || disks[0].Device != "/dev/sda" {
		t.Fatalf("unexpected helper smart probe result: err=%v disks=%+v", err, disks)
	}
	<-done
}
