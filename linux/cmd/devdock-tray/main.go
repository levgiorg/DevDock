// DevDock Tray is the Linux StatusNotifierItem desktop companion mirroring
// the macOS menu bar app (live listeners, containers, CPU/RAM history, safe
// confirmed controls, opt-in notifications, preferences, and agent sessions).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/levgiorg/DevDock/linux/internal/control"
	"github.com/levgiorg/DevDock/linux/internal/docker"
	"github.com/levgiorg/DevDock/linux/internal/notify"
	"github.com/levgiorg/DevDock/linux/internal/prefs"
	"github.com/levgiorg/DevDock/linux/internal/scan"
	"github.com/levgiorg/DevDock/linux/internal/tray"
	"github.com/levgiorg/DevDock/linux/internal/ui"
)

var version = "development"

const (
	windowWidthDp  = 420
	windowHeightDp = 580
)

type cliConfig struct {
	showWindow   bool
	snapshotPath string
	sampleData   bool
	snapshotPage string
	showVersion  bool
}

func parseArgs(args []string, errout io.Writer) (cliConfig, bool, error) {
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		return cliConfig{showVersion: true}, false, nil
	}
	flags := flag.NewFlagSet("devdock-tray", flag.ContinueOnError)
	flags.SetOutput(errout)
	var cfg cliConfig
	flags.BoolVar(&cfg.showWindow, "window", false, "Open the server list window immediately on launch")
	flags.StringVar(&cfg.snapshotPath, "snapshot", "", "Render a PNG frame to path and exit")
	flags.BoolVar(&cfg.sampleData, "sample", false, "Populate snapshot with deterministic sample servers")
	flags.StringVar(&cfg.snapshotPage, "page", "servers", "Snapshot page: servers, detail, history, sessions, settings")
	flags.Usage = func() {
		fmt.Fprintln(errout, "DevDock Linux Tray\nUsage: devdock-tray [--window] [--snapshot <path.png> [--sample] [--page <page>]] [--version]\n\nRegisters a StatusNotifierItem tray icon (KDE Plasma native, GNOME with AppIndicator).")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return cfg, true, nil
		}
		return cfg, false, err
	}
	if flags.NArg() != 0 {
		return cfg, false, errors.New("unexpected argument; use --help")
	}
	return cfg, false, nil
}

