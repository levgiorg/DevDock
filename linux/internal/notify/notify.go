package notify

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	notifyService   = "org.freedesktop.Notifications"
	notifyPath      = dbus.ObjectPath("/org/freedesktop/Notifications")
	notifyInterface = "org.freedesktop.Notifications"

	sustainDuration = 30 * time.Second
	leakThreshold   = 500 * 1048576
	leakRearmBytes  = 250 * 1048576
)

// ServerAlertInput describes one active server evaluated for threshold/leak alerts.
type ServerAlertInput struct {
	IdentityKey  string
	Port         int
	Name         string
	Branch       string
	Framework    string
	MemoryBytes  uint64
	MemoryGrowth int64
	WindowLabel  string
	Paused       bool
	GetsAlerts   bool
}

// Options configures which desktop notifications may be sent.
type Options struct {
	Enabled        bool
	ThresholdBytes uint64
	LeakWarnings   bool
	SnoozeMinutes  int
	StartStop      bool
}

// ActionCallbacks routes notification button clicks back to the app.
type ActionCallbacks struct {
	OnDetails func(port int)
	OnStop    func(port int, identity string)
}

// Backend abstracts org.freedesktop.Notifications over D-Bus.
type Backend interface {
	Notify(replacesID uint32, summary, body string, actions []string, timeoutMS int32) (uint32, error)
	ListenActions(handler func(id uint32, actionKey string)) error
	Close() error
}

// DBusBackend sends desktop notifications through the session D-Bus daemon.
type DBusBackend struct {
	conn   *dbus.Conn
	stopCh chan struct{}
	once   sync.Once
}

// NewDBusBackend connects to the user's D-Bus session bus for notifications.
func NewDBusBackend() (*DBusBackend, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	return &DBusBackend{conn: conn, stopCh: make(chan struct{})}, nil
}

// Notify invokes org.freedesktop.Notifications.Notify.
func (b *DBusBackend) Notify(replacesID uint32, summary, body string, actions []string, timeoutMS int32) (uint32, error) {
	obj := b.conn.Object(notifyService, notifyPath)
	var id uint32
	hints := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant("devdock-tray"),
	}
	err := obj.Call(notifyInterface+".Notify", 0,
		"DevDock",
		replacesID,
		"devdock",
		summary,
		body,
		actions,
		hints,
		timeoutMS,
	).Store(&id)
	return id, err
}

// ListenActions subscribes to ActionInvoked signals from org.freedesktop.Notifications.
func (b *DBusBackend) ListenActions(handler func(id uint32, actionKey string)) error {
	if err := b.conn.AddMatchSignal(
		dbus.WithMatchInterface(notifyInterface),
		dbus.WithMatchMember("ActionInvoked"),
	); err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 16)
	b.conn.Signal(ch)
	go func() {
		for {
			select {
			case <-b.stopCh:
				return
			case sig, ok := <-ch:
				if !ok || sig == nil {
					return
				}
				if sig.Name == notifyInterface+".ActionInvoked" && len(sig.Body) >= 2 {
					id, ok1 := sig.Body[0].(uint32)
					key, ok2 := sig.Body[1].(string)
					if ok1 && ok2 {
						handler(id, key)
					}
				}
			}
		}
	}()
	return nil
}

// Close stops signal listening and closes the D-Bus connection.
func (b *DBusBackend) Close() error {
	b.once.Do(func() { close(b.stopCh) })
	return b.conn.Close()
}

type alertMeta struct {
	port     int
	identity string
	snooze   int
}

// Center evaluates server snapshots and dispatches opt-in desktop notifications.
type Center struct {
	backend   Backend
	callbacks ActionCallbacks

	mu         sync.Mutex
	fired      map[string]map[string]bool
	overSince  map[string]time.Time
	snoozed    map[int]time.Time
	knownPorts map[int]bool
	hasKnown   bool
	notifMeta  map[uint32]alertMeta
}

// NewCenter initializes an alert evaluator bound to backend (may be nil).
func NewCenter(backend Backend, callbacks ActionCallbacks) *Center {
	c := &Center{
		backend:   backend,
		callbacks: callbacks,
		fired:     map[string]map[string]bool{},
		overSince: map[string]time.Time{},
		snoozed:   map[int]time.Time{},
		notifMeta: map[uint32]alertMeta{},
	}
	if backend != nil {
		_ = backend.ListenActions(c.handleAction)
	}
	return c
}

