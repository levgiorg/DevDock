package ui

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/levgiorg/DevDock/linux/internal/docker"
	"github.com/levgiorg/DevDock/linux/internal/prefs"
	"github.com/levgiorg/DevDock/linux/internal/scan"
)

func sampleFullSnapshot(t *testing.T) Snapshot {
	t.Helper()
	dir := t.TempDir()
	now := time.Unix(1700000600, 0)
	hist := []scan.Sample{
		{Time: now.Add(-6 * time.Minute), Memory: 120 * 1048576, CPU: 1.5},
		{Time: now.Add(-3 * time.Minute), Memory: 190 * 1048576, CPU: 4.2},
		{Time: now, Memory: 245 * 1048576, CPU: 2.8},
	}
	leakHist := []scan.Sample{
		{Time: now.Add(-6 * time.Minute), Memory: 300 * 1048576, CPU: 8.0},
		{Time: now, Memory: 950 * 1048576, CPU: 12.4},
	}

	listeners := []scan.EnrichedListener{
		{
			Listener: scan.Listener{
				Port: 3000, Address: "127.0.0.1", PID: 14208, Name: "node",
				Executable: "/usr/bin/node", Directory: dir, Branch: "feat/linux-tray",
				StartTicks: "100", MemoryBytes: 245 * 1048576,
			},
			RootPID:        14200,
			DirectoryAlive: true,
			Command:        "next dev -p 3000",
			LaunchArgs:     []string{"/usr/bin/node", "next", "dev"},
			LaunchDir:      dir,
			Project:        scan.ProjectInfo{Name: "devdock-web", Root: dir, Framework: "Next.js 15", Branch: "feat/linux-tray"},
			Agent:          &scan.AgentSession{Kind: scan.AgentClaudeCode, ID: "11111111-1111-4111-8111-111111111111", Title: "Build Linux tray"},
			CPU:            2.8,
			Connections:    2,
			History:        hist,
			StartedAt:      now.Add(-2 * time.Hour),
			LastActive:     now,
			Processes: []scan.ProcessNode{
				{PID: 14200, Name: "npm run dev", Depth: 0, MemoryBytes: 45 * 1048576},
				{PID: 14208, Name: "next-server", Depth: 1, MemoryBytes: 200 * 1048576},
			},
		},
		{
			Listener: scan.Listener{
				Port: 6006, Address: "127.0.0.1", PID: 15102, Name: "python3",
				Executable: "/usr/bin/python3", Directory: "/home/dev/projects/ml-api",
				StartTicks: "200", MemoryBytes: 950 * 1048576,
			},
			RootPID:        15102,
			DirectoryAlive: true,
			Command:        "uvicorn app:main",
			Project:        scan.ProjectInfo{Name: "ml-api", Framework: "Uvicorn"},
			CPU:            12.4,
			History:        leakHist,
			StartedAt:      now.Add(-5 * time.Hour),
			LastActive:     now.Add(-5 * time.Hour),
			Processes:      []scan.ProcessNode{{PID: 15102, Name: "uvicorn", Depth: 0, MemoryBytes: 950 * 1048576}},
		},
	}

	containers := []docker.Container{
		{
			ID: strings.Repeat("a", 64), Name: "devdock-redis", Image: "redis:7-alpine", State: "running",
			ComposeProject: "devstack", ComposeService: "redis",
			Ports: []string{"127.0.0.1:6379 -> 6379/tcp"},
		},
		{
			ID: strings.Repeat("b", 64), Name: "devdock-postgres", Image: "ghcr.io/library/postgres:16", State: "exited",
			ComposeProject: "devstack", ComposeService: "postgres",
			Ports: []string{"127.0.0.1:5432 -> 5432/tcp"},
		},
	}
	cStats := map[string]ContainerMetric{
		strings.Repeat("a", 64): {MemoryBytes: 64 * 1048576, CPU: 0.4, History: hist, StartedAt: now.Add(-time.Hour)},
	}
	stopped := []scan.StoppedHost{{Port: 5173, Name: "docs", Context: "docs-portal", StoppedAt: now.Add(-10 * time.Minute)}}
	sessions := []scan.ActiveAgentSession{{Kind: scan.AgentClaudeCode, PID: 1200, Directory: "/home/dev/projects/devdock-web", SessionID: "11111111-1111-4111-8111-111111111111"}}
	sysMem := &scan.SystemMemory{Total: 16 * 1073741824, Used: 6 * 1073741824}
	sysCPU := 14.5
	cfg := prefs.DefaultConfig()
	cfg.CleanUpMode = prefs.CleanUpAsk

	snap, _ := BuildFullSnapshot(
		listeners, containers, cStats, stopped, sessions, nil,
		sysMem, &sysCPU, 8, cfg, true, prefs.WtpInstalled, "/home/dev/.local/bin/wtp",
		nil, "/home/dev", 1000, now,
	)
	return snap
}

