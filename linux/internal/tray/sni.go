package tray

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	sniObjectPath     = dbus.ObjectPath("/StatusNotifierItem")
	menuObjectPath    = dbus.ObjectPath("/MenuBar")
	sniInterface      = "org.kde.StatusNotifierItem"
	menuInterface     = "com.canonical.dbusmenu"
	watcherService    = "org.kde.StatusNotifierWatcher"
	watcherObjectPath = dbus.ObjectPath("/StatusNotifierWatcher")
)

// ErrNoTrayHost indicates no StatusNotifierItem host (KDE Plasma tray or GNOME AppIndicator) is active.
var ErrNoTrayHost = errors.New("no StatusNotifierItem tray host found on session D-Bus; KDE Plasma supports it natively, and GNOME requires the AppIndicator extension (run `devdock list` for CLI output)")

// MenuServer represents a listening port exposed in the tray "Open in Browser" submenu.
type MenuServer struct {
	Port  int
	Title string
	URL   string
}

// Callbacks handles user interactions dispatched from the tray icon and menu.
type Callbacks struct {
	OnToggleWindow func()
	OnOpenSettings func()
	OnRefresh      func()
	OnOpenURL      func(url string)
	OnQuit         func()
}

// Bus abstracts the subset of godbus operations required by Service for testability.
type Bus interface {
	UniqueName() string
	NameHasOwner(name string) (bool, error)
	RequestName(name string) error
	Export(v any, path dbus.ObjectPath, iface string) error
	ExportIntrospectable(node *introspect.Node, path dbus.ObjectPath) error
	ExportProps(path dbus.ObjectPath, props map[string]map[string]*prop.Prop) (PropSetter, error)
	RegisterWatcher(serviceName string) error
	Emit(path dbus.ObjectPath, signal string, values ...any) error
	Close() error
}

// PropSetter updates exported D-Bus properties.
type PropSetter interface {
	SetMust(iface, name string, value any)
}

type sessionBus struct {
	conn *dbus.Conn
}

// NewSessionBus connects to the user's D-Bus session bus.
func NewSessionBus() (Bus, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	return &sessionBus{conn: conn}, nil
}

func (b *sessionBus) UniqueName() string {
	names := b.conn.Names()
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

func (b *sessionBus) NameHasOwner(name string) (bool, error) {
	var owned bool
	err := b.conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, name).Store(&owned)
	return owned, err
}

func (b *sessionBus) RequestName(name string) error {
	reply, err := b.conn.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("D-Bus name %s unavailable (reply %d)", name, reply)
	}
	return nil
}

func (b *sessionBus) Export(v any, path dbus.ObjectPath, iface string) error {
	return b.conn.Export(v, path, iface)
}

func (b *sessionBus) ExportIntrospectable(node *introspect.Node, path dbus.ObjectPath) error {
	return b.conn.Export(introspect.NewIntrospectable(node), path, "org.freedesktop.DBus.Introspectable")
}

func (b *sessionBus) ExportProps(path dbus.ObjectPath, props map[string]map[string]*prop.Prop) (PropSetter, error) {
	return prop.Export(b.conn, path, props)
}

func (b *sessionBus) RegisterWatcher(serviceName string) error {
	obj := b.conn.Object(watcherService, watcherObjectPath)
	return obj.Call(watcherService+".RegisterStatusNotifierItem", 0, serviceName).Store()
}

func (b *sessionBus) Emit(path dbus.ObjectPath, signal string, values ...any) error {
	return b.conn.Emit(path, signal, values...)
}

func (b *sessionBus) Close() error {
	return b.conn.Close()
}

// ToolTip mirrors the SNI (sa(iiay)ss) D-Bus tuple.
type ToolTip struct {
	IconName    string
	IconPixmap  []Pixmap
	Title       string
	Description string
}

// MenuItem mirrors the com.canonical.dbusmenu (ia{sv}av) layout tuple.
type MenuItem struct {
	ID         int32
	Properties map[string]dbus.Variant
	Children   []dbus.Variant
}

// MenuGroupProp mirrors com.canonical.dbusmenu (ia{sv}) items.
type MenuGroupProp struct {
	ID         int32
	Properties map[string]dbus.Variant
}

