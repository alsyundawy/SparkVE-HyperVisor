package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/helperproto"
)

func TestDispatchRejectsDisallowedAndUnknownFields(t *testing.T) {
	srv := newHelperServer(nil, map[uint32]bool{0: true})
	srv.verifyPeer = func(_ net.Conn, _ map[uint32]bool) (uint32, error) { return 0, nil }

	clientConn, serverConn := net.Pipe()
	defer func() { _ = clientConn.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.handleConn(context.Background(), serverConn)
	}()

	// Unknown top-level field ("actor") must be rejected by DecodeStrict.
	if _, err := clientConn.Write([]byte(`{"version":"1","id":"r1","method":"smart.probe","actor":"root"}` + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	var resp helperproto.Response
	if err := json.NewDecoder(clientConn).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.OK || resp.Code != "INVALID_FRAME" {
		t.Fatalf("expected INVALID_FRAME for unknown actor field, got %+v", resp)
	}
	<-done

	// Non-allowlisted method must be rejected.
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "r2",
		Method:  helperproto.Method("shell.exec"),
	})
	if resp.OK || resp.Code != "METHOD_NOT_ALLOWED" {
		t.Fatalf("expected METHOD_NOT_ALLOWED, got %+v", resp)
	}
}

func TestDockerOrchProbeAllowlistAndRedaction(t *testing.T) {
	validID := "0123456789abcdef01234567"
	allowed := []struct {
		path, container, want string
	}{
		{"", "", "/info"},
		{"", validID, "/containers/" + validID + "/json"},
		{"/info", "", "/info"},
		{"/containers/json", "", "/containers/json"},
		{"/containers/json?all=true", "", "/containers/json?all=true"},
		{"/containers/" + validID + "/json", "", "/containers/" + validID + "/json"},
		{"/containers/" + validID + "/stats?stream=false", "", "/containers/" + validID + "/stats?stream=false"},
		{"/swarm", "", "/swarm"},
		{"/nodes", "", "/nodes"},
		{"/system/df", "", "/system/df"},
		{"/images/json", "", "/images/json"},
	}
	for _, tc := range allowed {
		got, err := validateDockerProbePath(tc.path, tc.container)
		if err != nil || got != tc.want {
			t.Fatalf("validateDockerProbePath(%q, %q) = (%q, %v), want (%q, nil)", tc.path, tc.container, got, err, tc.want)
		}
	}

	rejected := []struct{ path, container string }{
		{"/containers/" + validID + "/exec", ""},
		{"/containers/" + validID + "/archive?path=/etc/passwd", ""},
		{"/containers/" + validID + "/stats", ""},
		{"/containers/" + validID + "/stats?stream=true", ""},
		{"/containers/nothexname/json", ""},
		{"/containers/1234/json", ""},
		{"/containers/../info", ""},
		{"/info?foo=bar", ""},
		{"/containers/create", ""},
		{"/images/json?filters=%7B%7D", ""},
		{"/containers/" + validID + "/json", "abcdef0123456789abcdef01"},
	}
	for _, tc := range rejected {
		if got, err := validateDockerProbePath(tc.path, tc.container); err == nil {
			t.Fatalf("expected rejection for (%q, %q), got %q", tc.path, tc.container, got)
		}
	}

	// Spin up a fake Unix-socket docker daemon returning Config.Env and sensitive labels.
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer func() { _ = ln.Close() }()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /containers/"+validID+"/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"Id": "` + validID + `",
			"Config": {
				"Image": "nginx:1.27",
				"Env": ["DB_PASSWORD=supersecret", "API_TOKEN=tok123"],
				"Labels": {
					"com.docker.compose.project": "web",
					"app.api_token": "secret",
					"auth.key": "priv"
				}
			},
			"ContainerConfig": {
				"Env": ["LEGACY=secret"]
			}
		}`))
	})
	httpSrv := &http.Server{Handler: mux}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() { _ = httpSrv.Close() }()

	srv := newHelperServer(nil, map[uint32]bool{0: true})
	srv.dockerSock = sock

	params, _ := json.Marshal(helperproto.OrchProbeParams{
		Kind: "docker",
		Path: "/containers/" + validID + "/json",
	})
	resp := srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "orch-1",
		Method:  helperproto.MethodOrchProbe,
		Params:  params,
	})
	if !resp.OK {
		t.Fatalf("expected ok response, got %+v", resp)
	}
	body := string(resp.Result)
	for _, leaked := range []string{"DB_PASSWORD", "supersecret", "API_TOKEN", "tok123", "LEGACY", "app.api_token", "auth.key"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("sensitive value %q leaked in redacted orch.probe output: %s", leaked, body)
		}
	}
	if !strings.Contains(body, "nginx:1.27") || !strings.Contains(body, "com.docker.compose.project") {
		t.Fatalf("expected benign fields preserved, got: %s", body)
	}
}

func TestVagrantAllowlistAndPathStripping(t *testing.T) {
	allowDir := t.TempDir()
	inside := filepath.Join(allowDir, "home")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := validateVagrantHome(inside, []string{allowDir}); err != nil {
		t.Fatalf("expected allowed VAGRANT_HOME, got %v", err)
	}
	if _, err := validateVagrantHome("/root/.vagrant.d", []string{allowDir}); err == nil {
		t.Fatal("expected /root/.vagrant.d rejection")
	}
	if _, err := validateVagrantHome("", []string{allowDir}); err == nil {
		t.Fatal("expected empty VAGRANT_HOME rejection")
	}

	stripped := stripAbsoluteHostPaths("id1 virtualbox running /home/alice/vms/dev\nurl=https://example.com/a")
	if strings.Contains(stripped, "/home/alice/vms/dev") {
		t.Fatalf("expected host path stripped, got %q", stripped)
	}
	if !strings.Contains(stripped, "https://example.com/a") {
		t.Fatalf("expected URL preserved, got %q", stripped)
	}
}

func TestCephRBDInputValidation(t *testing.T) {
	good := []helperproto.CephRBDParams{
		{Action: "ls", Pool: "sparkve-rbd"},
		{Action: "create", Pool: "sparkve-rbd", Image: "vm-100-disk-0", SizeMB: 10240},
		{Action: "rm", Pool: "sparkve-rbd", Image: "vm-100-disk-0"},
		{Action: "info", Pool: "sparkve-rbd", Image: "vm-100-disk-0"},
	}
	for _, tc := range good {
		if err := validateCephRBDParams(tc); err != nil {
			t.Fatalf("expected valid params %+v, got %v", tc, err)
		}
	}

	bad := []helperproto.CephRBDParams{
		{Action: "ls", Pool: "../evil"},
		{Action: "ls", Pool: "pool;id"},
		{Action: "ls", Pool: "sparkve-rbd", Image: "unexpected"},
		{Action: "create", Pool: "sparkve-rbd", Image: "bad;cmd", SizeMB: 1024},
		{Action: "create", Pool: "sparkve-rbd", Image: "vm-100", SizeMB: 0},
		{Action: "create", Pool: "sparkve-rbd", Image: "vm-100", SizeMB: 65536*1024 + 1},
		{Action: "rm", Pool: "sparkve-rbd", Image: "../escape"},
		{Action: "rm", Pool: "sparkve-rbd", Image: "vm-100", SizeMB: 10},
		{Action: "purge", Pool: "sparkve-rbd", Image: "vm-100"},
	}
	for _, tc := range bad {
		if err := validateCephRBDParams(tc); err == nil {
			t.Fatalf("expected rejection for %+v", tc)
		}
	}
}

func TestKSMSetBoundsAndBackupBrowseConfinement(t *testing.T) {
	ksmDir := t.TempDir()
	for name, val := range map[string]string{
		"run":             "0\n",
		"pages_to_scan":   "64\n",
		"sleep_millisecs": "20\n",
	} {
		if err := os.WriteFile(filepath.Join(ksmDir, name), []byte(val), 0o600); err != nil {
			t.Fatalf("write ksm file: %v", err)
		}
	}

	srv := newHelperServer(nil, map[uint32]bool{0: true})
	srv.ksmSysfsRoot = ksmDir

	badKSM, _ := json.Marshal(helperproto.KSMParams{Run: 1, PagesToScan: 999999, SleepMillisecs: 20})
	resp := srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "ksm-bad",
		Method:  helperproto.MethodKSMSet,
		Params:  badKSM,
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT for out-of-bounds KSM, got %+v", resp)
	}

	okKSM, _ := json.Marshal(helperproto.KSMParams{Run: 1, PagesToScan: 200, SleepMillisecs: 25})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "ksm-ok",
		Method:  helperproto.MethodKSMSet,
		Params:  okKSM,
	})
	if !resp.OK {
		t.Fatalf("expected valid KSM apply, got %+v", resp)
	}

	// Backup browse confinement via os.OpenRoot.
	backupDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(backupDir, "vm-100.zst"), []byte("data"), 0o600); err != nil {
		t.Fatalf("write backup: %v", err)
	}
	srv.backupRoots = []string{backupDir}

	escParams, _ := json.Marshal(map[string]string{"root": backupDir, "relPath": "../etc"})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "bk-esc",
		Method:  helperproto.MethodBackupFileBrowse,
		Params:  escParams,
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected traversal rejection, got %+v", resp)
	}

	wrongRoot, _ := json.Marshal(map[string]string{"root": "/etc", "relPath": "."})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "bk-root",
		Method:  helperproto.MethodBackupFileBrowse,
		Params:  wrongRoot,
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected disallowed root rejection, got %+v", resp)
	}

	goodBk, _ := json.Marshal(map[string]string{"root": backupDir, "relPath": ""})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "bk-ok",
		Method:  helperproto.MethodBackupFileBrowse,
		Params:  goodBk,
	})
	if !resp.OK || !strings.Contains(string(resp.Result), "vm-100.zst") {
		t.Fatalf("expected backup listing containing vm-100.zst, got %+v", resp)
	}

	// Stub validation rejects /tmp paths for virtv2v.run.
	tmpStub, _ := json.Marshal(map[string]string{"ovaPath": "/tmp/upload.ova"})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "v2v-tmp",
		Method:  helperproto.MethodVirtV2VRun,
		Params:  tmpStub,
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected /tmp rejection for virtv2v.run, got %+v", resp)
	}

	okStub, _ := json.Marshal(map[string]string{"ovaPath": "/var/lib/sparkve/imports/app.ova"})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "v2v-ok",
		Method:  helperproto.MethodVirtV2VRun,
		Params:  okStub,
	})
	if resp.OK || resp.Code != "APPLY_DISABLED" {
		t.Fatalf("expected APPLY_DISABLED fail-closed response, got %+v", resp)
	}
}

func TestMethodTimeout(t *testing.T) {
	cases := []struct {
		method helperproto.Method
		want   time.Duration
	}{
		{helperproto.MethodSmartProbe, 15 * time.Second},
		{helperproto.MethodCephStats, 15 * time.Second},
		{helperproto.MethodNetworkApply, 75 * time.Second},
		{helperproto.MethodFirewallApply, 75 * time.Second},
		{helperproto.MethodSDNApply, 75 * time.Second},
		{helperproto.MethodLXCExec, 75 * time.Second},
		{helperproto.MethodLXCUsernsExec, 75 * time.Second},
		{helperproto.MethodStorageMount, 75 * time.Second},
		{helperproto.MethodVirtV2VRun, 11 * time.Minute},
		{helperproto.MethodAPTApply, 6 * time.Minute},
	}
	for _, tc := range cases {
		if got := methodTimeout(string(tc.method)); got != tc.want {
			t.Fatalf("methodTimeout(%q) = %s, want %s", tc.method, got, tc.want)
		}
	}
}
