package notify

import (
	"testing"
	"time"
)

type sentNote struct {
	id      uint32
	summary string
	body    string
	actions []string
}

type fakeBackend struct {
	nextID  uint32
	sent    []sentNote
	handler func(uint32, string)
	closed  bool
}

func (f *fakeBackend) Notify(_ uint32, summary, body string, actions []string, _ int32) (uint32, error) {
	f.nextID++
	f.sent = append(f.sent, sentNote{id: f.nextID, summary: summary, body: body, actions: actions})
	return f.nextID, nil
}

func (f *fakeBackend) ListenActions(handler func(uint32, string)) error {
	f.handler = handler
	return nil
}

func (f *fakeBackend) Close() error {
	f.closed = true
	return nil
}

func TestOptInGateAndSustainHysteresis(t *testing.T) {
	fb := &fakeBackend{}
	var detailPort, stopPort int
	var stopID string
	c := NewCenter(fb, ActionCallbacks{
		OnDetails: func(port int) { detailPort = port },
		OnStop:    func(port int, id string) { stopPort = port; stopID = id },
	})

	srv := ServerAlertInput{
		IdentityKey: "3000-10-1",
		Port:        3000,
		Name:        "api",
		Branch:      "main",
		MemoryBytes: 3 * 1073741824,
		GetsAlerts:  true,
	}
	t0 := time.Unix(1700000000, 0)

	// Opt-in disabled -> must never post
	c.Evaluate([]ServerAlertInput{srv}, Options{Enabled: false, ThresholdBytes: 2 * 1073741824}, t0)
	c.Evaluate([]ServerAlertInput{srv}, Options{Enabled: false, ThresholdBytes: 2 * 1073741824}, t0.Add(40*time.Second))
	if len(fb.sent) != 0 {
		t.Fatalf("notifications fired while opted out: %+v", fb.sent)
	}

	opts := Options{Enabled: true, ThresholdBytes: 2 * 1073741824, LeakWarnings: true, SnoozeMinutes: 60}
	// First high sample starts sustain timer without firing
	c.Evaluate([]ServerAlertInput{srv}, opts, t0)
	if len(fb.sent) != 0 {
		t.Fatal("alert fired before 30s sustain")
	}
	// After 35s sustained -> fires once
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(35*time.Second))
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(45*time.Second))
	if len(fb.sent) != 1 {
		t.Fatalf("expected 1 sustained alert, got %d", len(fb.sent))
	}

	// Hovering at 92% of threshold does NOT re-arm
	srv.MemoryBytes = uint64(185) * 1073741824 / 100
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(50*time.Second))
	srv.MemoryBytes = 3 * 1073741824
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(55*time.Second))
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(90*time.Second))
	if len(fb.sent) != 1 {
		t.Fatalf("alert flapped above 90%% hysteresis: %d", len(fb.sent))
	}

	// Dropping below 90% re-arms
	srv.MemoryBytes = 1073741824
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(95*time.Second))
	srv.MemoryBytes = 3 * 1073741824
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(100*time.Second))
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(135*time.Second))
	if len(fb.sent) != 2 {
		t.Fatalf("expected re-armed alert, got %d", len(fb.sent))
	}

	// Action routing
	fb.handler(1, "details")
	fb.handler(2, "stop")
	if detailPort != 3000 || stopPort != 3000 || stopID != "3000-10-1" {
		t.Fatalf("unexpected callback routing: detail=%d stop=%d id=%q", detailPort, stopPort, stopID)
	}
}

func TestLeakStartStopCleanUpAndSnooze(t *testing.T) {
	fb := &fakeBackend{}
	c := NewCenter(fb, ActionCallbacks{})
	t0 := time.Unix(1700000000, 0)

	opts := Options{Enabled: true, ThresholdBytes: 8 * 1073741824, LeakWarnings: true, SnoozeMinutes: 30, StartStop: true}
	srv := ServerAlertInput{
		IdentityKey:  "8080-20-2",
		Port:         8080,
		Name:         "web",
		Framework:    "Next.js",
		MemoryBytes:  1024 * 1048576,
		MemoryGrowth: 600 * 1048576,
		GetsAlerts:   true,
	}
	c.Evaluate([]ServerAlertInput{srv}, opts, t0)
	if len(fb.sent) != 1 {
		t.Fatalf("expected 1 leak alert, got %d", len(fb.sent))
	}
	// Snooze port 8080, then clear and re-trigger leak -> suppressed while snoozed
	fb.handler(1, "snooze")
	srv.MemoryGrowth = 100 * 1048576
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(5*time.Second))
	srv.MemoryGrowth = 700 * 1048576
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(10*time.Second))
	if len(fb.sent) != 1 {
		t.Fatalf("snoozed port should not notify again: %d", len(fb.sent))
	}

	// Start/stop announcements
	srv2 := ServerAlertInput{IdentityKey: "4000-30-3", Port: 4000, Name: "worker", GetsAlerts: true}
	c.Evaluate([]ServerAlertInput{srv, srv2}, opts, t0.Add(15*time.Second))
	c.Evaluate([]ServerAlertInput{srv}, opts, t0.Add(20*time.Second))
	if len(fb.sent) != 3 {
		t.Fatalf("expected start and stop notifications, got %+v", fb.sent)
	}

	c.AnnounceCleanUp([]ServerAlertInput{srv}, true)
	if len(fb.sent) != 4 {
		t.Fatalf("expected cleanup notification, got %d", len(fb.sent))
	}

	if err := c.Close(); err != nil || !fb.closed {
		t.Fatalf("close failed: err=%v closed=%v", err, fb.closed)
	}

	// Paused or non-alerting servers stay quiet; unknown notification ID routes to Details(0)
	var fallbackPort = -1
	c2 := NewCenter(fb, ActionCallbacks{OnDetails: func(port int) { fallbackPort = port }})
	paused := srv
	paused.Paused = true
	c2.Evaluate([]ServerAlertInput{paused, {IdentityKey: "x", Port: 5432, GetsAlerts: false}}, opts, t0.Add(200*time.Second))
	fb.handler(999, "default")
	if fallbackPort != 0 {
		t.Fatalf("expected fallback details port 0, got %d", fallbackPort)
	}
	if formatBytes(2*1073741824) != "2.00 GB" {
		t.Fatalf("unexpected GB format: %s", formatBytes(2*1073741824))
	}
}