// Service owns the D-Bus StatusNotifierItem and DBusMenu registration.
type Service struct {
	bus         Bus
	serviceName string
	callbacks   Callbacks
	sniProps    PropSetter
	menuProps   PropSetter

	mu       sync.Mutex
	revision uint32
	servers  []MenuServer
	urlByID  map[int32]string
	closed   bool
}

// Start registers a StatusNotifierItem on bus and notifies the watcher.
func Start(bus Bus, callbacks Callbacks) (*Service, error) {
	if bus == nil {
		return nil, errors.New("nil D-Bus connection")
	}
	hasWatcher, err := bus.NameHasOwner(watcherService)
	if err != nil {
		return nil, fmt.Errorf("check %s: %w", watcherService, err)
	}
	if !hasWatcher {
		return nil, ErrNoTrayHost
	}

	serviceName := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	if err := bus.RequestName(serviceName); err != nil {
		return nil, err
	}

	svc := &Service{
		bus:         bus,
		serviceName: serviceName,
		callbacks:   callbacks,
		revision:    1,
		urlByID:     map[int32]string{},
	}

	pixmap := []Pixmap{RenderIcon(ColonGlyph, 24, false)}
	tip := ToolTip{Title: "DevDock", Description: "No active servers"}

	sniObj := &sniHandler{svc: svc}
	menuObj := &menuHandler{svc: svc}

	if err := bus.Export(sniObj, sniObjectPath, sniInterface); err != nil {
		return nil, err
	}
	sniPropMap := map[string]map[string]*prop.Prop{
		sniInterface: {
			"Category":            {Value: "ApplicationStatus", Writable: false, Emit: prop.EmitTrue},
			"Id":                  {Value: "devdock", Writable: false, Emit: prop.EmitTrue},
			"Title":               {Value: "DevDock", Writable: false, Emit: prop.EmitTrue},
			"Status":              {Value: "Active", Writable: false, Emit: prop.EmitTrue},
			"IconName":            {Value: "", Writable: false, Emit: prop.EmitTrue},
			"IconPixmap":          {Value: pixmap, Writable: false, Emit: prop.EmitTrue},
			"OverlayIconName":     {Value: "", Writable: false, Emit: prop.EmitTrue},
			"AttentionIconName":   {Value: "", Writable: false, Emit: prop.EmitTrue},
			"AttentionIconPixmap": {Value: []Pixmap{RenderIcon(AlertGlyph, 24, true)}, Writable: false, Emit: prop.EmitTrue},
			"ToolTip":             {Value: tip, Writable: false, Emit: prop.EmitTrue},
			"ItemIsMenu":          {Value: false, Writable: false, Emit: prop.EmitTrue},
			"Menu":                {Value: menuObjectPath, Writable: false, Emit: prop.EmitTrue},
		},
	}
	sniProps, err := bus.ExportProps(sniObjectPath, sniPropMap)
	if err != nil {
		return nil, err
	}
	svc.sniProps = sniProps
	if err := bus.ExportIntrospectable(&introspect.Node{
		Name: string(sniObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: sniInterface, Methods: introspect.Methods(sniObj)},
		},
	}, sniObjectPath); err != nil {
		return nil, err
	}

	if err := bus.Export(menuObj, menuObjectPath, menuInterface); err != nil {
		return nil, err
	}
	menuPropMap := map[string]map[string]*prop.Prop{
		menuInterface: {
			"Version":       {Value: uint32(3), Writable: false, Emit: prop.EmitFalse},
			"TextDirection": {Value: "ltr", Writable: false, Emit: prop.EmitFalse},
			"Status":        {Value: "normal", Writable: false, Emit: prop.EmitFalse},
			"IconThemePath": {Value: []string{}, Writable: false, Emit: prop.EmitFalse},
		},
	}
	menuProps, err := bus.ExportProps(menuObjectPath, menuPropMap)
	if err != nil {
		return nil, err
	}
	svc.menuProps = menuProps
	if err := bus.ExportIntrospectable(&introspect.Node{
		Name: string(menuObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: menuInterface, Methods: introspect.Methods(menuObj)},
		},
	}, menuObjectPath); err != nil {
		return nil, err
	}

	if err := bus.RegisterWatcher(serviceName); err != nil {
		return nil, err
	}
	return svc, nil
}

