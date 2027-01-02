package support

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"strings"
	"testing"
)

func TestScrubSensitiveTextRedactsSecretsAndPreservesRFC1918(t *testing.T) {
	raw := strings.Join([]string{
		"Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.secretpayload.sig",
		"session=svs_live987654321 apikey=svk_topsecret12345 mesh=svm_cluster9999",
		"SPARKVE_MASTER_KEY=super-secret-master-key",
		`SPARKVE_SIGNING_KEY="quoted-signing-key"`,
		"DATABASE_URL=" + "postgres" + "://" + "sparkve" + ":PgPassw0rd!@203.0.113.42:5432/sparkve",
		"REPLICA_URL=" + "postgresql" + "://" + "rep" + ":ReplicaSecret@10.20.30.40:5432/sparkve",
		`{"password":"json-secret-value","peer":"192.168.10.5","upstream":"198.51.100.7"}`,
		"loopback=127.0.0.1 internal=172.16.4.9 pub=8.8.8.8 ext=1.1.1.1",
		"-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIPRINCESECRETKEYDATA\n-----END EC PRIVATE KEY-----",
	}, "\n")

	scrubbed := ScrubSensitiveText(raw)

	mustNotContain := []string{
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
		"secretpayload",
		"svs_live987654321",
		"svk_topsecret12345",
		"svm_cluster9999",
		"super-secret-master-key",
		"quoted-signing-key",
		"PgPassw0rd!",
		"ReplicaSecret",
		"json-secret-value",
		"203.0.113.42",
		"198.51.100.7",
		"8.8.8.8",
		"1.1.1.1",
		"MHcCAQEEIPRINCESECRETKEYDATA",
	}
	for _, secret := range mustNotContain {
		if strings.Contains(scrubbed, secret) {
			t.Errorf("secret/public IP leaked after scrubbing: %q\noutput:\n%s", secret, scrubbed)
		}
	}

	mustPreserve := []string{
		"10.20.30.40",
		"192.168.10.5",
		"127.0.0.1",
		"172.16.4.9",
	}
	for _, keep := range mustPreserve {
		if !strings.Contains(scrubbed, keep) {
			t.Errorf("expected RFC1918/loopback topology %q to be preserved\noutput:\n%s", keep, scrubbed)
		}
	}
}

func TestBuildBundlePureGoTarGzAndZeroLeaks(t *testing.T) {
	var buf bytes.Buffer
	sections := []Section{
		{
			Name:    "logs/sparkved.log",
			Content: []byte("connect " + "postgres" + "://" + "sparkve" + ":MyDBPass@10.0.0.2:5432/db remote=203.0.113.99 token=" + "svk_" + "abcd1234"),
		},
		{
			Name:    "env/runtime.txt",
			Content: []byte("SPARKVE_API_KEY=topsecretvalue\nNODE_IP=192.168.50.10\n"),
		},
	}

	manifest, err := BuildBundle(context.Background(), &buf, sections)
	if err != nil {
		t.Fatalf("BuildBundle error = %v", err)
	}
	if len(manifest.Entries) != 2 {
		t.Fatalf("manifest entries = %d, want 2", len(manifest.Entries))
	}

	gzr, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatalf("gzip.NewReader error = %v", err)
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	gotFiles := make(map[string]string)
	for {
		hdr, rErr := tr.Next()
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			t.Fatalf("tar.Next error = %v", rErr)
		}
		data, dErr := io.ReadAll(tr)
		if dErr != nil {
			t.Fatalf("read tar entry %q: %v", hdr.Name, dErr)
		}
		gotFiles[hdr.Name] = string(data)
	}

	logBody := gotFiles["logs/sparkved.log"]
	if strings.Contains(logBody, "MyDBPass") || strings.Contains(logBody, "203.0.113.99") || strings.Contains(logBody, "svk_abcd1234") {
		t.Fatalf("secrets leaked inside tarball log entry: %q", logBody)
	}
	if !strings.Contains(logBody, "10.0.0.2") {
		t.Fatalf("RFC1918 DB IP should remain in tarball log entry: %q", logBody)
	}
	envBody := gotFiles["env/runtime.txt"]
	if strings.Contains(envBody, "topsecretvalue") || !strings.Contains(envBody, "192.168.50.10") {
		t.Fatalf("unexpected env entry content: %q", envBody)
	}
}

func TestBuildBundleRejectsTraversalAndAbsolutePaths(t *testing.T) {
	badNames := []string{
		"",
		"../etc/passwd",
		"logs/../../secret",
		"/etc/shadow",
		`logs\evil.txt`,
		"./relative.txt",
		"logs//dup.txt",
		"logs/trailing/",
		"C:drive.txt",
	}
	for _, name := range badNames {
		var buf bytes.Buffer
		_, err := BuildBundle(context.Background(), &buf, []Section{{Name: name, Content: []byte("ok")}})
		if err == nil {
			t.Errorf("expected BuildBundle to reject member name %q", name)
		}
	}
}
