package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"meshdeck/internal/mtclient"
	"meshdeck/internal/store"
)

// Manager owns every configured device.
type Manager struct {
	store *store.Store
	bus   *Bus
	logs  *Logs
	ctx   context.Context

	ops sync.Mutex // held while a device is added, changed or removed

	mu      sync.Mutex
	devices map[string]*Device
	order   []string

	statusMu   sync.Mutex
	lastStatus map[string]time.Time
}

func NewManager(ctx context.Context, st *store.Store, bus *Bus, logs *Logs) (*Manager, error) {
	m := &Manager{store: st, bus: bus, logs: logs, ctx: ctx, devices: map[string]*Device{}, lastStatus: map[string]time.Time{}}
	list, err := st.Devices()
	if err != nil {
		return nil, err
	}
	for _, cfg := range list {
		d := newDevice(m, cfg)
		m.devices[cfg.ID] = d
		m.order = append(m.order, cfg.ID)
		d.start(ctx)
	}
	go m.housekeeping()
	return m, nil
}

func (m *Manager) Bus() *Bus           { return m.bus }
func (m *Manager) Logs() *Logs         { return m.logs }
func (m *Manager) Store() *store.Store { return m.store }

// housekeeping publishes every status periodically and prunes old rows.
func (m *Manager) housekeeping() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	lastPrune := time.Time{}
	for {
		select {
		case <-m.ctx.Done():
			return
		case now := <-tick.C:
			if m.bus.Active() {
				for _, d := range m.Devices() {
					m.bus.Publish("status", m.withUnread(d.Status()))
				}
			}
			if now.Sub(lastPrune) > time.Hour {
				lastPrune = now
				if err := m.store.Prune(now); err != nil {
					m.logs.Add("warn", "meshdeck", "pruning old data: %v", err)
				}
			}
		}
	}
}

func (m *Manager) withUnread(s Status) Status {
	s.Unread = m.store.UnreadCount(s.ID)
	return s
}

// publishStatus sends a device's status now, at most every 500 ms unless force is set.
func (m *Manager) publishStatus(d *Device, force bool) {
	if !m.bus.Active() {
		return // it's sent when someone connects
	}
	m.statusMu.Lock()
	if !force && time.Since(m.lastStatus[d.cfg.ID]) < 500*time.Millisecond {
		m.statusMu.Unlock()
		return
	}
	m.lastStatus[d.cfg.ID] = time.Now()
	m.statusMu.Unlock()
	m.bus.Publish("status", m.withUnread(d.Status()))
}

func (m *Manager) Devices() []*Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Device, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.devices[id])
	}
	return out
}

func (m *Manager) Statuses() []Status {
	out := []Status{}
	for _, d := range m.Devices() {
		out = append(out, m.withUnread(d.Status()))
	}
	return out
}

var ErrNoDevice = errors.New("no such device")

func (m *Manager) Device(id string) (*Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" && len(m.order) > 0 {
		id = m.order[0]
	}
	d, ok := m.devices[id]
	if !ok {
		return nil, ErrNoDevice
	}
	return d, nil
}

type DeviceInput struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Enabled *bool  `json:"enabled"`
}

func normalize(in DeviceInput) (string, string, error) {
	addr, err := mtclient.TCPAddress(in.Address)
	if err != nil {
		return "", "", fmt.Errorf("enter the device's network address as host or host:port (e.g. 192.168.1.50 or meshtastic.local:4403)")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = addr
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return name, addr, nil
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "dev-" + hex.EncodeToString(b)
}

// addressFree reports an error when a device other than id already uses addr.
func (m *Manager) addressFree(addr, id string) error {
	for _, d := range m.Devices() {
		if cfg := d.config(); cfg.Address == addr && cfg.ID != id {
			return fmt.Errorf("%s is already added as %q", addr, cfg.Name)
		}
	}
	return nil
}

// Add saves a new device and starts connecting to it.
func (m *Manager) Add(in DeviceInput) (Status, error) {
	name, addr, err := normalize(in)
	if err != nil {
		return Status{}, err
	}
	m.ops.Lock()
	defer m.ops.Unlock()
	if err := m.addressFree(addr, ""); err != nil {
		return Status{}, err
	}
	cfg := store.Device{ID: newID(), Name: name, Address: addr, Enabled: in.Enabled == nil || *in.Enabled, Created: time.Now().Unix()}
	if err := m.store.PutDevice(cfg); err != nil {
		return Status{}, err
	}
	d := newDevice(m, cfg)
	m.mu.Lock()
	m.devices[cfg.ID] = d
	m.order = append(m.order, cfg.ID)
	m.mu.Unlock()
	m.logs.Add("info", "meshdeck", "added device %q at %s", name, addr)
	d.start(m.ctx)
	m.bus.Publish("devices", nil)
	return d.Status(), nil
}

// Update renames, re-addresses, enables or disables a device (reconnecting as needed).
func (m *Manager) Update(id string, in DeviceInput) (Status, error) {
	m.ops.Lock()
	defer m.ops.Unlock()
	d, err := m.Device(id)
	if err != nil {
		return Status{}, err
	}
	cfg := d.config()
	if in.Address == "" {
		in.Address = cfg.Address
	}
	if in.Name == "" {
		in.Name = cfg.Name
	}
	name, addr, err := normalize(in)
	if err != nil {
		return Status{}, err
	}
	if err := m.addressFree(addr, cfg.ID); err != nil {
		return Status{}, err
	}
	cfg.Name = name
	restart := addr != cfg.Address
	cfg.Address = addr
	if in.Enabled != nil && *in.Enabled != cfg.Enabled {
		cfg.Enabled = *in.Enabled
		restart = true
	}
	if err := m.store.PutDevice(cfg); err != nil {
		return Status{}, err
	}
	if restart {
		d.stop()
		nd := newDevice(m, cfg)
		m.mu.Lock()
		m.devices[id] = nd
		m.mu.Unlock()
		nd.start(m.ctx)
		d = nd
	} else {
		d.mu.Lock()
		d.cfg.Name = name // nothing else has changed
		d.mu.Unlock()
	}
	m.bus.Publish("devices", nil)
	return d.Status(), nil
}

// Remove disconnects a device and deletes everything recorded for it.
func (m *Manager) Remove(id string) error {
	m.ops.Lock()
	defer m.ops.Unlock()
	d, err := m.Device(id)
	if err != nil {
		return err
	}
	d.stop()
	m.mu.Lock()
	delete(m.devices, id)
	for i, x := range m.order {
		if x == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	if err := m.store.DeleteDevice(id); err != nil {
		return err
	}
	m.logs.Add("info", "meshdeck", "removed device %q", d.config().Name)
	m.bus.Publish("devices", nil)
	return nil
}

// Close disconnects everything.
func (m *Manager) Close() {
	for _, d := range m.Devices() {
		d.stop()
	}
}