func main() {
	cli, help, err := parseArgs(os.Args[1:], os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "devdock-tray:", scan.Clean(err.Error()))
		os.Exit(2)
	}
	if help {
		return
	}
	if cli.showVersion {
		fmt.Printf("DevDock Tray %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	shaper := ui.NewSystemShaper()
	home, _ := os.UserHomeDir()
	configHome := os.Getenv("XDG_CONFIG_HOME")
	exePath, _ := os.Executable()

	if cli.snapshotPath != "" {
		snap := snapshotForCapture(cli.sampleData, home)
		view := ui.NewView(shaper, ui.Actions{})
		switch cli.snapshotPage {
		case "detail":
			view.SetPage(ui.PageDetail, 3000)
		case "history":
			view.SetPage(ui.PageHistory, 0)
		case "sessions":
			view.SetPage(ui.PageSessions, 0)
		case "settings":
			view.SetPage(ui.PageSettings, 0)
		default:
			view.SetPage(ui.PageServers, 0)
		}
		if err := ui.RenderPNG(cli.snapshotPath, windowWidthDp, windowHeightDp, snap, view); err != nil {
			fmt.Fprintln(os.Stderr, "devdock-tray: snapshot failed:", scan.Clean(err.Error()))
			os.Exit(1)
		}
		return
	}

	controller := newAppController(home, configHome, exePath)
	bus, busErr := tray.NewSessionBus()
	if busErr != nil {
		if !cli.showWindow {
			fmt.Fprintf(os.Stderr, "devdock-tray: cannot connect to D-Bus session bus (%s); run `devdock list` for CLI output\n", scan.Clean(busErr.Error()))
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "devdock-tray: tray disabled (%s)\n", scan.Clean(busErr.Error()))
	} else {
		svc, trayErr := tray.Start(bus, tray.Callbacks{
			OnToggleWindow: controller.toggleWindow,
			OnOpenSettings: func() { controller.openPage(ui.PageSettings, 0) },
			OnRefresh:      controller.triggerScan,
			OnOpenURL:      openLocalURL,
			OnQuit:         controller.quit,
		})
		if trayErr != nil {
			_ = bus.Close()
			if !cli.showWindow {
				fmt.Fprintln(os.Stderr, "devdock-tray:", scan.Clean(trayErr.Error()))
				os.Exit(1)
			}
			fmt.Fprintln(os.Stderr, "devdock-tray: continuing with --window:", scan.Clean(trayErr.Error()))
		} else {
			controller.setTray(svc)
		}
	}

	go controller.scanLoop()
	if cli.showWindow {
		controller.toggleWindow()
	}
	app.Main()
}

type prevContainerCPU struct {
	cpuNS uint64
	at    time.Time
}

type appController struct {
	home       string
	configHome string
	exePath    string
	cliPath    string
	tracker    *scan.HistoryTracker

	mu           sync.Mutex
	cfg          prefs.Config
	colors       map[int]int
	snapshot     ui.Snapshot
	containerCPU map[string]prevContainerCPU
	containerHst map[string][]scan.Sample
	win          *app.Window
	pendingPage  *windowRequest
	traySvc      *tray.Service
	alerts       *notify.Center
	actionError  string
	actionNotice string
	handledClean map[string]bool
	closed       bool

	refreshCh chan struct{}
	quitCh    chan struct{}
}

func newAppController(home, configHome, exePath string) *appController {
	cfg := prefs.Load(configHome, home)
	c := &appController{
		home:         home,
		configHome:   configHome,
		exePath:      exePath,
		cliPath:      prefs.ResolveSiblingCLI(exePath),
		tracker:      scan.NewHistoryTracker(home),
		cfg:          cfg,
		colors:       map[int]int{},
		containerCPU: map[string]prevContainerCPU{},
		containerHst: map[string][]scan.Sample{},
		handledClean: map[string]bool{},
		refreshCh:    make(chan struct{}, 1),
		quitCh:       make(chan struct{}),
	}
	if nb, err := notify.NewDBusBackend(); err == nil {
		c.alerts = notify.NewCenter(nb, notify.ActionCallbacks{
			OnDetails: func(port int) {
				if port > 0 {
					c.openPage(ui.PageDetail, port)
				} else {
					c.openPage(ui.PageServers, 0)
				}
			},
			OnStop: func(port int, identity string) {
				if identity != "" {
					c.navigate(windowRequest{page: ui.PageServers, port: port, stopIdentity: identity})
				}
			},
		})
	} else {
		c.alerts = notify.NewCenter(nil, notify.ActionCallbacks{})
	}
	return c
}

func (c *appController) setTray(svc *tray.Service) {
	c.mu.Lock()
	c.traySvc = svc
	c.mu.Unlock()
}

func (c *appController) triggerScan() {
	select {
	case c.refreshCh <- struct{}{}:
	default:
	}
}

func (c *appController) scanLoop() {
	c.runScan()
	for {
		c.mu.Lock()
		sec := max(c.cfg.ScanIntervalSec, 1)
		c.mu.Unlock()

		timer := time.NewTimer(time.Duration(sec) * time.Second)
		select {
		case <-c.quitCh:
			timer.Stop()
			return
		case <-timer.C:
			c.runScan()
		case <-c.refreshCh:
			timer.Stop()
			c.runScan()
		}
	}
}

func (c *appController) runScan() {
	c.mu.Lock()
	cfg := c.cfg
	prevColors := c.colors
	isWatched := c.win != nil
	c.mu.Unlock()

	now := time.Now()
	var enriched []scan.EnrichedListener
	var stopped []scan.StoppedHost
	var warnings []string
	var sysMemPtr *scan.SystemMemory
	var sysCPUPtr *float64
	var activeSessions []scan.ActiveAgentSession
	var containers []docker.Container
	cStats := map[string]ui.ContainerMetric{}

	if runtime.GOOS != "linux" {
		warnings = append(warnings, "Linux /proc is unavailable on "+runtime.GOOS)
	} else {
		uid := uint32(os.Getuid())
		raw, w := scan.ScanProcesses("/proc", uid)
		warnings = append(warnings, w...)
		enriched, stopped = c.tracker.Enrich("/proc", uid, c.home, raw, now, scan.EnrichOptions{
			MinPort:      cfg.MinPort,
			MaxPort:      cfg.MaxPort,
			ShowBranches: cfg.ShowBranches,
			LinkClaude:   cfg.LinkClaude,
			LinkCodex:    cfg.LinkCodex,
		})
		if sm, ok := scan.ReadSystemMemory("/proc"); ok {
			sysMemPtr = &sm
		}
		if sc, ok := c.tracker.SampleHostCPU("/proc"); ok {
			sysCPUPtr = &sc
		}
		activeSessions = scan.ScanActiveSessions("/proc", c.home, uid, cfg.LinkClaude, cfg.LinkCodex, now)
	}

	if cfg.ShowContainers {
		if socket := docker.DiscoverSocket(); socket != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			client := docker.NewClient(socket)
			list, err := client.List(ctx)
			cancel()
			if err != nil {
				warnings = append(warnings, "Docker: "+scan.Clean(err.Error()))
			} else {
				containers = list
				cStats = c.pollContainerStats(client, list, now, isWatched)
			}
			client.Close()
		}
	}

	autostart := prefs.AutostartEnabled(c.configHome, c.home)
	wtpStatus, wtpPath := prefs.CheckWtp(c.cliPath, c.home)
	snap, nextColors := ui.BuildFullSnapshot(
		enriched, containers, cStats, stopped, activeSessions, warnings,
		sysMemPtr, sysCPUPtr, runtime.NumCPU(), cfg, autostart, wtpStatus, wtpPath,
		prevColors, c.home, uint32(os.Getuid()), now,
	)

	c.mu.Lock()
	snap.ActionError = c.actionError
	snap.ActionNotice = c.actionNotice
	c.colors = nextColors
	c.snapshot = snap
	win := c.win
	svc := c.traySvc
	c.mu.Unlock()

	c.evaluateAlerts(snap, cfg, now)

	if svc != nil {
		running := snap.RunningServers()
		items := make([]tray.MenuServer, 0, len(running))
		for _, r := range running {
			items = append(items, tray.MenuServer{
				Port:  r.Port,
				Title: r.Title(),
				URL:   fmt.Sprintf("http://localhost:%d", r.Port),
			})
		}
		svc.Update(len(running), snap.NeedsAttention(), items)
	}
	if win != nil {
		win.Invalidate()
	}
}

