// Package api — canonical /api/ops/* telemetry & analytics endpoints across all 9 OPERATIONS domains.
package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/opsanalytics"
	opscluster "github.com/sparkve/sparkved/internal/opsanalytics/cluster"
	opsclusterops "github.com/sparkve/sparkved/internal/opsanalytics/clusterops"
	opsdocker "github.com/sparkve/sparkved/internal/opsanalytics/docker"
	opsk8s "github.com/sparkve/sparkved/internal/opsanalytics/kubernetes"
	opsmigration "github.com/sparkve/sparkved/internal/opsanalytics/migration"
	opspodman "github.com/sparkve/sparkved/internal/opsanalytics/podman"
	opsproxmox "github.com/sparkve/sparkved/internal/opsanalytics/proxmox"
	opsvagrant "github.com/sparkve/sparkved/internal/opsanalytics/vagrant"
	opsvmware "github.com/sparkve/sparkved/internal/opsanalytics/vmware"
	"github.com/sparkve/sparkved/internal/rbac"
)

func newDefaultOpsRegistry() *opsanalytics.Registry {
	reg := opsanalytics.NewRegistry()
	_ = reg.Register(opsanalytics.DomainCluster, opscluster.NewCollector(opscluster.Sources{}))
	_ = reg.Register(opsanalytics.DomainClusterOps, opsclusterops.NewCollector(opsclusterops.Sources{}))
	_ = reg.Register(opsanalytics.DomainDocker, opsdocker.NewCollector(opsdocker.Sources{}))
	_ = reg.Register(opsanalytics.DomainPodman, opspodman.NewCollector(opspodman.Sources{}))
	_ = reg.Register(opsanalytics.DomainVagrant, opsvagrant.NewCollector(opsvagrant.Sources{}))
	_ = reg.Register(opsanalytics.DomainKubernetes, opsk8s.NewCollector(opsk8s.Sources{}))
	_ = reg.Register(opsanalytics.DomainMigration, opsmigration.NewCollector(opsmigration.Sources{}))
	_ = reg.Register(opsanalytics.DomainVMware, opsvmware.NewCollector(opsvmware.Sources{}))
	_ = reg.Register(opsanalytics.DomainProxmox, opsproxmox.NewCollector(opsproxmox.Sources{}))
	return reg
}

// RegisterOpsCollector allows wiring additional domain collectors (Waves 4–5).
func (s *Store) RegisterOpsCollector(domain opsanalytics.Domain, col opsanalytics.Collector) error {
	s.mu.RLock()
	reg := s.opsReg
	s.mu.RUnlock()
	if reg == nil {
		reg = newDefaultOpsRegistry()
		s.mu.Lock()
		s.opsReg = reg
		s.mu.Unlock()
	}
	return reg.Register(domain, col)
}

func (s *Store) registerOpsAnalyticsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ops/summary", s.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		nodeID := agent.DiscoverHost().Hostname
		s.mu.RLock()
		reg := s.opsReg
		s.mu.RUnlock()
		domains := opsanalytics.AllDomains()
		items := make([]map[string]any, 0, len(domains))
		for _, d := range domains {
			info, _ := opsanalytics.LookupDomain(d)
			_, registered := reg.Get(d)
			state := opsanalytics.AvailabilityUnavailable
			reason := "domain collector not wired in this build phase"
			if registered {
				snap, err := reg.Collect(r.Context(), opsanalytics.CollectRequest{
					Domain:    d,
					NodeID:    nodeID,
					Window:    "1h",
					LocalOnly: true,
				})
				if err == nil {
					state = snap.Availability
					reason = snap.Reason
				} else {
					reason = err.Error()
				}
			}
			items = append(items, map[string]any{
				"domain":       d,
				"label":        info.Label,
				"availability": state,
				"reason":       reason,
				"optional":     d != opsanalytics.DomainCluster && d != opsanalytics.DomainClusterOps,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"nodeId":    nodeID,
			"checkedAt": time.Now().UTC(),
			"domains":   items,
		})
	}))

	for _, d := range opsanalytics.AllDomains() {
		domain := d
		mux.HandleFunc("GET /api/ops/"+string(domain)+"/telemetry", s.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
			s.serveOpsTelemetry(w, r, domain)
		}))
		mux.HandleFunc("GET /api/ops/"+string(domain)+"/analytics", s.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
			s.serveOpsAnalytics(w, r, domain)
		}))
	}
}

func (s *Store) buildOpsRequest(r *http.Request, domain opsanalytics.Domain) opsanalytics.CollectRequest {
	nodeID := strings.TrimSpace(r.URL.Query().Get("node"))
	if nodeID == "" {
		nodeID = strings.TrimSpace(r.URL.Query().Get("nodeId"))
	}
	if nodeID == "" {
		nodeID = agent.DiscoverHost().Hostname
	}
	return opsanalytics.CollectRequest{
		Domain:       domain,
		NodeID:       nodeID,
		Window:       strings.TrimSpace(r.URL.Query().Get("window")),
		LocalOnly:    opsanalytics.IsLocalOnlyRequest(r),
		ForceRefresh: r.URL.Query().Get("refresh") == "1",
	}
}

func (s *Store) serveOpsTelemetry(w http.ResponseWriter, r *http.Request, domain opsanalytics.Domain) {
	s.mu.RLock()
	reg := s.opsReg
	s.mu.RUnlock()
	req := s.buildOpsRequest(r, domain)
	snap, err := reg.Collect(r.Context(), req)
	if err != nil {
		snap = opsanalytics.UnavailableSnapshot(domain, req.NodeID, req.Window, err.Error())
		writeJSON(w, http.StatusServiceUnavailable, snap)
		return
	}
	status := http.StatusOK
	if snap.Availability == opsanalytics.AvailabilityUnavailable {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, snap)
}

func (s *Store) serveOpsAnalytics(w http.ResponseWriter, r *http.Request, domain opsanalytics.Domain) {
	s.mu.RLock()
	reg := s.opsReg
	s.mu.RUnlock()
	req := s.buildOpsRequest(r, domain)
	_, rep, err := reg.Analyze(r.Context(), req)
	if err != nil {
		rep = opsanalytics.UnavailableReport(domain, req.NodeID, req.Window, err.Error())
		writeJSON(w, http.StatusServiceUnavailable, rep)
		return
	}
	status := http.StatusOK
	if rep.Availability == opsanalytics.AvailabilityUnavailable {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, rep)
}