func TestFullSnapshotDerivedState(t *testing.T) {
	snap := sampleFullSnapshot(t)
	if len(snap.RunningServers()) != 3 || len(snap.StoppedContainers()) != 1 {
		t.Fatalf("unexpected running/stopped counts: run=%d stop=%d", len(snap.RunningServers()), len(snap.StoppedContainers()))
	}
	if !snap.NeedsAttention() {
		t.Fatal("expected attention for leaking 6006 server")
	}
	suggested := snap.SuggestedCleanUpPorts()
	if !suggested[6006] || suggested[3000] {
		t.Fatalf("unexpected suggested cleanup ports: %+v", suggested)
	}
	sections := ArrangeSections(snap.RunningServers(), SortPort, nil)
	if len(sections) != 2 || sections[1].Title != "devstack" {
		t.Fatalf("unexpected sections: %+v", sections)
	}
	if FormatPercent(0) != "0%" || FormatPercent(0.05) != "<0.1%" || FormatPercent(3.4) != "3.4%" || FormatPercent(15) != "15%" {
		t.Fatal("unexpected percent formatting")
	}
	if FormatDuration(30*time.Second) != "<1m" || FormatDuration(90*time.Minute) != "1h 30m" || FormatShortDuration(48*time.Hour) != "2d" {
		t.Fatal("unexpected duration formatting")
	}
	if FormatTotalMemory(4900*1048576) != "4.8 GB" {
		t.Fatalf("unexpected total format: %s", FormatTotalMemory(4900*1048576))
	}
}

func TestLayoutAllPagesAndModals(t *testing.T) {
	snap := sampleFullSnapshot(t)
	shaper := NewSystemShaper()
	view := NewView(shaper, Actions{})
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(420, 560)),
		Locale:      system.Locale{Language: "en", Direction: system.LTR},
	}

	pages := []struct {
		page Page
		port int
	}{
		{PageServers, 0},
		{PageDetail, 3000},
		{PageHistory, 0},
		{PageSessions, 0},
		{PageSettings, 0},
	}
	for _, p := range pages {
		ops.Reset()
		view.SetPage(p.page, p.port)
		if p.page == PageDetail {
			view.detailInfoExpanded = true
			view.detailProcExpanded = true
		}
		dims := view.Layout(gtx, snap)
		if dims.Size != image.Pt(420, 560) {
			t.Fatalf("unexpected page %v size: %v", p.page, dims.Size)
		}
	}

	// Render Clean up mode + Confirmation modal + Alert banner
	ops.Reset()
	view.SetPage(PageServers, 0)
	view.enterSelectionMode(modeCleanUp, snap)
	snap.ActionError = "Action test error"
	view.PromptStop(snap.RunningServers()[0])
	dims := view.Layout(gtx, snap)
	if dims.Size != image.Pt(420, 560) {
		t.Fatalf("unexpected modal size: %v", dims.Size)
	}

	// Exercise all Settings tabs and sort modes
	for _, tab := range []settingsTab{tabGeneral, tabAlerts, tabCleanUp, tabIntegrations} {
		ops.Reset()
		view.pendingConfirm = nil
		view.SetPage(PageSettings, 0)
		view.settingsTab = tab
		if d := view.Layout(gtx, snap); d.Size != image.Pt(420, 560) {
			t.Fatalf("unexpected settings tab %v size: %v", tab, d.Size)
		}
	}
	for _, sortMode := range []ServerSort{SortUsage, SortRecency, SortName, SortPort} {
		rows := append([]ServerRow(nil), snap.RunningServers()...)
		SortServers(rows, sortMode)
		if len(rows) != 3 {
			t.Fatalf("sort lost rows for %s", sortMode)
		}
	}

	// Test selection, confirmation callbacks, and status variants
	srv0 := snap.RunningServers()[0]
	var stoppedCalled, restartedCalled, pausedCalled, startedCalled, secStoppedCalled bool
	viewWithActions := NewView(shaper, Actions{
		OnStopServer:     func(ServerRow) { stoppedCalled = true },
		OnRestartServer:  func(ServerRow) { restartedCalled = true },
		OnTogglePause:    func(ServerRow) { pausedCalled = true },
		OnStartContainer: func(ServerRow) { startedCalled = true },
		OnStopSection:    func(ServerSection) { secStoppedCalled = true },
	})
	viewWithActions.requestStop(srv0, true)
	viewWithActions.pendingConfirm.Run()
	viewWithActions.requestRestart(srv0)
	viewWithActions.pendingConfirm.Run()
	viewWithActions.requestTogglePause(srv0)
	viewWithActions.pendingConfirm.Run()
	viewWithActions.requestStart(snap.StoppedContainers()[0])
	viewWithActions.pendingConfirm.Run()
	viewWithActions.requestStopSection(ArrangeSections(snap.RunningServers(), SortPort, nil)[1])
	viewWithActions.pendingConfirm.Run()
	if !stoppedCalled || !restartedCalled || !pausedCalled || !startedCalled || !secStoppedCalled {
		t.Fatalf("expected all action callbacks invoked")
	}

	// Exercise Pause multiple and empty states
	view.selMode = modeNone
	view.enterSelectionMode(modePauseMany, snap)
	view.togglePortSelection(srv0)
	if !view.isSelected(srv0) || len(view.selectedServers(snap.RunningServers())) != 1 {
		t.Fatal("expected port 3000 selected in pause mode")
	}
	view.applySelectionMode(snap)
	if view.pendingConfirm == nil {
		t.Fatal("expected confirmation request for pause multiple")
	}
	view.pendingConfirm = nil
	ops.Reset()
	view.SetPage(PageHistory, 0)
	_ = view.Layout(gtx, Snapshot{HasScanned: true})
	ops.Reset()
	view.SetPage(PageSessions, 0)
	_ = view.Layout(gtx, Snapshot{HasScanned: true})
}

func TestRenderAllPagesHeadless(t *testing.T) {
	snap := sampleFullSnapshot(t)
	shaper := NewSystemShaper()
	view := NewView(shaper, Actions{})
	out := filepath.Join(t.TempDir(), "detail.png")
	view.SetPage(PageDetail, 3000)
	view.detailInfoExpanded = true
	view.detailProcExpanded = true
	if err := RenderPNG(out, 420, 620, snap, view); err != nil {
		t.Skipf("headless GPU unavailable: %v", err)
	}
}
