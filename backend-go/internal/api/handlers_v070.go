// Package api — v0.7.0 mTLS CSR enrollment & revocation, live reconciliation drift, SMART host probe & PG outbox relay.
package api

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/events"
	"github.com/sparkve/sparkved/internal/pki"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/reconcile"
	"github.com/sparkve/sparkved/internal/smart"
)

var validDesiredVMID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

// parseEnrollAllowedIPs reads operator-configured per-node IP SAN allowlists from
// SPARKVE_ENROLL_ALLOWED_IPS (format: "node1=10.0.0.1|10.0.0.2,node2=10.0.0.3").
func parseEnrollAllowedIPs(nodeName string) []net.IP {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_ENROLL_ALLOWED_IPS"))
	target := strings.TrimSpace(nodeName)
	if raw == "" || target == "" {
		return nil
	}
	var out []net.IP
	for _, entry := range strings.Split(raw, ",") {
		pair := strings.SplitN(strings.TrimSpace(entry), "=", 2)
		if len(pair) != 2 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(pair[0]), target) {
			continue
		}
		for _, ipStr := range strings.Split(pair[1], "|") {
			if ip := net.ParseIP(strings.TrimSpace(ipStr)); ip != nil {
				out = append(out, ip)
			}
		}
	}
	return out
}