func (c *appController) pollContainerStats(client *docker.Client, list []docker.Container, now time.Time, isWatched bool) map[string]ui.ContainerMetric {
	out := map[string]ui.ContainerMetric{}
	minInterval := 5 * time.Second
	if isWatched {
		minInterval = 1 * time.Second
	}
	active := make(map[string]bool, len(list))
	for _, ctr := range list {
		if !ctr.IsRunning() {
			continue
		}
		c.mu.Lock()
		active[ctr.ID] = true
		prev := c.containerCPU[ctr.ID]
		hst := c.containerHst[ctr.ID]
		c.mu.Unlock()

		var mem uint64
		var cpu float64
		if prev.at.IsZero() || now.Sub(prev.at) >= minInterval {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			st, err := client.Stats(ctx, ctr.ID)
			cancel()
			if err == nil {
				mem = st.MemoryBytes
				if !prev.at.IsZero() && st.CPUNanoseconds >= prev.cpuNS {
					elapsed := now.Sub(prev.at).Seconds()
					if elapsed > 0 {
						cpu = float64(st.CPUNanoseconds-prev.cpuNS) / (elapsed * 1e9) * 100.0
					}
				}
				hst = append(hst[:len(hst):len(hst)], scan.Sample{Time: now, Memory: mem, CPU: cpu})
				cutoff := now.Add(-10 * time.Minute)
				trim := 0
				for trim < len(hst) && hst[trim].Time.Before(cutoff) {
					trim++
				}
				hst = hst[trim:]
				c.mu.Lock()
				c.containerCPU[ctr.ID] = prevContainerCPU{cpuNS: st.CPUNanoseconds, at: now}
				c.containerHst[ctr.ID] = hst
				c.mu.Unlock()
			}
		} else if len(hst) > 0 {
			last := hst[len(hst)-1]
			mem, cpu = last.Memory, last.CPU
		}
		var growth int64
		if len(hst) >= 2 && hst[len(hst)-1].Time.Sub(hst[0].Time) >= 120*time.Second {
			growth = int64(hst[len(hst)-1].Memory) - int64(hst[0].Memory)
		}
		out[ctr.ID] = ui.ContainerMetric{
			MemoryBytes:  mem,
			MemoryGrowth: growth,
			CPU:          cpu,
			History:      hst,
		}
	}
	c.mu.Lock()
	for id := range c.containerCPU {
		if !active[id] {
			delete(c.containerCPU, id)
			delete(c.containerHst, id)
		}
	}
	c.mu.Unlock()
	return out
}

