package tray

import (
	"errors"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

type fakeProps map[string]map[string]any

func (f fakeProps) SetMust(iface, name string, value any) {
	if f[iface] == nil {
		f[iface] = map[string]any{}
	}
	f[iface][name] = value
}

type fakeBus struct {
	hasWatcher  bool
	requested   string
	watcherArg  string
	exported    map[string]any
	props       map[dbus.ObjectPath]fakeProps
	emitted     []string
	closed      bool
	requestErr  error
	registerErr error
	hasOwnerErr error
}

func newFakeBus(hasWatcher bool) *fakeBus {
	return &fakeBus{
		hasWatcher: hasWatcher,
		exported:   map[string]any{},
		props:      map[dbus.ObjectPath]fakeProps{},
	}
}

func (b *fakeBus) UniqueName() string { return ":1.42" }
func (b *fakeBus) NameHasOwner(_ string) (bool, error) {
	return b.hasWatcher, b.hasOwnerErr
}
func (b *fakeBus) RequestName(name string) error {
	b.requested = name
	return b.requestErr
}
func (b *fakeBus) Export(v any, path dbus.ObjectPath, iface string) error {
	b.exported[string(path)+"#"+iface] = v
	return nil
}
func (b *fakeBus) ExportIntrospectable(node *introspect.Node, path dbus.ObjectPath) error {
	b.exported[string(path)+"#introspect"] = node
	return nil
}
func (b *fakeBus) ExportProps(path dbus.ObjectPath, props map[string]map[string]*prop.Prop) (PropSetter, error) {
	fp := fakeProps{}
	for iface, m := range props {
		for k, p := range m {
			fp.SetMust(iface, k, p.Value)
		}
	}
	b.props[path] = fp
	return fp, nil
}
func (b *fakeBus) RegisterWatcher(serviceName string) error {
	b.watcherArg = serviceName
	return b.registerErr
}
func (b *fakeBus) Emit(path dbus.ObjectPath, signal string, _ ...any) error {
	b.emitted = append(b.emitted, string(path)+":"+signal)
	return nil
}
func (b *fakeBus) Close() error {
	b.closed = true
	return nil
}

func TestRenderIcon(t *testing.T) {
	pix := RenderIcon(ColonGlyph, 24, false)
	if pix.Width != 24 || pix.Height != 24 || len(pix.Pixels) != 24*24*4 {
		t.Fatalf("unexpected pixmap size: %dx%d len=%d", pix.Width, pix.Height, len(pix.Pixels))
	}
	nonZero := 0
	for i := 0; i < len(pix.Pixels); i += 4 {
		if pix.Pixels[i] > 0 {
			nonZero++
		}
	}
	if nonZero == 0 {
		t.Fatal("rendered icon has no opaque pixels")
	}

	alert := RenderIcon(AlertGlyph, 0, true)
	if alert.Width != 24 || alert.Height != 24 {
		t.Fatalf("default icon size mismatch: %dx%d", alert.Width, alert.Height)
	}
}

func TestStartFailsGracefullyWithoutTrayHost(t *testing.T) {
	bus := newFakeBus(false)
	_, err := Start(bus, Callbacks{})
	if !errors.Is(err, ErrNoTrayHost) {
		t.Fatalf("expected ErrNoTrayHost, got %v", err)
	}
	if bus.requested != "" {
		t.Fatal("should not request bus name when watcher is absent")
	}
}

func TestSNIRegistrationCallbacksAndMenu(t *testing.T) {
	bus := newFakeBus(true)
	var toggled, settingsOpened, refreshed, quit bool
	var openedURL string
	svc, err := Start(bus, Callbacks{
		OnToggleWindow: func() { toggled = true },
		OnOpenSettings: func() { settingsOpened = true },
		OnRefresh:      func() { refreshed = true },
		OnOpenURL:      func(u string) { openedURL = u },
		OnQuit:         func() { quit = true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(bus.requested, "org.kde.StatusNotifierItem-") || bus.watcherArg != bus.requested {
		t.Fatalf("unexpected registration: name=%q watcherArg=%q", bus.requested, bus.watcherArg)
	}

	sni := bus.exported[string(sniObjectPath)+"#"+sniInterface].(*sniHandler)
	_ = sni.Activate(10, 20)
	_ = sni.SecondaryActivate(0, 0)
	_ = sni.ContextMenu(0, 0)
	_ = sni.Scroll(1, "vertical")
	if !toggled {
		t.Fatal("Activate did not invoke OnToggleWindow")
	}

	svc.Update(2, true, []MenuServer{
		{Port: 3000, Title: "web", URL: "http://localhost:3000"},
		{Port: 5432, Title: "postgres", URL: "http://localhost:5432"},
	})
	if bus.props[sniObjectPath][sniInterface]["Title"] != "DevDock (2 servers)" {
		t.Fatalf("unexpected title: %v", bus.props[sniObjectPath][sniInterface]["Title"])
	}
	if len(bus.emitted) < 4 {
		t.Fatalf("expected SNI + menu update signals, got %v", bus.emitted)
	}

	menu := bus.exported[string(menuObjectPath)+"#"+menuInterface].(*menuHandler)
	rev, layout, dbusErr := menu.GetLayout(menuIDRoot, 1, nil)
	if dbusErr != nil || rev < 2 || len(layout.Children) != 7 {
		t.Fatalf("unexpected root layout: rev=%d children=%d err=%v", rev, len(layout.Children), dbusErr)
	}
	_, sub, _ := menu.GetLayout(menuIDBrowser, 1, nil)
	if len(sub.Children) != 2 {
		t.Fatalf("expected 2 browser submenu items, got %d", len(sub.Children))
	}
	group, _ := menu.GetGroupProperties([]int32{menuIDOpen, menuIDBrowser}, nil)
	if len(group) != 2 {
		t.Fatalf("expected 2 group props, got %d", len(group))
	}
	_, _ = menu.AboutToShow(menuIDRoot)

	_ = menu.Event(100, "clicked", dbus.Variant{}, 0)
	_ = menu.Event(menuIDSettings, "clicked", dbus.Variant{}, 0)
	_ = menu.Event(menuIDRefresh, "clicked", dbus.Variant{}, 0)
	_ = menu.Event(menuIDQuit, "clicked", dbus.Variant{}, 0)
	if openedURL != "http://localhost:3000" || !settingsOpened || !refreshed || !quit {
		t.Fatalf("unexpected menu events: url=%q settings=%v refreshed=%v quit=%v", openedURL, settingsOpened, refreshed, quit)
	}

	if err := svc.Close(); err != nil || !bus.closed {
		t.Fatalf("close failed: err=%v closed=%v", err, bus.closed)
	}
	// Calling Close or Update after close must be safe no-ops.
	svc.Update(0, false, nil)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}
