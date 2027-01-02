package fence

import (
	"math"
	"strings"
	"testing"
)

func TestValidateCorosyncQuorumConfig(t *testing.T) {
	cases := []struct {
		name      string
		cfg       string
		wantErr   bool
		errSubstr string
	}{
		{
			name: "valid 2-node with qnetd ffsplit and two_node 0",
			cfg: `
quorum {
    provider: corosync_votequorum
    two_node: 0
    wait_for_all: 1
    device {
        model: net
        votes: 1
        net {
            host: 10.200.0.104
            port: 5403
            algorithm: ffsplit
            tls: required
        }
    }
}`,
		},
		{
			name: "valid qnetd with two_node absent and commented two_node 1",
			cfg: `
# two_node: 1
quorum {
    provider: corosync_votequorum
    # two_node: 1  <- disabled in favor of qdevice
    wait_for_all: 1
    device {
        model: net
        votes: 1
        net {
            host: "10.200.0.104" # witness #1
            algorithm: ffsplit
            tls: required
        }
    }
}`,
		},
		{
			name: "valid minimal device snippet",
			cfg:  `quorum { device { model: net } }`,
		},
		{
			name: "valid legacy two_node 1 without device",
			cfg: `
quorum {
    provider: corosync_votequorum
    two_node: 1
}`,
		},
		{
			name:      "reject two_node 1 with quorum.device",
			wantErr:   true,
			errSubstr: "two_node: 1 cannot be combined with quorum.device",
			cfg: `
quorum {
    provider: corosync_votequorum
    two_node: 1
    device {
        model: net
        net {
            host: 10.200.0.104
            algorithm: ffsplit
            tls: required
        }
    }
}`,
		},
		{
			name:      "reject two_node yes with quorum.device inline",
			wantErr:   true,
			errSubstr: "two_node: 1 cannot be combined with quorum.device",
			cfg:       `quorum { device { model: net }; two_node: yes }`,
		},
		{
			name:      "reject quoted two_node 1 across split quorum blocks",
			wantErr:   true,
			errSubstr: "two_node: 1 cannot be combined with quorum.device",
			cfg: `
quorum { two_node: "1" }
quorum { device { model: net } }`,
		},
		{
			name:      "reject non-net device model",
			wantErr:   true,
			errSubstr: "model must be 'net'",
			cfg:       `quorum { device { model: disk } }`,
		},
		{
			name:      "reject insecure tls mode",
			wantErr:   true,
			errSubstr: "tls must be 'required'",
			cfg:       `quorum { device { model: net; net { tls: off } } }`,
		},
		{
			name:      "reject non-ffsplit algorithm",
			wantErr:   true,
			errSubstr: "algorithm must be 'ffsplit'",
			cfg:       `quorum { device { model: net; net { algorithm: lms; tls: required } } }`,
		},
		{
			name:      "reject non-positive votes",
			wantErr:   true,
			errSubstr: "votes must be a positive integer",
			cfg:       `quorum { device { model: net; votes: 0 } }`,
		},
		{
			name:      "reject invalid two_node value",
			wantErr:   true,
			errSubstr: "invalid quorum.two_node",
			cfg:       `quorum { two_node: maybe }`,
		},
		{
			name:      "reject empty config",
			wantErr:   true,
			errSubstr: "empty",
			cfg:       "   \n\t  ",
		},
		{
			name:      "reject unbalanced opening brace",
			wantErr:   true,
			errSubstr: "unclosed block",
			cfg:       `quorum { device { model: net }`,
		},
		{
			name:      "reject unexpected closing brace",
			wantErr:   true,
			errSubstr: "unexpected '}'",
			cfg:       `quorum { two_node: 0 } }`,
		},
		{
			name:      "reject unterminated quote",
			wantErr:   true,
			errSubstr: "unterminated quote",
			cfg:       `quorum { device { model: "net } }`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCorosyncQuorumConfig(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.errSubstr)
				}
				if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
					t.Fatalf("expected error containing %q, got %q", tc.errSubstr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateWatchdogExclusivity(t *testing.T) {
	cases := []struct {
		name            string
		runtimeSec      int
		watchdogSvc     bool
		patroniWatchdog bool
		wantErr         bool
	}{
		{name: "none enabled", runtimeSec: 0, watchdogSvc: false, patroniWatchdog: false, wantErr: false},
		{name: "patroni exclusive", runtimeSec: 0, watchdogSvc: false, patroniWatchdog: true, wantErr: false},
		{name: "systemd exclusive", runtimeSec: 30, watchdogSvc: false, patroniWatchdog: false, wantErr: false},
		{name: "watchdog service exclusive", runtimeSec: 0, watchdogSvc: true, patroniWatchdog: false, wantErr: false},
		{name: "patroni plus systemd", runtimeSec: 30, watchdogSvc: false, patroniWatchdog: true, wantErr: true},
		{name: "patroni plus watchdog service", runtimeSec: 0, watchdogSvc: true, patroniWatchdog: true, wantErr: true},
		{name: "systemd plus watchdog service", runtimeSec: 15, watchdogSvc: true, patroniWatchdog: false, wantErr: true},
		{name: "all three enabled", runtimeSec: 30, watchdogSvc: true, patroniWatchdog: true, wantErr: true},
		{name: "negative systemd watchdog", runtimeSec: -1, watchdogSvc: false, patroniWatchdog: false, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWatchdogExclusivity(tc.runtimeSec, tc.watchdogSvc, tc.patroniWatchdog)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateNUTTiming(t *testing.T) {
	cases := []struct {
		name        string
		finalDelay  int
		maxShutdown int
		pgStop      int
		osBuffer    int
		wantErr     bool
	}{
		{name: "strictly greater by 1s", finalDelay: 481, maxShutdown: 300, pgStop: 120, osBuffer: 60, wantErr: false},
		{name: "ample headroom", finalDelay: 540, maxShutdown: 300, pgStop: 120, osBuffer: 60, wantErr: false},
		{name: "exact equality rejected", finalDelay: 480, maxShutdown: 300, pgStop: 120, osBuffer: 60, wantErr: true},
		{name: "below sum rejected", finalDelay: 300, maxShutdown: 300, pgStop: 120, osBuffer: 60, wantErr: true},
		{name: "zero finalDelay rejected", finalDelay: 0, maxShutdown: 300, pgStop: 120, osBuffer: 60, wantErr: true},
		{name: "zero maxShutdown rejected", finalDelay: 300, maxShutdown: 0, pgStop: 120, osBuffer: 60, wantErr: true},
		{name: "zero pgStop rejected", finalDelay: 300, maxShutdown: 100, pgStop: 0, osBuffer: 60, wantErr: true},
		{name: "zero osBuffer rejected", finalDelay: 300, maxShutdown: 100, pgStop: 60, osBuffer: 0, wantErr: true},
		{name: "negative input rejected", finalDelay: 540, maxShutdown: 300, pgStop: -1, osBuffer: 60, wantErr: true},
		{name: "int overflow rejected", finalDelay: 540, maxShutdown: math.MaxInt, pgStop: 1, osBuffer: 1, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateNUTTiming(tc.finalDelay, tc.maxShutdown, tc.pgStop, tc.osBuffer)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