func (c *appController) evaluateAlerts(snap ui.Snapshot, cfg prefs.Config, now time.Time) {
	if c.alerts == nil {
		return
	}
	inputs := make([]notify.ServerAlertInput, 0, len(snap.RunningServers()))
	var cleanUpAlerts []notify.ServerAlertInput
	freshKeys := map[string]bool{}

	for _, r := range snap.RunningServers() {
		getsAlerts := !r.IsProtected || r.IsContainer
		item := notify.ServerAlertInput{
			IdentityKey:  r.IdentityKey,
			Port:         r.Port,
			Name:         r.ProjectName,
			Branch:       r.ListBranch,
			Framework:    r.Framework,
			MemoryBytes:  r.MemoryBytes,
			MemoryGrowth: r.MemoryGrowth,
			WindowLabel:  r.HistorySpanLabel(),
			Paused:       r.Paused,
			GetsAlerts:   getsAlerts,
		}
		inputs = append(inputs, item)
		if r.CleanUpReason != nil && !r.CleanUpReason.IsLeak {
			freshKeys[r.IdentityKey] = true
			c.mu.Lock()
			seen := c.handledClean[r.IdentityKey]
			if !seen {
				c.handledClean[r.IdentityKey] = true
				cleanUpAlerts = append(cleanUpAlerts, item)
			}
			c.mu.Unlock()
		}
	}
	c.mu.Lock()
	for k := range c.handledClean {
		if !freshKeys[k] {
			delete(c.handledClean, k)
		}
	}
	c.mu.Unlock()

	c.alerts.Evaluate(inputs, notify.Options{
		Enabled:        cfg.NotificationsEnabled,
		ThresholdBytes: ui.ThresholdBytes(cfg),
		LeakWarnings:   cfg.LeakWarnings,
		SnoozeMinutes:  cfg.SnoozeMinutes,
		StartStop:      cfg.StartStopAlerts,
	}, now)

	if cfg.CleanUpMode == prefs.CleanUpAsk && cfg.NotificationsEnabled && cfg.CleanUpNotify && len(cleanUpAlerts) > 0 {
		c.alerts.AnnounceCleanUp(cleanUpAlerts, true)
	}
}

type windowRequest struct {
	page         ui.Page
	port         int
	stopIdentity string
}

func (r windowRequest) stopTarget(snap ui.Snapshot) (ui.ServerRow, bool) {
	for _, row := range snap.RunningServers() {
		if row.Port == r.port && r.stopIdentity != "" && row.IdentityKey == r.stopIdentity {
			return row, true
		}
	}
	return ui.ServerRow{}, false
}

func (c *appController) openPage(page ui.Page, port int) {
	c.navigate(windowRequest{page: page, port: port})
}

// Gio widget state belongs to the window's frame loop. Deliver D-Bus
// navigation and notification actions there alongside the latest snapshot.
func (c *appController) navigate(request windowRequest) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.pendingPage = &request
	win := c.ensureWindowLocked()
	c.mu.Unlock()
	win.Invalidate()
}

func (c *appController) toggleWindow() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.win != nil {
		win := c.win
		c.win = nil
		c.pendingPage = nil
		c.mu.Unlock()
		win.Perform(system.ActionClose)
		return
	}
	c.ensureWindowLocked()
	c.mu.Unlock()
}

