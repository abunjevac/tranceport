// Package discovery advertises and browses the tranceport DNS-SD service over mDNS.
// Results are untrusted hints: every connection is still verified against a pinned key.
package discovery

import (
	"context"
	"fmt"
	"log"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/brutella/dnssd"
)

// ServiceType is the DNS-SD service type.
const ServiceType = "_tranceport._tcp"

// Entry is a device seen on the network.
type Entry struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Version int      `json:"version"`
	Addrs   []string `json:"addrs"`
}

// Service runs the mDNS responder and browser.
type Service struct {
	self    string
	name    string
	port    int
	version int
	onSeen  func()

	mu      sync.Mutex
	entries map[string]Entry // key: instance + interface
}

func New(selfID, name string, port, version int, onChange func()) *Service {
	return &Service{self: selfID, name: name, port: port, version: version, onSeen: onChange, entries: map[string]Entry{}}
}

// Run blocks until ctx ends, retrying when multicast is unavailable.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		s.loop(ctx, "advertise", s.advertise)
	}()

	go func() {
		defer wg.Done()

		s.loop(ctx, "browse", s.browse)
	}()

	wg.Wait()
}

// hostPort formats an address, keeping the interface scope for link-local IPv6.
func hostPort(ip net.IP, iface string, port int) string {
	if ip.To4() == nil && ip.IsLinkLocalUnicast() {
		if iface == "" {
			return ""
		}

		return net.JoinHostPort(ip.String()+"%"+iface, strconv.Itoa(port))
	}

	return net.JoinHostPort(ip.String(), strconv.Itoa(port))
}

// Devices returns currently visible devices, merged by ID.
func (s *Service) Devices() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()

	byID := map[string]*Entry{}

	for _, e := range s.entries {
		cur := byID[e.ID]

		if cur == nil {
			c := e
			c.Addrs = append([]string(nil), e.Addrs...)
			byID[e.ID] = &c

			continue
		}

		cur.Addrs = append(cur.Addrs, e.Addrs...)
	}

	out := make([]Entry, 0, len(byID))
	for _, e := range byID {
		out = append(out, *e)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// AddrsFor returns discovered address hints for a device ID.
func (s *Service) AddrsFor(id string) []string {
	for _, e := range s.Devices() {
		if e.ID == id {
			return e.Addrs
		}
	}

	return nil
}

func (s *Service) loop(ctx context.Context, what string, fn func(context.Context) error) {
	for ctx.Err() == nil {
		if err := fn(ctx); err != nil && ctx.Err() == nil {
			log.Printf("discovery %s unavailable: %v (manual connect still works)", what, err)
		}

		select {
		case <-ctx.Done():
		case <-time.After(30 * time.Second):
		}
	}
}

func (s *Service) advertise(ctx context.Context) error {
	cfg := dnssd.Config{
		Name: "tranceport-" + s.self[:8],
		Type: ServiceType,
		Port: s.port,
		Text: map[string]string{
			"name": s.name,
			"v":    strconv.Itoa(s.version),
			"id":   s.self,
		},
	}

	svc, err := dnssd.NewService(cfg)
	if err != nil {
		return fmt.Errorf("new-service: %w", err)
	}

	resp, err := dnssd.NewResponder()
	if err != nil {
		return fmt.Errorf("new-responder: %w", err)
	}

	if _, err := resp.Add(svc); err != nil {
		return fmt.Errorf("add-service: %w", err)
	}

	if err := resp.Respond(ctx); err != nil {
		return fmt.Errorf("respond: %w", err)
	}

	return nil
}

func (s *Service) browse(ctx context.Context) error {
	add := func(e dnssd.BrowseEntry) {
		id := e.Text["id"]

		if id == "" || id == s.self || len(id) != 64 {
			return
		}

		v, _ := strconv.Atoi(e.Text["v"])
		ent := Entry{ID: id, Name: e.Text["name"], Version: v}

		for _, ip := range e.IPs {
			if a := hostPort(ip, e.IfaceName, e.Port); a != "" {
				ent.Addrs = append(ent.Addrs, a)
			}
		}

		if len(ent.Addrs) == 0 {
			return
		}

		s.mu.Lock()
		s.entries[e.Name+"|"+e.IfaceName] = ent
		s.mu.Unlock()

		if s.onSeen != nil {
			s.onSeen()
		}
	}

	rmv := func(e dnssd.BrowseEntry) {
		s.mu.Lock()
		delete(s.entries, e.Name+"|"+e.IfaceName)
		s.mu.Unlock()

		if s.onSeen != nil {
			s.onSeen()
		}
	}

	if err := dnssd.LookupType(ctx, ServiceType+".local.", add, rmv); err != nil {
		return fmt.Errorf("lookup-type: %w", err)
	}

	return nil
}