// Evaluate checks memory thresholds, leaks, and optional start/stop changes.
func (c *Center) Evaluate(servers []ServerAlertInput, opts Options, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !opts.Enabled || c.backend == nil {
		c.updateKnownLocked(servers)
		return
	}

	liveKeys := map[string]bool{}
	for _, s := range servers {
		if !s.GetsAlerts {
			continue
		}
		liveKeys[s.IdentityKey] = true
		if s.Paused {
			continue
		}
		kinds := c.fired[s.IdentityKey]
		if kinds == nil {
			kinds = map[string]bool{}
		}

		// Sustained memory threshold with 90% hysteresis.
		if opts.ThresholdBytes > 0 && s.MemoryBytes >= opts.ThresholdBytes {
			since, exists := c.overSince[s.IdentityKey]
			if !exists {
				since = now
				c.overSince[s.IdentityKey] = since
			}
			if now.Sub(since) >= sustainDuration && !kinds["memory"] {
				kinds["memory"] = true
				summary := fmt.Sprintf(":%d %s is using %s", s.Port, s.Name, formatBytes(s.MemoryBytes))
				body := fmt.Sprintf("Over your %.1f GB alert", float64(opts.ThresholdBytes)/1073741824.0)
				if s.Branch != "" {
					body += " · " + s.Branch
				}
				c.postLocked(s, summary, body, opts.SnoozeMinutes, now)
			}
		} else if opts.ThresholdBytes > 0 && float64(s.MemoryBytes) < float64(opts.ThresholdBytes)*0.9 {
			delete(c.overSince, s.IdentityKey)
			delete(kinds, "memory")
		}

		// Leak detection (>= 500 MB growth in 10m; re-arm < 250 MB).
		if opts.LeakWarnings && s.MemoryGrowth >= leakThreshold && !kinds["leak"] {
			kinds["leak"] = true
			summary := fmt.Sprintf(":%d %s is leaking", s.Port, s.Name)
			win := s.WindowLabel
			if win == "" {
				win = "10 min"
			}
			subj := s.Framework
			if subj == "" {
				subj = "It"
			}
			body := fmt.Sprintf("%s grew %s in %s and is now using %s.", subj, formatBytes(uint64(s.MemoryGrowth)), win, formatBytes(s.MemoryBytes))
			c.postLocked(s, summary, body, opts.SnoozeMinutes, now)
		} else if s.MemoryGrowth < leakRearmBytes {
			delete(kinds, "leak")
		}

		c.fired[s.IdentityKey] = kinds
	}

	for k := range c.fired {
		if !liveKeys[k] {
			delete(c.fired, k)
		}
	}
	for k := range c.overSince {
		if !liveKeys[k] {
			delete(c.overSince, k)
		}
	}
	for port, until := range c.snoozed {
		if !until.After(now) {
			delete(c.snoozed, port)
		}
	}

	c.announceStartStopLocked(servers, opts.StartStop)
}

// AnnounceCleanUp posts a user-opt-in summary when servers qualify for Clean up.
func (c *Center) AnnounceCleanUp(candidates []ServerAlertInput, enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !enabled || c.backend == nil || len(candidates) == 0 {
		return
	}
	var names []string
	var total uint64
	for _, s := range candidates {
		names = append(names, fmt.Sprintf(":%d %s", s.Port, s.Name))
		total += s.MemoryBytes
	}
	noun := "servers"
	if len(candidates) == 1 {
		noun = "server"
	}
	summary := fmt.Sprintf("%d %s can be cleaned up", len(candidates), noun)
	body := strings.Join(names, ", ") + " · " + formatBytes(total)
	id, err := c.backend.Notify(0, summary, body, []string{"details", "Details"}, 6000)
	if err == nil && len(candidates) == 1 {
		c.notifMeta[id] = alertMeta{port: candidates[0].Port, identity: candidates[0].IdentityKey}
	}
}

func (c *Center) postLocked(s ServerAlertInput, summary, body string, snoozeMin int, now time.Time) {
	if until, ok := c.snoozed[s.Port]; ok && until.After(now) {
		return
	}
	actions := []string{
		"details", "Details",
		"stop", "Stop",
		"snooze", "Snooze",
	}
	id, err := c.backend.Notify(0, summary, body, actions, 0)
	if err == nil {
		c.notifMeta[id] = alertMeta{port: s.Port, identity: s.IdentityKey, snooze: max(snoozeMin, 1)}
	}
}

func (c *Center) announceStartStopLocked(servers []ServerAlertInput, enabled bool) {
	prev := c.knownPorts
	wasKnown := c.hasKnown
	c.updateKnownLocked(servers)
	if !wasKnown || !enabled {
		return
	}
	byPort := map[int]ServerAlertInput{}
	for _, s := range servers {
		byPort[s.Port] = s
		if !prev[s.Port] {
			_, _ = c.backend.Notify(0, fmt.Sprintf(":%d %s started", s.Port, s.Name), s.Branch, nil, 4000)
		}
	}
	for port := range prev {
		if _, ok := byPort[port]; !ok {
			_, _ = c.backend.Notify(0, fmt.Sprintf(":%d stopped", port), "", nil, 4000)
		}
	}
}

func (c *Center) updateKnownLocked(servers []ServerAlertInput) {
	next := make(map[int]bool, len(servers))
	for _, s := range servers {
		next[s.Port] = true
	}
	c.knownPorts = next
	c.hasKnown = true
}

func (c *Center) handleAction(id uint32, actionKey string) {
	c.mu.Lock()
	meta, ok := c.notifMeta[id]
	if ok && actionKey == "snooze" {
		c.snoozed[meta.port] = time.Now().Add(time.Duration(max(meta.snooze, 1)) * time.Minute)
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	if !ok {
		if c.callbacks.OnDetails != nil {
			c.callbacks.OnDetails(0)
		}
		return
	}
	switch actionKey {
	case "stop":
		if c.callbacks.OnStop != nil {
			c.callbacks.OnStop(meta.port, meta.identity)
		}
	default:
		if c.callbacks.OnDetails != nil {
			c.callbacks.OnDetails(meta.port)
		}
	}
}

// Close releases backend resources.
func (c *Center) Close() error {
	if c.backend != nil {
		return c.backend.Close()
	}
	return nil
}

func formatBytes(v uint64) string {
	mb := float64(v) / 1048576.0
	if mb >= 1024 {
		return fmt.Sprintf("%.2f GB", mb/1024)
	}
	return fmt.Sprintf("%.0f MB", mb)
}
