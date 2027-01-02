package console

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestIsPTYEnabled(t *testing.T) {
	t.Setenv("SPARKVE_PTY_ENABLED", "0")
	if IsPTYEnabled() {
		t.Fatal("expected IsPTYEnabled() false when SPARKVE_PTY_ENABLED=0")
	}

	t.Setenv("SPARKVE_PTY_ENABLED", "1")
	got := IsPTYEnabled()
	want := runtime.GOOS == "linux"
	if got != want {
		t.Fatalf("expected IsPTYEnabled()=%t on %s, got %t", want, runtime.GOOS, got)
	}
}

func TestParseResizeMessage(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantCols uint16
		wantRows uint16
		wantOK   bool
	}{
		{
			name:     "valid",
			input:    `{"type":"resize","cols":120,"rows":40}`,
			wantCols: 120,
			wantRows: 40,
			wantOK:   true,
		},
		{
			name:     "clamp-low",
			input:    `{"type":"resize","cols":2,"rows":1}`,
			wantCols: ptyMinCols,
			wantRows: ptyMinRows,
			wantOK:   true,
		},
		{
			name:     "clamp-high",
			input:    `{"type":"resize","cols":999,"rows":999}`,
			wantCols: ptyMaxCols,
			wantRows: ptyMaxRows,
			wantOK:   true,
		},
		{
			name:   "missing-dims",
			input:  `{"type":"resize"}`,
			wantOK: false,
		},
		{
			name:   "missing-rows",
			input:  `{"type":"resize","cols":80}`,
			wantOK: false,
		},
		{
			name:   "malformed-json",
			input:  `{"type":"resize","cols":80`,
			wantOK: false,
		},
		{
			name:   "non-resize-type",
			input:  `{"type":"ping","cols":80,"rows":24}`,
			wantOK: false,
		},
		{
			name:   "plain-shell-input",
			input:  "ls -la\n",
			wantOK: false,
		},
		{
			name:   "oversized-payload",
			input:  `{"type":"resize","cols":80,"rows":24,"pad":"` + strings.Repeat("a", 300) + `"}`,
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cols, rows, ok := parseResizeMessage([]byte(tc.input))
			if ok != tc.wantOK || cols != tc.wantCols || rows != tc.wantRows {
				t.Fatalf("parseResizeMessage(%q) = (%d, %d, %t), want (%d, %d, %t)",
					tc.input, cols, rows, ok, tc.wantCols, tc.wantRows, tc.wantOK)
			}
		})
	}
}

func TestBuildMinimalPTYEnvDefaultHome(t *testing.T) {
	t.Setenv("HOME", "")
	env := buildMinimalPTYEnv()
	wantHome := "HOME=/var/lib/sparkve"
	if os.Geteuid() == 0 {
		wantHome = "HOME=/root"
	}
	if !slices.Contains(env, wantHome) {
		t.Fatalf("expected %q in env, got %v", wantHome, env)
	}

	t.Setenv("HOME", "relative/path")
	envRel := buildMinimalPTYEnv()
	if !slices.Contains(envRel, wantHome) {
		t.Fatalf("expected fallback %q for relative HOME, got %v", wantHome, envRel)
	}

	t.Setenv("HOME", "/var/lib/sparkve/custom")
	envCustom := buildMinimalPTYEnv()
	if !slices.Contains(envCustom, "HOME=/var/lib/sparkve/custom") {
		t.Fatalf("expected custom HOME preserved, got %v", envCustom)
	}
}

func TestEnsurePTYRCFileLoadsBashCompletion(t *testing.T) {
	dir := t.TempDir()
	rcPath, err := ensurePTYRCFile(dir)
	if err != nil {
		t.Fatalf("ensurePTYRCFile failed: %v", err)
	}
	info, err := os.Stat(rcPath)
	if err != nil {
		t.Fatalf("stat rcfile: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on rcfile, got %o", info.Mode().Perm())
	}
	data, err := os.ReadFile(rcPath)
	if err != nil {
		t.Fatalf("read rcfile: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "/usr/share/bash-completion/bash_completion") || !strings.Contains(content, "completion-ignore-case on") {
		t.Fatalf("expected bash-completion loader in rcfile, got %s", content)
	}
	if _, err := ensurePTYRCFile("relative/dir"); err == nil {
		t.Fatal("expected relative PTY home directory rejection")
	}
}