// Update refreshes the tray tooltip, icon, and menu items after a scan.
func (s *Service) Update(count int, attention bool, servers []MenuServer) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.servers = append([]MenuServer(nil), servers...)
	s.revision++
	rev := s.revision
	s.rebuildURLMapLocked()
	s.mu.Unlock()

	title := "DevDock"
	desc := "No active servers"
	if count == 1 {
		title = "DevDock (1 server)"
		desc = "1 active server"
	} else if count > 1 {
		title = fmt.Sprintf("DevDock (%d servers)", count)
		desc = fmt.Sprintf("%d active servers", count)
	}
	glyph := ColonGlyph
	if attention {
		glyph = AlertGlyph
	}
	pixmap := []Pixmap{RenderIcon(glyph, 24, attention)}
	tip := ToolTip{Title: title, Description: desc}

	if s.sniProps != nil {
		s.sniProps.SetMust(sniInterface, "Title", title)
		s.sniProps.SetMust(sniInterface, "IconPixmap", pixmap)
		s.sniProps.SetMust(sniInterface, "ToolTip", tip)
	}
	_ = s.bus.Emit(sniObjectPath, sniInterface+".NewTitle")
	_ = s.bus.Emit(sniObjectPath, sniInterface+".NewIcon")
	_ = s.bus.Emit(sniObjectPath, sniInterface+".NewToolTip")
	_ = s.bus.Emit(menuObjectPath, menuInterface+".LayoutUpdated", rev, int32(0))
}

func (s *Service) rebuildURLMapLocked() {
	clear(s.urlByID)
	for i, srv := range s.servers {
		s.urlByID[int32(100+i)] = srv.URL
	}
}

// Close closes the underlying D-Bus connection.
func (s *Service) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	return s.bus.Close()
}

type sniHandler struct {
	svc *Service
}

func (h *sniHandler) Activate(_, _ int32) *dbus.Error {
	if h.svc.callbacks.OnToggleWindow != nil {
		h.svc.callbacks.OnToggleWindow()
	}
	return nil
}

func (h *sniHandler) SecondaryActivate(_, _ int32) *dbus.Error {
	return nil
}

func (h *sniHandler) ContextMenu(_, _ int32) *dbus.Error {
	return nil
}

func (h *sniHandler) Scroll(_ int32, _ string) *dbus.Error {
	return nil
}

type menuHandler struct {
	svc *Service
}

const (
	menuIDRoot     int32 = 0
	menuIDOpen     int32 = 1
	menuIDBrowser  int32 = 2
	menuIDSep1     int32 = 3
	menuIDSettings int32 = 4
	menuIDRefresh  int32 = 5
	menuIDSep2     int32 = 6
	menuIDQuit     int32 = 7
)

func (h *menuHandler) GetLayout(parentID, recursionDepth int32, _ []string) (uint32, MenuItem, *dbus.Error) {
	h.svc.mu.Lock()
	rev := h.svc.revision
	servers := append([]MenuServer(nil), h.svc.servers...)
	h.svc.mu.Unlock()

	root := buildMenuTree(servers)
	if parentID == menuIDRoot {
		return rev, limitDepth(root, recursionDepth), nil
	}
	if sub, ok := findNode(root, parentID); ok {
		return rev, limitDepth(sub, recursionDepth), nil
	}
	return rev, MenuItem{ID: parentID, Properties: map[string]dbus.Variant{}}, nil
}

func (h *menuHandler) GetGroupProperties(ids []int32, _ []string) ([]MenuGroupProp, *dbus.Error) {
	h.svc.mu.Lock()
	servers := append([]MenuServer(nil), h.svc.servers...)
	h.svc.mu.Unlock()

	root := buildMenuTree(servers)
	out := make([]MenuGroupProp, 0, len(ids))
	for _, id := range ids {
		if node, ok := findNode(root, id); ok {
			out = append(out, MenuGroupProp{ID: node.ID, Properties: node.Properties})
		}
	}
	return out, nil
}

