package main

import (
	"context"
	// #nosec G501 -- Format-mandated Proxmox VMA header checksum test fixture.
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sparkve/sparkved/internal/helperproto"
)

func buildSyntheticVMABytes(t *testing.T, cfgName, cfgText, devName string, devSize uint64) []byte {
	t.Helper()
	const (
		minHeaderSize     = 12288
		headerSize        = 12800
		blobOff           = 12288
		blobSize          = 512
		md5Off            = 32
		md5End            = 48
		blobOffField      = 48
		blobSizeField     = 52
		headerSizeField   = 56
		configNamesOffset = 2044
		configDataOffset  = 3068
		devInfoOffset     = 4096
	)
	buf := make([]byte, headerSize)
	copy(buf[0:4], "VMA\x00")
	binary.BigEndian.PutUint32(buf[4:8], 1)
	copy(buf[8:24], []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	binary.BigEndian.PutUint64(buf[24:32], 1798780000)
	binary.BigEndian.PutUint32(buf[blobOffField:blobOffField+4], blobOff)
	binary.BigEndian.PutUint32(buf[blobSizeField:blobSizeField+4], blobSize)
	binary.BigEndian.PutUint32(buf[headerSizeField:headerSizeField+4], headerSize)

	blob := buf[blobOff : blobOff+blobSize]
	cursor := uint32(1)
	writeBlob := func(payload string) uint32 {
		off := cursor
		b := append([]byte(payload), 0)
		if int(off)+2+len(b) > len(blob) {
			t.Fatalf("synthetic VMA blob overflow")
		}
		binary.LittleEndian.PutUint16(blob[off:off+2], uint16(len(b)))
		copy(blob[off+2:], b)
		cursor += uint32(2 + len(b))
		return off
	}

	nameOff := writeBlob(cfgName)
	dataOff := writeBlob(cfgText)
	devNameOff := writeBlob(devName)

	binary.BigEndian.PutUint32(buf[configNamesOffset:configNamesOffset+4], nameOff)
	binary.BigEndian.PutUint32(buf[configDataOffset:configDataOffset+4], dataOff)
	binary.BigEndian.PutUint32(buf[devInfoOffset:devInfoOffset+4], devNameOff)
	binary.BigEndian.PutUint64(buf[devInfoOffset+8:devInfoOffset+16], devSize)

	// #nosec G401 -- Format-mandated Proxmox VMA header checksum test fixture.
	sum := md5.Sum(buf)
	copy(buf[md5Off:md5End], sum[:])
	_ = minHeaderSize
	return buf
}

func TestVMAExtractPureGo(t *testing.T) {
	// Avoid /tmp so PrivateTmp boundary checks remain strictly enforced during Linux VM test runs.
	dir, err := os.MkdirTemp(".", ".sparkve-vma-test-*")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	absDir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("abs dir: %v", err)
	}
	fixture := buildSyntheticVMABytes(t, "qemu-server.conf", "cores: 4\nmemory: 8192", "drive-scsi0", 34359738368)
	if err := os.WriteFile(filepath.Join(absDir, "vzdump-qemu-100.vma"), fixture, 0o600); err != nil {
		t.Fatalf("write vma fixture: %v", err)
	}

	srv := newHelperServer(nil, map[uint32]bool{0: true})

	// Reject /tmp baseDir.
	tmpParams, _ := json.Marshal(map[string]string{"baseDir": "/tmp/backups", "filename": "vzdump-qemu-100.vma"})
	resp := srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "vma-tmp",
		Method:  helperproto.MethodVMAExtract,
		Params:  tmpParams,
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT for /tmp baseDir, got %+v", resp)
	}

	// Reject unknown fields.
	unkParams := json.RawMessage(`{"baseDir":"` + absDir + `","filename":"vzdump-qemu-100.vma","extra":true}`)
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "vma-unk",
		Method:  helperproto.MethodVMAExtract,
		Params:  unkParams,
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT for unknown field, got %+v", resp)
	}

	// Valid pure-Go inspection.
	okParams, _ := json.Marshal(map[string]string{"baseDir": absDir, "filename": "vzdump-qemu-100.vma"})
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "vma-ok",
		Method:  helperproto.MethodVMAExtract,
		Params:  okParams,
	})
	if !resp.OK {
		t.Fatalf("expected ok response for pure-Go vma.extract, got %+v", resp)
	}
	var parsed struct {
		PureGo      bool     `json:"pureGo"`
		ConfigNames []string `json:"configNames"`
		ConfigText  string   `json:"configText"`
		Devices     []struct {
			Name      string `json:"name"`
			SizeBytes uint64 `json:"sizeBytes"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(resp.Result, &parsed); err != nil {
		t.Fatalf("decode vma.extract result: %v", err)
	}
	if !parsed.PureGo || len(parsed.ConfigNames) != 1 || parsed.ConfigNames[0] != "qemu-server.conf" {
		t.Fatalf("unexpected config metadata: %+v", parsed)
	}
	if !strings.Contains(parsed.ConfigText, "cores: 4") || len(parsed.Devices) != 1 || parsed.Devices[0].Name != "drive-scsi0" || parsed.Devices[0].SizeBytes != 34359738368 {
		t.Fatalf("unexpected extracted VMA payload: %+v", parsed)
	}
}

func TestExecutorsStrictValidationAndApplyDisabledGate(t *testing.T) {
	t.Setenv("SPARKVE_HELPER_ENABLE_APPLY", "")
	srv := newHelperServer(nil, map[uint32]bool{0: true})

	invalidCases := []struct {
		name   string
		method helperproto.Method
		params string
	}{
		{"network-tmp", helperproto.MethodNetworkApply, `{"configPath":"/tmp/interfaces","dryRun":false}`},
		{"network-traversal", helperproto.MethodNetworkApply, `{"configPath":"/etc/network/../interfaces","dryRun":true}`},
		{"network-unknown", helperproto.MethodNetworkApply, `{"configPath":"/etc/network/interfaces","dryRun":true,"shell":"sh"}`},
		{"firewall-tmp", helperproto.MethodFirewallApply, `{"rulesetPath":"/tmp/nft.conf","dryRun":true}`},
		{"firewall-missing-backup", helperproto.MethodFirewallApply, `{"rulesetPath":"/etc/nftables.conf","dryRun":false}`},
		{"sdn-bad-backend", helperproto.MethodSDNApply, `{"backend":"bash","configPath":"/etc/sparkve/sdn.conf","dryRun":true}`},
		{"lxc-bad-name", helperproto.MethodLXCExec, `{"action":"start","name":"../ct1"}`},
		{"lxc-userns-bad-map", helperproto.MethodLXCUsernsExec, `{"name":"ct1","uidMap":"bad","gidMap":"0:100000:65536","command":"/usr/bin/id"}`},
		{"v2v-tmp", helperproto.MethodVirtV2VRun, `{"ovaPath":"/tmp/app.ova"}`},
		{"mount-tmp-target", helperproto.MethodStorageMount, `{"kind":"nfs","source":"198.51.100.1:/export","target":"/tmp/mnt"}`},
		{"apt-bad-pkg", helperproto.MethodAPTApply, `{"action":"install","packages":["nginx;id"]}`},
		{"apt-update-with-pkgs", helperproto.MethodAPTApply, `{"action":"update","packages":["nginx"]}`},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := srv.dispatch(context.Background(), helperproto.Request{
				Version: helperproto.ProtocolVersion,
				ID:      tc.name,
				Method:  tc.method,
				Params:  json.RawMessage(tc.params),
			})
			if tc.name == "firewall-missing-backup" {
				if resp.OK || resp.Code != "APPLY_DISABLED" {
					t.Fatalf("expected APPLY_DISABLED before backup check when gate unset, got %+v", resp)
				}
				return
			}
			if resp.OK || resp.Code != "INVALID_ARGUMENT" {
				t.Fatalf("expected INVALID_ARGUMENT for %s, got %+v", tc.name, resp)
			}
		})
	}

	disabledCases := []struct {
		name   string
		method helperproto.Method
		params string
	}{
		{"network-live", helperproto.MethodNetworkApply, `{"configPath":"/etc/network/interfaces","dryRun":false}`},
		{"firewall-live", helperproto.MethodFirewallApply, `{"rulesetPath":"/etc/nftables.conf","backupPath":"/var/lib/sparkve/nft.bak","dryRun":false}`},
		{"sdn", helperproto.MethodSDNApply, `{"backend":"ovs","configPath":"/etc/sparkve/sdn.conf","dryRun":false}`},
		{"lxc", helperproto.MethodLXCExec, `{"action":"start","name":"ct-101"}`},
		{"lxc-userns", helperproto.MethodLXCUsernsExec, `{"name":"ct-101","uidMap":"0:100000:65536","gidMap":"0:100000:65536","command":"/usr/bin/id"}`},
		{"v2v", helperproto.MethodVirtV2VRun, `{"ovaPath":"/var/lib/sparkve/imports/app.ova"}`},
		{"mount", helperproto.MethodStorageMount, `{"kind":"nfs","source":"198.51.100.10:/exports/vm","target":"/mnt/nfs-vm","dryRun":false}`},
		{"apt", helperproto.MethodAPTApply, `{"action":"install","packages":["qemu-guest-agent"],"dryRun":false}`},
	}
	for _, tc := range disabledCases {
		t.Run("disabled-"+tc.name, func(t *testing.T) {
			resp := srv.dispatch(context.Background(), helperproto.Request{
				Version: helperproto.ProtocolVersion,
				ID:      "dis-" + tc.name,
				Method:  tc.method,
				Params:  json.RawMessage(tc.params),
			})
			if resp.OK || resp.Code != "APPLY_DISABLED" {
				t.Fatalf("expected APPLY_DISABLED for %s, got %+v", tc.name, resp)
			}
		})
	}

	// Verify backupPath required when apply gate IS enabled.
	t.Setenv("SPARKVE_HELPER_ENABLE_APPLY", "1")
	resp := srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "fw-no-bak",
		Method:  helperproto.MethodFirewallApply,
		Params:  json.RawMessage(`{"rulesetPath":"/etc/nftables.conf","dryRun":false}`),
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT for live firewall.apply without backupPath, got %+v", resp)
	}
}

func TestNewHelperExecutorsSecurityGuards(t *testing.T) {
	// 1. OVS parser allows clean commands and blocks shell characters & unknown subcommands.
	cmds, err := parseOVSConfigCommands([]byte("# comment\n--may-exist add-br vmbr1\n--if-exists del-port vmbr1 tap1\n"))
	if err != nil || len(cmds) != 2 {
		t.Fatalf("expected 2 parsed OVS commands, got %v err=%v", cmds, err)
	}
	if _, err := parseOVSConfigCommands([]byte("add-br br0; id")); err == nil {
		t.Fatal("expected shell metachar rejection in OVS config")
	}
	if _, err := parseOVSConfigCommands([]byte("emer-reset")); err == nil {
		t.Fatal("expected disallowed subcommand rejection in OVS config")
	}

	// 2. WireGuard config enforces 0600 and rejects PreUp/PostUp shell hooks.
	dir, err := os.MkdirTemp(".", ".sparkve-wg-test-*")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	wgPath := filepath.Join(dir, "wg0.conf")
	goodWG := []byte("[Interface]\nPrivateKey = placeholder\nListenPort = 51820\n[Peer]\nPublicKey = placeholder\n")
	if err := os.WriteFile(wgPath, goodWG, 0o600); err != nil {
		t.Fatalf("write wg0.conf: %v", err)
	}
	info, err := os.Stat(wgPath)
	if err != nil {
		t.Fatalf("stat wg0.conf: %v", err)
	}
	if err := validateWireGuardConfig(goodWG, info); err != nil {
		t.Fatalf("expected valid 0600 wireguard config, got %v", err)
	}
	if err := os.Chmod(wgPath, 0o644); err != nil {
		t.Fatalf("chmod wg0.conf: %v", err)
	}
	info644, _ := os.Stat(wgPath)
	if err := validateWireGuardConfig(goodWG, info644); err == nil {
		t.Fatal("expected insecure permissions rejection for 0644 wg0.conf")
	}
	if err := validateWireGuardConfig([]byte("[Interface]\nPostUp = /bin/sh -c id\n"), info); err == nil {
		t.Fatal("expected PostUp shell hook rejection")
	}

	// 3. virt-v2v sourceUri allowlist.
	if !isAllowedV2VURI("vpx://vcenter.example/DC/host/vm1") || !isAllowedV2VURI("qemu+ssh://root@host/system") {
		t.Fatal("expected allowed v2v URI schemes to pass")
	}
	for _, badURI := range []string{"http://evil/x", "-o", "ssh://host/tmp/a", "esx://host/vm 1"} {
		if isAllowedV2VURI(badURI) {
			t.Fatalf("expected v2v URI %q rejected", badURI)
		}
	}

	// 4. lxc.usernsexec blocks shells/interpreters; storage.mount confines target & blocks suid/dev.
	t.Setenv("SPARKVE_HELPER_ENABLE_APPLY", "1")
	srv := newHelperServer(nil, map[uint32]bool{0: true})
	resp := srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "lxc-shell",
		Method:  helperproto.MethodLXCUsernsExec,
		Params:  json.RawMessage(`{"name":"ct1","uidMap":"0:100000:65536","gidMap":"0:100000:65536","command":"/bin/bash"}`),
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for shell in lxc.usernsexec, got %+v", resp)
	}
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "mnt-etc",
		Method:  helperproto.MethodStorageMount,
		Params:  json.RawMessage(`{"kind":"bind","source":"/var/lib/sparkve/src","target":"/etc/shadow","dryRun":true}`),
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for mount target outside allowed roots, got %+v", resp)
	}
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "mnt-suid",
		Method:  helperproto.MethodStorageMount,
		Params:  json.RawMessage(`{"kind":"nfs","source":"198.51.100.1:/exp","target":"/mnt/test","options":["suid"],"dryRun":true}`),
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for suid mount option, got %+v", resp)
	}
	// Comma-joined options must not smuggle suid/dev/exec past nosuid/nodev.
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "mnt-suid-comma",
		Method:  helperproto.MethodStorageMount,
		Params:  json.RawMessage(`{"kind":"nfs","source":"198.51.100.1:/exp","target":"/mnt/test","options":["nosuid","ro,suid"],"dryRun":true}`),
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for comma-joined suid override, got %+v", resp)
	}
	// Leading-zero host UID/GID 0 mapping must be blocked.
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "lxc-uid0-leading-zero",
		Method:  helperproto.MethodLXCUsernsExec,
		Params:  json.RawMessage(`{"name":"ct1","uidMap":"0:00:1","gidMap":"0:100000:65536","command":"/usr/bin/id"}`),
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for leading-zero host UID 0, got %+v", resp)
	}
	// Live firewall.apply backupPath must stay inside /var/backups/sparkve/.
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "fw-bad-bak-dir",
		Method:  helperproto.MethodFirewallApply,
		Params:  json.RawMessage(`{"rulesetPath":"/etc/nftables.conf","backupPath":"/etc/shadow","dryRun":false}`),
	})
	if resp.OK || resp.Code != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for firewall backupPath outside /var/backups/sparkve/, got %+v", resp)
	}
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "v2v-no-out",
		Method:  helperproto.MethodVirtV2VRun,
		Params:  json.RawMessage(`{"ovaPath":"/var/lib/sparkve/imports/app.ova","dryRun":false}`),
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT when live virtv2v.run lacks outStorage, got %+v", resp)
	}
	resp = srv.dispatch(context.Background(), helperproto.Request{
		Version: helperproto.ProtocolVersion,
		ID:      "v2v-bad-uri",
		Method:  helperproto.MethodVirtV2VRun,
		Params:  json.RawMessage(`{"sourceUri":"http://evil/a","vmName":"vm1","dryRun":true}`),
	})
	if resp.OK || resp.Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT for disallowed virtv2v URI scheme, got %+v", resp)
	}
}
