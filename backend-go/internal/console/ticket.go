// Package console manages single-use VM console tickets, target validation, and allowlisted QGA commands.
package console

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Kind identifies a supported VM console transport.
type Kind string

const (
	// KindVNC targets an RFB/VNC endpoint for noVNC relay.
	KindVNC Kind = "vnc"
	// KindSerial targets a guest serial PTY/socket.
	KindSerial Kind = "serial"
	// KindSPICE targets a SPICE endpoint.
	KindSPICE Kind = "spice"
)

// Ticket represents an opaque single-use console access grant.
type Ticket struct {
	Token     string    `json:"token"`
	VMID      string    `json:"vmId"`
	Actor     string    `json:"actor"`
	Kind      Kind      `json:"kind"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type storedTicket struct {
	mac       []byte
	vmID      string
	actor     string
	kind      Kind
	expiresAt time.Time
}

// TicketStore issues and atomically consumes short-lived single-use console tickets.
type TicketStore struct {
	mu      sync.Mutex
	key     []byte
	tickets map[string]storedTicket
	maxSize int
}

// NewTicketStore creates a TicketStore backed by a CSPRNG HMAC key.
func NewTicketStore(maxSize int) (*TicketStore, error) {
	if maxSize <= 0 {
		maxSize = 512
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return &TicketStore{
		key:     key,
		tickets: make(map[string]storedTicket),
		maxSize: maxSize,
	}, nil
}

func (s *TicketStore) pruneLocked(now time.Time) {
	for id, t := range s.tickets {
		if !now.Before(t.expiresAt) {
			delete(s.tickets, id)
		}
	}
}

func (s *TicketStore) sign(id string, vmID string, kind Kind, expUnix int64) []byte {
	mac := hmac.New(sha256.New, s.key)
	_, _ = fmt.Fprintf(mac, "%s|%s|%s|%d", id, vmID, kind, expUnix)
	return mac.Sum(nil)
}

// Issue creates a single-use console ticket valid for ttl (default 60s, max 5m).
func (s *TicketStore) Issue(vmID string, actor string, kind Kind, ttl time.Duration, now time.Time) (Ticket, error) {
	vmID = strings.TrimSpace(vmID)
	actor = strings.TrimSpace(actor)
	if vmID == "" || strings.ContainsAny(vmID, "\r\n|/") {
		return Ticket{}, errors.New("invalid vm id")
	}
	if actor == "" {
		return Ticket{}, errors.New("actor required")
	}
	if kind != KindVNC && kind != KindSerial && kind != KindSPICE {
		return Ticket{}, errors.New("unsupported console kind")
	}
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	if ttl > 5*time.Minute {
		ttl = 5 * time.Minute
	}
	rawID := make([]byte, 16)
	if _, err := rand.Read(rawID); err != nil {
		return Ticket{}, err
	}
	id := hex.EncodeToString(rawID)
	exp := now.UTC().Add(ttl)
	sig := s.sign(id, vmID, kind, exp.Unix())
	tok := id + "." + base64.RawURLEncoding.EncodeToString(sig)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now.UTC())
	if len(s.tickets) >= s.maxSize {
		return Ticket{}, errors.New("console ticket capacity reached")
	}
	s.tickets[id] = storedTicket{
		mac:       sig,
		vmID:      vmID,
		actor:     actor,
		kind:      kind,
		expiresAt: exp,
	}
	return Ticket{
		Token:     tok,
		VMID:      vmID,
		Actor:     actor,
		Kind:      kind,
		ExpiresAt: exp,
	}, nil
}

// Consume atomically validates and deletes a single-use ticket for vmID.
func (s *TicketStore) Consume(token string, vmID string, now time.Time) (Ticket, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || len(parts[0]) != 32 {
		return Ticket{}, errors.New("malformed console ticket")
	}
	providedSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Ticket{}, errors.New("malformed console ticket signature")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now.UTC())
	entry, ok := s.tickets[parts[0]]
	if !ok {
		return Ticket{}, errors.New("ticket not found or expired")
	}
	if subtle.ConstantTimeCompare(entry.mac, providedSig) != 1 || entry.vmID != vmID {
		return Ticket{}, errors.New("ticket verification failed")
	}
	delete(s.tickets, parts[0])
	return Ticket{
		VMID:      entry.vmID,
		Actor:     entry.actor,
		Kind:      entry.kind,
		ExpiresAt: entry.expiresAt,
	}, nil
}

// ValidateBackendTarget restricts console proxy targets to loopback TCP or confined libvirt/qemu UNIX sockets.
func ValidateBackendTarget(target string) error {
	target = strings.TrimSpace(target)
	if target == "" || strings.ContainsAny(target, "\r\n\x00") {
		return errors.New("empty or unsafe console target")
	}
	if strings.HasPrefix(target, "unix://") {
		p := filepath.Clean(strings.TrimPrefix(target, "unix://"))
		if strings.Contains(p, "..") {
			return errors.New("path traversal in unix socket")
		}
		allowed := strings.HasPrefix(p, "/run/libvirt/") || strings.HasPrefix(p, "/var/run/libvirt/") || strings.HasPrefix(p, "/var/lib/libvirt/qemu/")
		if !allowed {
			return errors.New("unix socket outside libvirt runtime directories")
		}
		return nil
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || port == "" {
		return errors.New("console tcp target must be loopback host:port")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("console tcp target must be loopback address")
	}
	return nil
}

var allowedQGAOps = map[string]struct {
	Command string
	Write   bool
}{
	"guest-ping":                   {Command: "guest-ping", Write: false},
	"guest-get-osinfo":             {Command: "guest-get-osinfo", Write: false},
	"guest-get-host-name":          {Command: "guest-get-host-name", Write: false},
	"guest-network-get-interfaces": {Command: "guest-network-get-interfaces", Write: false},
	"guest-get-time":               {Command: "guest-get-time", Write: false},
	"guest-fsfreeze-status":        {Command: "guest-fsfreeze-status", Write: false},
	"guest-fsfreeze-freeze":        {Command: "guest-fsfreeze-freeze", Write: true},
	"guest-fsfreeze-thaw":          {Command: "guest-fsfreeze-thaw", Write: true},
	"guest-shutdown":               {Command: "guest-shutdown", Write: true},
}

// QGACommand holds a validated QEMU Guest Agent JSON command frame and whether it mutates guest state.
type QGACommand struct {
	Operation string
	Mutating  bool
	Payload   []byte
}

// BuildQGACommand returns an allowlisted QGA JSON command frame (arbitrary guest-exec is strictly forbidden).
func BuildQGACommand(op string) (QGACommand, error) {
	spec, ok := allowedQGAOps[strings.TrimSpace(op)]
	if !ok {
		return QGACommand{}, errors.New("disallowed QEMU guest agent operation")
	}
	frame := map[string]any{"execute": spec.Command}
	if spec.Command == "guest-shutdown" {
		frame["arguments"] = map[string]string{"mode": "powerdown"}
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return QGACommand{}, err
	}
	return QGACommand{
		Operation: spec.Command,
		Mutating:  spec.Write,
		Payload:   raw,
	}, nil
}