func (h *menuHandler) Event(id int32, eventID string, _ dbus.Variant, _ uint32) *dbus.Error {
	if eventID != "clicked" {
		return nil
	}
	switch id {
	case menuIDOpen:
		if h.svc.callbacks.OnToggleWindow != nil {
			h.svc.callbacks.OnToggleWindow()
		}
	case menuIDSettings:
		if h.svc.callbacks.OnOpenSettings != nil {
			h.svc.callbacks.OnOpenSettings()
		}
	case menuIDRefresh:
		if h.svc.callbacks.OnRefresh != nil {
			h.svc.callbacks.OnRefresh()
		}
	case menuIDQuit:
		if h.svc.callbacks.OnQuit != nil {
			h.svc.callbacks.OnQuit()
		}
	default:
		h.svc.mu.Lock()
		url := h.svc.urlByID[id]
		h.svc.mu.Unlock()
		if url != "" && h.svc.callbacks.OnOpenURL != nil {
			h.svc.callbacks.OnOpenURL(url)
		}
	}
	return nil
}

func (h *menuHandler) AboutToShow(_ int32) (bool, *dbus.Error) {
	return false, nil
}

func buildMenuTree(servers []MenuServer) MenuItem {
	browserChildren := make([]dbus.Variant, 0, len(servers))
	for i, srv := range servers {
		label := fmt.Sprintf("localhost:%d  %s", srv.Port, srv.Title)
		browserChildren = append(browserChildren, dbus.MakeVariant(MenuItem{
			ID: int32(100 + i),
			Properties: map[string]dbus.Variant{
				"label":   dbus.MakeVariant(label),
				"enabled": dbus.MakeVariant(true),
			},
		}))
	}
	children := []dbus.Variant{
		dbus.MakeVariant(MenuItem{
			ID: menuIDOpen,
			Properties: map[string]dbus.Variant{
				"label":   dbus.MakeVariant("Open DevDock"),
				"enabled": dbus.MakeVariant(true),
			},
		}),
		dbus.MakeVariant(MenuItem{
			ID: menuIDBrowser,
			Properties: map[string]dbus.Variant{
				"label":            dbus.MakeVariant("Open in Browser"),
				"enabled":          dbus.MakeVariant(len(servers) > 0),
				"children-display": dbus.MakeVariant("submenu"),
			},
			Children: browserChildren,
		}),
		dbus.MakeVariant(MenuItem{
			ID: menuIDSep1,
			Properties: map[string]dbus.Variant{
				"type": dbus.MakeVariant("separator"),
			},
		}),
		dbus.MakeVariant(MenuItem{
			ID: menuIDSettings,
			Properties: map[string]dbus.Variant{
				"label":   dbus.MakeVariant("Settings…"),
				"enabled": dbus.MakeVariant(true),
			},
		}),
		dbus.MakeVariant(MenuItem{
			ID: menuIDRefresh,
			Properties: map[string]dbus.Variant{
				"label":   dbus.MakeVariant("Refresh"),
				"enabled": dbus.MakeVariant(true),
			},
		}),
		dbus.MakeVariant(MenuItem{
			ID: menuIDSep2,
			Properties: map[string]dbus.Variant{
				"type": dbus.MakeVariant("separator"),
			},
		}),
		dbus.MakeVariant(MenuItem{
			ID: menuIDQuit,
			Properties: map[string]dbus.Variant{
				"label":   dbus.MakeVariant("Quit DevDock"),
				"enabled": dbus.MakeVariant(true),
			},
		}),
	}
	return MenuItem{
		ID: menuIDRoot,
		Properties: map[string]dbus.Variant{
			"children-display": dbus.MakeVariant("submenu"),
		},
		Children: children,
	}
}

func limitDepth(node MenuItem, depth int32) MenuItem {
	if depth == 0 {
		node.Children = nil
		return node
	}
	if depth > 0 {
		limited := make([]dbus.Variant, 0, len(node.Children))
		for _, child := range node.Children {
			if item, ok := child.Value().(MenuItem); ok {
				limited = append(limited, dbus.MakeVariant(limitDepth(item, depth-1)))
			}
		}
		node.Children = limited
	}
	return node
}

func findNode(node MenuItem, id int32) (MenuItem, bool) {
	if node.ID == id {
		return node, true
	}
	for _, child := range node.Children {
		if item, ok := child.Value().(MenuItem); ok {
			if found, ok := findNode(item, id); ok {
				return found, true
			}
		}
	}
	return MenuItem{}, false
}