func (c *appController) ensureWindowLocked() *app.Window {
	if c.win != nil {
		return c.win
	}
	win := new(app.Window)
	win.Option(
		app.Title("DevDock"),
		app.Size(unit.Dp(windowWidthDp), unit.Dp(windowHeightDp)),
		app.MinSize(unit.Dp(380), unit.Dp(360)),
	)
	view := ui.NewView(ui.NewSystemShaper(), c.uiActions())
	c.win = win
	go c.runWindow(win, view)
	return win
}

func (c *appController) uiActions() ui.Actions {
	return ui.Actions{
		OnRefresh: c.triggerScan,
		OnQuit:    c.quit,
		OnOpenURL: openLocalURL,
		OnOpenDir: func(path string) {
			c.mu.Lock()
			editor := c.cfg.PreferredEditor
			c.mu.Unlock()
			openInEditor(path, editor)
		},
		OnCopy: func(text, label string) {
			if err := copyClipboard(text); err != nil {
				c.setBanner(err.Error(), true)
			} else {
				c.setBanner("Copied "+label, false)
			}
		},
		OnStopServer: func(srv ui.ServerRow) {
			go c.performServerAction("stop", srv)
		},
		OnRestartServer: func(srv ui.ServerRow) {
			go c.performServerAction("restart", srv)
		},
		OnTogglePause: func(srv ui.ServerRow) {
			action := "pause"
			if srv.Paused {
				action = "unpause"
			}
			go c.performServerAction(action, srv)
		},
		OnStartContainer: func(srv ui.ServerRow) {
			go c.performServerAction("start", srv)
		},
		OnStopSection: func(sec ui.ServerSection) {
			go func() {
				seen := map[string]bool{}
				for _, r := range sec.Servers {
					if r.IsContainer && r.ContainerRun && !seen[r.ContainerID] {
						seen[r.ContainerID] = true
						if err := control.ContainerAction("", r.ContainerID, "stop"); err != nil {
							c.setBanner(err.Error(), true)
						}
					}
				}
				c.triggerScan()
			}()
		},
		OnSaveConfig: func(cfg prefs.Config) {
			norm := cfg.Normalized()
			if err := prefs.Save(c.configHome, c.home, norm); err != nil {
				c.setBanner(err.Error(), true)
				return
			}
			c.mu.Lock()
			c.cfg = norm
			c.mu.Unlock()
			c.triggerScan()
		},
		OnSetAutostart: func(enabled bool) {
			if err := prefs.SetAutostart(c.configHome, c.home, c.exePath, enabled); err != nil {
				c.setBanner(err.Error(), true)
				return
			}
			c.triggerScan()
		},
		OnInstallWtp: func() {
			if err := prefs.InstallWtp(c.cliPath, c.home); err != nil {
				c.setBanner(err.Error(), true)
				return
			}
			c.setBanner("Installed ~/.local/bin/wtp", false)
			c.triggerScan()
		},
		OnUninstallWtp: func() {
			if err := prefs.UninstallWtp(c.cliPath, c.home); err != nil {
				c.setBanner(err.Error(), true)
				return
			}
			c.setBanner("Removed ~/.local/bin/wtp", false)
			c.triggerScan()
		},
		OnClearBanner: func() {
			c.mu.Lock()
			c.actionError = ""
			c.actionNotice = ""
			c.snapshot.ActionError = ""
			c.snapshot.ActionNotice = ""
			w := c.win
			c.mu.Unlock()
			if w != nil {
				w.Invalidate()
			}
		},
	}
}

func (c *appController) performServerAction(action string, srv ui.ServerRow) {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	var err error
	if srv.IsContainer {
		err = control.ContainerAction("", srv.ContainerID, action)
	} else {
		delay := time.Duration(max(cfg.ForceQuitSeconds, 1)) * time.Second
		target := srv.ControlTarget()
		prot := cfg.ProtectedSet()
		switch action {
		case "stop":
			err = control.Stop(target, "/proc", prot, delay, nil)
		case "restart":
			err = control.Restart(target, "/proc", prot, delay, nil)
		case "pause":
			err = control.Pause(target, "/proc", prot, nil)
		case "unpause":
			err = control.Resume(target, "/proc", prot, nil)
		}
	}
	if err != nil {
		c.setBanner(err.Error(), true)
	}
	c.triggerScan()
}