func (store *Store) registerV070Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/cluster/enroll", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		certPath := strings.TrimSpace(os.Getenv("SPARKVE_CA_CERT_PATH"))
		keyPath := strings.TrimSpace(os.Getenv("SPARKVE_CA_KEY_PATH"))
		if certPath == "" || keyPath == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "cluster CA cert/key not configured (set SPARKVE_CA_CERT_PATH and SPARKVE_CA_KEY_PATH)",
				"code":  "CA_UNAVAILABLE",
			})
			return
		}
		var req struct {
			CSRPEM   string `json:"csrPem"`
			TTLDays  int    `json:"ttlDays,omitempty"`
			NodeName string `json:"nodeName,omitempty"`
		}
		if err := decodeJSON(w, r, 32768, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		block, _ := pem.Decode([]byte(req.CSRPEM))
		if block == nil || block.Type != "CERTIFICATE REQUEST" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid PEM CERTIFICATE REQUEST block"})
			return
		}
		csr, parseErr := x509.ParseCertificateRequest(block.Bytes)
		if parseErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed certificate request"})
			return
		}
		effectiveNode := ""
		if nodeName := strings.TrimSpace(req.NodeName); nodeName != "" {
			if !validVMHostName.MatchString(nodeName) || strings.Contains(nodeName, "..") {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid nodeName"})
				return
			}
			matched := strings.EqualFold(strings.TrimSpace(csr.Subject.CommonName), nodeName)
			if !matched {
				for _, dns := range csr.DNSNames {
					if strings.EqualFold(strings.TrimSpace(dns), nodeName) {
						matched = true
						break
					}
				}
			}
			if !matched {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "nodeName does not match CSR CommonName or DNS SAN"})
				return
			}
			effectiveNode = nodeName
		} else {
			cn := strings.TrimSpace(csr.Subject.CommonName)
			if cn == "" || !validVMHostName.MatchString(cn) || strings.Contains(cn, "..") {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "CSR CommonName must be a valid node hostname"})
				return
			}
			effectiveNode = cn
		}
		allowedIPs := parseEnrollAllowedIPs(effectiveNode)
		if _, err := pki.ValidateCSRIPAddresses(csr.IPAddresses, allowedIPs); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		ca, err := pki.LoadRootCA(certPath, keyPath)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "failed to load cluster CA material",
				"code":  "CA_LOAD_FAILED",
			})
			return
		}
		ttl := 30 * 24 * time.Hour
		if req.TTLDays > 0 {
			days := req.TTLDays
			if days > 90 {
				days = 90
			}
			ttl = time.Duration(days) * 24 * time.Hour
		}
		signed, err := ca.SignNodeCSRWithOptions([]byte(req.CSRPEM), ttl, pki.SignOptions{AllowedIPs: allowedIPs})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "cluster:enroll-cert", signed.SubjectCN, "local", "success", "issued mTLS serial "+signed.Serial)
		store.mu.Unlock()
		writeJSON(w, http.StatusCreated, signed)
	}))

	mux.HandleFunc("POST /api/cluster/ca/revoke", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			Serial string `json:"serial"`
			Reason string `json:"reason,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		_, normHex, err := pki.NormalizeSerial(req.Serial)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		stateDir := store.stateDir
		prevRevoked := store.revokedSerials[normHex]
		store.revokedSerials[normHex] = true
		if stateDir != "" {
			if saveErr := pki.SaveRevokedSerials(stateDir, store.revokedSerials); saveErr != nil {
				if !prevRevoked {
					delete(store.revokedSerials, normHex)
				}
				store.mu.Unlock()
				log.Printf("WARNING: failed to persist revoked serials: %v", saveErr)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to persist certificate revocation list", "code": "CRL_PERSIST_FAILED"})
				return
			}
		}
		store.recordAuditLocked(p.Actor, p.Role, "cluster:ca-revoke", normHex, "local", "warning", strings.TrimSpace(req.Reason))
		total := len(store.revokedSerials)
		revokedCopy := make(map[string]bool, total)
		for k, v := range store.revokedSerials {
			revokedCopy[k] = v
		}
		store.mu.Unlock()

		crlExported := false
		certPath := strings.TrimSpace(os.Getenv("SPARKVE_CA_CERT_PATH"))
		keyPath := strings.TrimSpace(os.Getenv("SPARKVE_CA_KEY_PATH"))
		if stateDir != "" && certPath != "" && keyPath != "" {
			if ca, loadErr := pki.LoadRootCA(certPath, keyPath); loadErr != nil {
				log.Printf("WARNING: failed to load cluster CA for CRL export: %v", loadErr)
			} else {
				if ca.Revoked == nil {
					ca.Revoked = make(map[string]bool, len(revokedCopy))
				}
				for serial, revoked := range revokedCopy {
					if revoked {
						ca.Revoked[serial] = true
					}
				}
				if _, expErr := ca.ExportX509CRL(stateDir, nil, 7*24*time.Hour); expErr != nil {
					log.Printf("WARNING: failed to export ca.crl.pem: %v", expErr)
				} else {
					crlExported = true
				}
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"revoked":      true,
			"serial":       normHex,
			"revokedCount": total,
			"crlExported":  crlExported,
		})
	}))

	mux.HandleFunc("PUT /api/cluster/desired-state/{id}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := strings.TrimSpace(r.PathValue("id"))
		if !validDesiredVMID.MatchString(id) || strings.Contains(id, "..") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid VM identifier"})
			return
		}
		var req struct {
			Name       string `json:"name,omitempty"`
			NodeID     string `json:"nodeId,omitempty"`
			Node       string `json:"node,omitempty"`
			PowerState string `json:"powerState,omitempty"`
			VCPUs      int    `json:"vcpus,omitempty"`
			MemoryGB   int    `json:"memoryGb,omitempty"`
			MemoryMB   int    `json:"memoryMb,omitempty"`
			Delete     bool   `json:"delete,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		powerState := strings.ToLower(strings.TrimSpace(req.PowerState))
		if req.Delete || powerState == "delete" || powerState == "deleted" || powerState == "absent" {
			store.mu.Lock()
			existed := false
			for i, d := range store.desiredVMs {
				if d.VMID == id {
					store.desiredVMs = append(store.desiredVMs[:i], store.desiredVMs[i+1:]...)
					existed = true
					break
				}
			}
			total := len(store.desiredVMs)
			store.recordAuditLocked(p.Actor, p.Role, "cluster:desired-state-delete", id, "local", "success", "removed desired VM state entry")
			if existed {
				store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteDesiredVM, id: id})
			}
			store.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "existed": existed, "vmId": id, "desiredCount": total})
			return
		}
		if powerState != "running" && powerState != "stopped" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "powerState must be running, stopped, or deleted"})
			return
		}
		node := strings.TrimSpace(req.NodeID)
		if node == "" {
			node = strings.TrimSpace(req.Node)
		}
		if node != "" && (!validVMHostName.MatchString(node) || strings.Contains(node, "..")) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid node identifier"})
			return
		}
		if node == "" {
			node = agent.DiscoverHost().Hostname
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = id
		}
		if !validDesiredVMID.MatchString(name) || strings.Contains(name, "..") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid VM name"})
			return
		}
		if req.VCPUs < 0 || req.VCPUs > 256 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "vcpus must be between 0 and 256"})
			return
		}
		if req.MemoryGB < 0 || req.MemoryGB > 1024 || req.MemoryMB < 0 || (req.MemoryMB != 0 && (req.MemoryMB < 256 || req.MemoryMB > 1048576)) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "memoryGb must be 1..1024 or memoryMb must be 256..1048576"})
			return
		}
		memGB := req.MemoryGB
		if memGB == 0 && req.MemoryMB > 0 {
			memGB = (req.MemoryMB + 1023) / 1024
		}

		store.mu.Lock()
		idx := -1
		gen := int64(1)
		for i, d := range store.desiredVMs {
			if d.VMID == id {
				idx = i
				gen = d.Generation + 1
				break
			}
		}
		spec := reconcile.DesiredSpec{
			VMID:       id,
			Name:       name,
			NodeID:     node,
			PowerState: powerState,
			VCPUs:      req.VCPUs,
			MemoryGB:   memGB,
			Generation: gen,
		}
		if idx >= 0 {
			store.desiredVMs[idx] = spec
		} else {
			store.desiredVMs = append(store.desiredVMs, spec)
		}
		total := len(store.desiredVMs)
		store.recordAuditLocked(p.Actor, p.Role, "cluster:desired-state-set", id, node, "success", "powerState="+powerState)
		store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertDesiredVM, desiredVM: spec})
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"vmId":         spec.VMID,
			"name":         spec.Name,
			"nodeId":       spec.NodeID,
			"powerState":   spec.PowerState,
			"vcpus":        spec.VCPUs,
			"memoryGb":     spec.MemoryGB,
			"generation":   spec.Generation,
			"desiredCount": total,
		})
	}))

	mux.HandleFunc("DELETE /api/cluster/desired-state/{id}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := strings.TrimSpace(r.PathValue("id"))
		if !validDesiredVMID.MatchString(id) || strings.Contains(id, "..") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid VM identifier"})
			return
		}
		store.mu.Lock()
		idx := -1
		for i, d := range store.desiredVMs {
			if d.VMID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			store.mu.Unlock()
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "desired VM state entry not found"})
			return
		}
		store.desiredVMs = append(store.desiredVMs[:idx], store.desiredVMs[idx+1:]...)
		total := len(store.desiredVMs)
		store.recordAuditLocked(p.Actor, p.Role, "cluster:desired-state-delete", id, "local", "success", "removed desired VM state entry")
		store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteDesiredVM, id: id})
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "vmId": id, "desiredCount": total})
	}))

	mux.HandleFunc("GET /api/cluster/reconcile", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		vms, err := store.driver.ListDomains(ctx)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": err.Error(),
				"code":  "HYPERVISOR_UNAVAILABLE",
			})
			return
		}
		localHost := agent.DiscoverHost().Hostname
		observed := make([]reconcile.ObservedState, 0, len(vms))
		for _, vm := range vms {
			node := vm.NodeID
			if node == "" {
				node = localHost
			}
			observed = append(observed, reconcile.ObservedState{
				VMID:     vm.ID,
				Name:     vm.Name,
				NodeID:   node,
				Status:   string(vm.Status),
				VCPUs:    vm.VCPUs,
				MemoryGB: vm.MemoryGB,
			})
		}
		store.mu.RLock()
		desired := make([]reconcile.DesiredSpec, len(store.desiredVMs))
		copy(desired, store.desiredVMs)
		store.mu.RUnlock()
		actions := reconcile.Plan(desired, observed)
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":          "advisory",
			"desiredCount":  len(desired),
			"observedCount": len(observed),
			"driftCount":    len(actions),
			"actions":       actions,
			"checkedAt":     time.Now().UTC(),
		})
	}))

	mux.HandleFunc("GET /api/host/smart", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		disks, err := smart.ProbeHostDevices(ctx)
		if err != nil {
			code := "SMART_PROBE_FAILED"
			if errors.Is(err, smart.ErrSmartUnavailable) {
				code = "SMART_UNAVAILABLE"
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": err.Error(),
				"code":  code,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"hostname":  agent.DiscoverHost().Hostname,
			"count":     len(disks),
			"disks":     disks,
			"checkedAt": time.Now().UTC(),
		})
	}))

	mux.HandleFunc("GET /api/system/outbox", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		pubSeq, _, dropped := store.events.Stats()
		store.mu.RLock()
		dbc := store.dbClient
		store.mu.RUnlock()
		if dbc == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"configured": false,
				"connected":  false,
				"hubLastSeq": pubSeq,
				"hubDropped": dropped,
				"error":      "SPARKVE_DATABASE_URL not configured",
			})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		count, err := dbc.CountUnpublishedDomainEvents(ctx)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"configured": true,
				"connected":  false,
				"hubLastSeq": pubSeq,
				"hubDropped": dropped,
				"error":      err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"configured":       true,
			"connected":        true,
			"unpublishedCount": count,
			"hubLastSeq":       pubSeq,
			"hubDropped":       dropped,
		})
	}))

	mux.HandleFunc("POST /api/system/outbox/dispatch", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		store.mu.RLock()
		dbc := store.dbClient
		store.mu.RUnlock()
		if dbc == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "SPARKVE_DATABASE_URL not configured",
				"code":  "DB_UNAVAILABLE",
			})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		rows, err := dbc.ClaimUnpublishedDomainEvents(ctx, 100)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "DB_QUERY_FAILED"})
			return
		}
		for _, rec := range rows {
			store.events.Publish(events.Event{
				Type:          rec.EventType,
				AggregateType: rec.AggregateType,
				AggregateID:   rec.AggregateID,
				CorrelationID: rec.CorrelationID,
				Detail:        string(rec.Payload),
				Timestamp:     rec.CreatedAt,
			})
		}
		dispatched := len(rows)
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "system:outbox-dispatch", "domain_events", "local", "success", "dispatched pending outbox events")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"dispatched": dispatched})
	}))
}