func (c *appController) setBanner(msg string, isErr bool) {
	c.mu.Lock()
	if isErr {
		c.actionNotice = ""
		c.actionError = scan.Clean(msg)
	} else {
		c.actionError = ""
		c.actionNotice = scan.Clean(msg)
	}
	c.snapshot.ActionError = c.actionError
	c.snapshot.ActionNotice = c.actionNotice
	w := c.win
	c.mu.Unlock()
	if w != nil {
		w.Invalidate()
	}
}

func (c *appController) runWindow(win *app.Window, view *ui.View) {
	var ops op.Ops
	for {
		switch e := win.Event().(type) {
		case app.DestroyEvent:
			c.mu.Lock()
			standalone := c.win == win && c.traySvc == nil
			if c.win == win {
				c.win = nil
				c.pendingPage = nil
			}
			c.mu.Unlock()
			if standalone {
				c.quit()
			}
			return
		case app.FrameEvent:
			c.mu.Lock()
			snap := c.snapshot
			var request *windowRequest
			if c.win == win {
				request = c.pendingPage
				c.pendingPage = nil
			}
			c.mu.Unlock()
			if request != nil {
				view.SetPage(request.page, request.port)
				if request.stopIdentity != "" {
					if row, ok := request.stopTarget(snap); ok {
						view.PromptStop(row)
					} else {
						c.setBanner("The service from this notification is no longer running.", false)
					}
				}
			}

			gtx := app.NewContext(&ops, e)
			view.Layout(gtx, snap)
			e.Frame(gtx.Ops)
		}
	}
}

func (c *appController) quit() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	win := c.win
	svc := c.traySvc
	alerts := c.alerts
	c.win = nil
	c.pendingPage = nil
	c.traySvc = nil
	c.mu.Unlock()

	close(c.quitCh)
	if alerts != nil {
		_ = alerts.Close()
	}
	if svc != nil {
		_ = svc.Close()
	}
	if win != nil {
		win.Perform(system.ActionClose)
	}
	os.Exit(0)
}

func snapshotForCapture(sample bool, home string) ui.Snapshot {
	now := time.Now()
	cfg := prefs.DefaultConfig()
	if !sample {
		return ui.Snapshot{HasScanned: true, Now: now, Config: cfg}
	}
	cfg.CleanUpMode = prefs.CleanUpAsk
	hist := []scan.Sample{
		{Time: now.Add(-8 * time.Minute), Memory: 120 * 1048576, CPU: 1.2},
		{Time: now.Add(-6 * time.Minute), Memory: 165 * 1048576, CPU: 3.8},
		{Time: now.Add(-4 * time.Minute), Memory: 210 * 1048576, CPU: 6.4},
		{Time: now.Add(-2 * time.Minute), Memory: 228 * 1048576, CPU: 2.1},
		{Time: now, Memory: 245 * 1048576, CPU: 1.9},
	}
	leakHist := []scan.Sample{
		{Time: now.Add(-8 * time.Minute), Memory: 420 * 1048576, CPU: 4.5},
		{Time: now.Add(-4 * time.Minute), Memory: 710 * 1048576, CPU: 9.2},
		{Time: now, Memory: 1090 * 1048576, CPU: 14.0},
	}
	listeners := []scan.EnrichedListener{
		{
			Listener:       scan.Listener{Port: 3000, Address: "127.0.0.1", PID: 14208, Name: "node", Directory: "/home/dev/projects/devdock-web", Branch: "feat/linux-tray", MemoryBytes: 245 * 1048576},
			RootPID:        14200,
			DirectoryAlive: true,
			Command:        "next dev -p 3000",
			Project:        scan.ProjectInfo{Name: "devdock-web", Root: "/home/dev/projects/devdock-web", Framework: "Next.js 15", Branch: "feat/linux-tray"},
			Agent:          &scan.AgentSession{Kind: scan.AgentClaudeCode, ID: "11111111-1111-4111-8111-111111111111", Title: "Linux tray parity"},
			CPU:            1.9,
			History:        hist,
			StartedAt:      now.Add(-3 * time.Hour),
			LastActive:     now,
			Processes: []scan.ProcessNode{
				{PID: 14200, Name: "npm run dev", Depth: 0, MemoryBytes: 42 * 1048576},
				{PID: 14208, Name: "next-server", Depth: 1, MemoryBytes: 203 * 1048576},
			},
		},
		{
			Listener:       scan.Listener{Port: 6006, Address: "127.0.0.1", PID: 15102, Name: "python3", Directory: "/home/dev/projects/ml-api", Branch: "fix/worker-pool", MemoryBytes: 1090 * 1048576},
			RootPID:        15102,
			DirectoryAlive: true,
			Command:        "uvicorn app:main --port 6006",
			Project:        scan.ProjectInfo{Name: "ml-api", Root: "/home/dev/projects/ml-api", Framework: "Uvicorn", Branch: "fix/worker-pool"},
			CPU:            14.0,
			History:        leakHist,
			StartedAt:      now.Add(-2 * time.Hour),
			LastActive:     now,
			Processes:      []scan.ProcessNode{{PID: 15102, Name: "uvicorn", Depth: 0, MemoryBytes: 1090 * 1048576}},
		},
	}
	containers := []docker.Container{
		{ID: strings.Repeat("a", 64), Name: "devdock-redis", Image: "redis:7-alpine", State: "running", ComposeProject: "devstack", ComposeService: "redis", Ports: []string{"127.0.0.1:6379 -> 6379/tcp"}},
		{ID: strings.Repeat("b", 64), Name: "devdock-postgres", Image: "ghcr.io/library/postgres:16", State: "exited", ComposeProject: "devstack", ComposeService: "postgres", Ports: []string{"127.0.0.1:5432 -> 5432/tcp"}},
	}
	cStats := map[string]ui.ContainerMetric{
		strings.Repeat("a", 64): {MemoryBytes: 64 * 1048576, CPU: 0.4, History: hist, StartedAt: now.Add(-time.Hour)},
	}
	stopped := []scan.StoppedHost{{Port: 5173, Name: "docs", Context: "docs-portal", StoppedAt: now.Add(-12 * time.Minute)}}
	sessions := []scan.ActiveAgentSession{{Kind: scan.AgentClaudeCode, PID: 13900, Directory: "/home/dev/projects/devdock-web", SessionID: "11111111-1111-4111-8111-111111111111"}}
	sysMem := &scan.SystemMemory{Total: 16 * 1073741824, Used: 5400 * 1048576}
	sysCPU := 11.4
	snap, _ := ui.BuildFullSnapshot(
		listeners, containers, cStats, stopped, sessions, nil,
		sysMem, &sysCPU, 8, cfg, false, prefs.WtpNotInstalled, "",
		nil, "/home/dev", 1000, now,
	)
	return snap
}

func validLocalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil {
		return false
	}
	host := u.Hostname()
	if host != "localhost" && host != "127.0.0.1" {
		return false
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port >= 1 && port <= 65535
}

func openLocalURL(raw string) {
	if !validLocalURL(raw) {
		return
	}
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	_ = exec.Command(cmd, raw).Start()
}

func openInEditor(dir, preferred string) {
	if dir == "" || !filepath.IsAbs(dir) {
		return
	}
	candidates := []string{"cursor", "code", "zed", "subl"}
	if preferred == "files" {
		_ = exec.Command("xdg-open", dir).Start()
		return
	}
	if preferred != "" && preferred != "auto" {
		candidates = append([]string{preferred}, candidates...)
	}
	for _, bin := range candidates {
		if path, err := exec.LookPath(bin); err == nil {
			_ = exec.Command(path, dir).Start()
			return
		}
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	_ = exec.Command(opener, dir).Start()
}

func copyClipboard(text string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("pbcopy")
	} else if _, err := exec.LookPath("wl-copy"); err == nil && os.Getenv("WAYLAND_DISPLAY") != "" {
		cmd = exec.Command("wl-copy")
	} else if _, err := exec.LookPath("xclip"); err == nil {
		cmd = exec.Command("xclip", "-selection", "clipboard")
	} else if _, err := exec.LookPath("xsel"); err == nil {
		cmd = exec.Command("xsel", "--clipboard", "--input")
	} else {
		return errors.New("install wl-copy, xclip, or xsel to copy to clipboard")
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
