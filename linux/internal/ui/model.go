package ui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/levgiorg/DevDock/linux/internal/control"
	"github.com/levgiorg/DevDock/linux/internal/docker"
	"github.com/levgiorg/DevDock/linux/internal/prefs"
	"github.com/levgiorg/DevDock/linux/internal/scan"
)

// ServerSort orders rows on the home page.
type ServerSort string

const (
	SortPort    ServerSort = "port"
	SortUsage   ServerSort = "usage"
	SortRecency ServerSort = "recency"
	SortName    ServerSort = "name"
)

// ServerStatus represents the health/lifecycle state of a server row.
type ServerStatus string

const (
	StatusRunning   ServerStatus = "running"
	StatusAttention ServerStatus = "attention"
	StatusIdle      ServerStatus = "idle"
	StatusPaused    ServerStatus = "paused"
)

// CleanUpReason explains why a server is suggested for Clean up.
type CleanUpReason struct {
	Label  string
	IsLeak bool
}

// ServerRow is the unified immutable UI model for a native listener or Docker container port.
type ServerRow struct {
	IdentityKey    string
	Port           int
	Addresses      []string
	PID            int
	RootPID        int
	UID            uint32
	StartTicks     string
	ProcessName    string
	Executable     string
	Command        string
	LaunchArgs     []string
	LaunchDir      string
	ProjectName    string
	ProjectRoot    string
	Framework      string
	Directory      string
	AbbrevDir      string
	DirectoryAlive bool
	Branch         string
	ListBranch     string
	IsWorktree     bool
	WorktreeName   string
	MemoryBytes    uint64
	MemoryGrowth   int64
	CPU            float64
	Connections    int
	History        []scan.Sample
	StartedAt      time.Time
	LastActive     time.Time
	Processes      []scan.ProcessNode
	Agent          *scan.AgentSession
	Paused         bool
	IsProtected    bool
	SharedPort     bool
	MultiPort      bool
	ControlWarning string
	ColorIndex     int
	CleanUpReason  *CleanUpReason

	IsContainer    bool
	ContainerID    string
	ContainerShort string
	ContainerName  string
	ContainerImage string
	ShortImage     string
	ContainerState string
	ContainerRun   bool
	ComposeProject string
	ComposeService string
	PortMappings   []string
}

// Title returns the primary row label matching macOS Server.listTitle.
func (r ServerRow) Title() string {
	if r.IsContainer {
		if r.ComposeService != "" {
			return strings.ReplaceAll(r.ComposeService, "-", " ")
		}
		return strings.ReplaceAll(r.ContainerName, "-", " ")
	}
	if r.ListBranch != "" {
		return strings.ReplaceAll(r.ListBranch, "-", " ")
	}
	return strings.ReplaceAll(r.ProjectName, "-", " ")
}

// Status computes running, attention, idle, or paused matching macOS Server.status.
func (r ServerRow) Status(thresholdBytes uint64, now time.Time) ServerStatus {
	if r.IsContainer && !r.ContainerRun {
		return StatusIdle
	}
	if r.Paused {
		return StatusPaused
	}
	if !r.IsContainer && !r.DirectoryAlive {
		return StatusIdle
	}
	if (thresholdBytes > 0 && r.MemoryBytes >= thresholdBytes) || r.MemoryGrowth >= 500*1048576 {
		return StatusAttention
	}
	if !r.IsContainer && !r.LastActive.IsZero() && now.Sub(r.LastActive) > time.Hour {
		return StatusIdle
	}
	return StatusRunning
}

// Subtitle returns the secondary context line for the Servers row.
func (r ServerRow) Subtitle(thresholdBytes uint64, now time.Time) string {
	if r.ControlWarning != "" {
		return r.ControlWarning
	}
	status := r.Status(thresholdBytes, now)
	if status == StatusAttention {
		if r.MemoryGrowth >= 500*1048576 {
			return fmt.Sprintf("+%s in %s", FormatBytes(uint64(r.MemoryGrowth)), r.HistorySpanLabel())
		}
		return fmt.Sprintf("Over %.1f GB", float64(thresholdBytes)/1073741824.0)
	}
	if r.IsContainer {
		if !r.ContainerRun {
			return "Stopped · " + r.ShortImage
		}
		stateText := r.uptimeLabel(now)
		if r.Paused {
			stateText = "paused"
		}
		var parts []string
		if r.ShortImage != "" {
			parts = append(parts, r.ShortImage)
		}
		if stateText != "" {
			parts = append(parts, stateText)
		}
		return strings.Join(parts, " · ")
	}
	if !r.DirectoryAlive && !r.Paused {
		return "Worktree deleted · idle " + FormatShortDuration(now.Sub(r.LastActive))
	}
	var parts []string
	if r.Agent != nil {
		parts = append(parts, string(r.Agent.Kind))
	}
	if r.Branch != "" && r.ProjectName != "" {
		parts = append(parts, strings.ReplaceAll(r.ProjectName, "-", " "))
	} else if r.AbbrevDir != "" {
		parts = append(parts, r.AbbrevDir)
	}
	if r.Paused {
		parts = append(parts, "paused")
	} else if !r.LastActive.IsZero() && now.Sub(r.LastActive) > time.Hour {
		parts = append(parts, "idle "+FormatShortDuration(now.Sub(r.LastActive)))
	} else if up := r.uptimeLabel(now); up != "" {
		parts = append(parts, up)
	}
	return strings.Join(parts, " · ")
}

func (r ServerRow) uptimeLabel(now time.Time) string {
	if r.StartedAt.IsZero() || now.Before(r.StartedAt) {
		return ""
	}
	return "up " + FormatShortDuration(now.Sub(r.StartedAt))
}

// HistorySpanLabel formats the duration covered by r.History.
func (r ServerRow) HistorySpanLabel() string {
	if len(r.History) < 2 {
		return "10m"
	}
	return FormatDuration(r.History[len(r.History)-1].Time.Sub(r.History[0].Time))
}

// CanRestart reports whether Restart is allowed for this server.
func (r ServerRow) CanRestart() bool {
	if r.IsContainer {
		return r.ContainerRun
	}
	if r.IsProtected || !r.DirectoryAlive || r.ControlWarning != "" {
		return false
	}
	return control.CanLaunch(r.ControlTarget())
}

// ControlTarget converts ServerRow into an immutable control.Target for verified signalling.
func (r ServerRow) ControlTarget() control.Target {
	return control.Target{
		PID:         r.PID,
		UID:         r.UID,
		StartTicks:  r.StartTicks,
		Executable:  r.Executable,
		Directory:   r.Directory,
		Port:        r.Port,
		ProcessName: r.ProcessName,
		IsContainer: r.IsContainer,
		LaunchArgs:  r.LaunchArgs,
		LaunchDir:   r.LaunchDir,
	}
}

// ServerSection groups native rows first, then Compose project or Docker sections.
type ServerSection struct {
	ID      string
	Title   string
	Detail  string
	Memory  uint64
	Servers []ServerRow
}

// HostMemorySegment models one slice of the segmented host memory bar.
type HostMemorySegment struct {
	ID         string
	Name       string
	Bytes      uint64
	Fraction   float64
	ColorIndex int
	Kind       string // "native", "other", "available"
}

// Snapshot is an immutable UI frame state produced by background polling.
type Snapshot struct {
	Now              time.Time
	Servers          []ServerRow
	StoppedHosts     []scan.StoppedHost
	ActiveSessions   []scan.ActiveAgentSession
	Warnings         []string
	SystemMemory     *scan.SystemMemory
	SystemCPU        *float64
	TotalServerMem   uint64
	ServersShareCPU  float64
	HostSegments     []HostMemorySegment
	HasScanned       bool
	Config           prefs.Config
	AutostartEnabled bool
	WtpStatus        prefs.WtpStatus
	WtpPath          string
	ActionError      string
	ActionNotice     string
}

// RunningServers returns all native listeners and running/paused containers.
func (s Snapshot) RunningServers() []ServerRow {
	var out []ServerRow
	for _, r := range s.Servers {
		if !r.IsContainer || r.ContainerRun {
			out = append(out, r)
		}
	}
	return out
}

// StoppedContainers returns exited/created Docker containers with configured ports.
func (s Snapshot) StoppedContainers() []ServerRow {
	var out []ServerRow
	for _, r := range s.Servers {
		if r.IsContainer && !r.ContainerRun {
			out = append(out, r)
		}
	}
	return out
}

// PausableServers returns non-protected running servers not already paused.
func (s Snapshot) PausableServers() []ServerRow {
	var out []ServerRow
	for _, r := range s.RunningServers() {
		if !r.IsProtected && !r.Paused {
			out = append(out, r)
		}
	}
	return out
}

// SuggestedCleanUpPorts returns ports preselected in Clean up mode (excludes leaks).
func (s Snapshot) SuggestedCleanUpPorts() map[int]bool {
	out := map[int]bool{}
	for _, r := range s.RunningServers() {
		if r.CleanUpReason != nil && !r.CleanUpReason.IsLeak {
			out[r.Port] = true
		}
	}
	return out
}

// NeedsAttention reports whether any running server is over threshold or leaking.
func (s Snapshot) NeedsAttention() bool {
	thresh := ThresholdBytes(s.Config)
	for _, r := range s.RunningServers() {
		if r.Status(thresh, s.Now) == StatusAttention {
			return true
		}
	}
	return false
}

// ThresholdBytes converts Config.ThresholdGB into bytes.
func ThresholdBytes(cfg prefs.Config) uint64 {
	gb := cfg.ThresholdGB
	if gb <= 0 {
		gb = 2.0
	}
	return uint64(gb * 1073741824.0)
}

// BuildFullSnapshot converts enriched listeners, containers, and system state into a UI Snapshot.
func BuildFullSnapshot(
	listeners []scan.EnrichedListener,
	containers []docker.Container,
	containerStats map[string]ContainerMetric,
	stoppedHosts []scan.StoppedHost,
	activeSessions []scan.ActiveAgentSession,
	warnings []string,
	sysMem *scan.SystemMemory,
	sysCPU *float64,
	cpuCores int,
	cfg prefs.Config,
	autostart bool,
	wtpStatus prefs.WtpStatus,
	wtpPath string,
	prevColors map[int]int,
	home string,
	uid uint32,
	now time.Time,
) (Snapshot, map[int]int) {
	colors := make(map[int]int, len(prevColors)+len(listeners)+len(containers))
	for k, v := range prevColors {
		colors[k] = v
	}

	var allPorts []int
	for _, l := range listeners {
		allPorts = append(allPorts, l.Port)
	}
	containerPorts := make(map[string][]int, len(containers))
	for _, c := range containers {
		cp := extractHostPorts(c.Ports)
		containerPorts[c.ID] = cp
		allPorts = append(allPorts, cp...)
	}
	sort.Ints(allPorts)
	for _, p := range allPorts {
		if _, ok := colors[p]; !ok {
			colors[p] = len(colors)
		}
	}

	protected := cfg.ProtectedSet()
	rows := make([]ServerRow, 0, len(listeners)+len(containers))
	nativePorts := map[int]bool{}
	var totalMem uint64
	var totalCPU float64

	for _, l := range listeners {
		nativePorts[l.Port] = true
		var warn string
		if l.SharedPort {
			warn = "Multiple processes share this port"
		}
		isProt := protected[l.Name] || protected[filepath.Base(l.Executable)]
		row := ServerRow{
			IdentityKey:    l.IdentityKey(),
			Port:           l.Port,
			Addresses:      []string{scan.Clean(l.Address)},
			PID:            l.PID,
			RootPID:        l.RootPID,
			UID:            uid,
			StartTicks:     l.StartTicks,
			ProcessName:    scan.Clean(l.Name),
			Executable:     l.Executable,
			Command:        scan.Clean(l.Command),
			LaunchArgs:     l.LaunchArgs,
			LaunchDir:      l.LaunchDir,
			ProjectName:    scan.Clean(l.Project.Name),
			ProjectRoot:    l.Project.Root,
			Framework:      scan.Clean(l.Project.Framework),
			Directory:      l.Directory,
			AbbrevDir:      AbbrevPath(scan.Clean(l.Directory), home),
			DirectoryAlive: l.DirectoryAlive,
			Branch:         scan.Clean(l.Project.Branch),
			ListBranch:     scan.Clean(l.Project.ListBranch(cfg.ShowBranchPrefixes)),
			IsWorktree:     l.Project.IsWorktree,
			WorktreeName:   scan.Clean(l.Project.WorktreeName),
			MemoryBytes:    l.MemoryBytes,
			MemoryGrowth:   l.MemoryGrowth(),
			CPU:            l.CPU,
			Connections:    l.Connections,
			History:        l.History,
			StartedAt:      l.StartedAt,
			LastActive:     l.LastActive,
			Processes:      l.Processes,
			Agent:          l.Agent,
			Paused:         l.Paused,
			IsProtected:    isProt,
			SharedPort:     l.SharedPort,
			MultiPort:      l.MultiPort,
			ControlWarning: warn,
			ColorIndex:     colors[l.Port],
		}
		row.CleanUpReason = computeCleanUpReason(row, cfg, now)
		totalMem += row.MemoryBytes
		totalCPU += row.CPU
		rows = append(rows, row)
	}

	if cfg.ShowContainers {
		for _, c := range containers {
			ports := containerPorts[c.ID]
			if len(ports) == 0 {
				continue
			}
			// Show one row per unique published host port (or first when matching macOS list).
			seenPort := map[int]bool{}
			for _, port := range ports {
				if seenPort[port] || port < cfg.MinPort || port > cfg.MaxPort || nativePorts[port] {
					continue
				}
				seenPort[port] = true
				metric := containerStats[c.ID]
				isRun := c.IsRunning()
				var mem uint64
				var cpu float64
				if isRun {
					mem = metric.MemoryBytes
					cpu = metric.CPU
				}
				shortID := c.ID
				if len(shortID) > 12 {
					shortID = shortID[:12]
				}
				cleanPorts := make([]string, 0, len(c.Ports))
				for _, pm := range c.Ports {
					cleanPorts = append(cleanPorts, scan.Clean(pm))
				}
				row := ServerRow{
					IdentityKey:    fmt.Sprintf("%d-%s", port, c.ID),
					Port:           port,
					PID:            0,
					ProjectName:    scan.Clean(c.Name),
					Directory:      c.WorkingDir,
					AbbrevDir:      AbbrevPath(scan.Clean(c.WorkingDir), home),
					DirectoryAlive: true,
					MemoryBytes:    mem,
					MemoryGrowth:   metric.MemoryGrowth,
					CPU:            cpu,
					History:        metric.History,
					StartedAt:      metric.StartedAt,
					Paused:         c.State == "paused",
					IsProtected:    c.IsProtected(protected),
					ColorIndex:     colors[port],
					IsContainer:    true,
					ContainerID:    c.ID,
					ContainerShort: shortID,
					ContainerName:  scan.Clean(c.Name),
					ContainerImage: scan.Clean(c.Image),
					ShortImage:     scan.Clean(c.ShortImage()),
					ContainerState: scan.Clean(c.State),
					ContainerRun:   isRun,
					ComposeProject: scan.Clean(c.ComposeProject),
					ComposeService: scan.Clean(c.ComposeService),
					PortMappings:   cleanPorts,
				}
				row.CleanUpReason = computeCleanUpReason(row, cfg, now)
				if isRun {
					totalMem += row.MemoryBytes
					totalCPU += row.CPU
				}
				rows = append(rows, row)
			}
		}
	}

	cleanWarnings := make([]string, 0, len(warnings))
	for _, w := range warnings {
		cleanWarnings = append(cleanWarnings, scan.Clean(w))
	}

	if cpuCores < 1 {
		cpuCores = 1
	}

	snap := Snapshot{
		Now:              now,
		Servers:          rows,
		StoppedHosts:     stoppedHosts,
		ActiveSessions:   activeSessions,
		Warnings:         cleanWarnings,
		SystemMemory:     sysMem,
		SystemCPU:        sysCPU,
		TotalServerMem:   totalMem,
		ServersShareCPU:  totalCPU / float64(cpuCores),
		HostSegments:     buildHostSegments(rows, sysMem),
		HasScanned:       true,
		Config:           cfg,
		AutostartEnabled: autostart,
		WtpStatus:        wtpStatus,
		WtpPath:          wtpPath,
	}
	return snap, colors
}

// ContainerMetric carries polled container stats and history into BuildFullSnapshot.
type ContainerMetric struct {
	MemoryBytes  uint64
	MemoryGrowth int64
	CPU          float64
	History      []scan.Sample
	StartedAt    time.Time
}

func computeCleanUpReason(r ServerRow, cfg prefs.Config, now time.Time) *CleanUpReason {
	if r.IsProtected || r.Paused || (r.IsContainer && !r.ContainerRun) || cfg.CleanUpMode == prefs.CleanUpOff {
		return nil
	}
	if r.IsContainer {
		if r.MemoryGrowth >= 500*1048576 {
			return &CleanUpReason{Label: "Leaking · +" + FormatBytes(uint64(r.MemoryGrowth)), IsLeak: true}
		}
		return nil
	}
	if !r.DirectoryAlive {
		if cfg.CleanUpDeletedWorktree {
			return &CleanUpReason{Label: "Worktree deleted"}
		}
		return nil
	}
	idleLimit := time.Duration(max(cfg.CleanUpIdleHours, 1)) * time.Hour
	if !r.LastActive.IsZero() && now.Sub(r.LastActive) >= idleLimit {
		return &CleanUpReason{Label: "Idle " + FormatShortDuration(now.Sub(r.LastActive)) + " · no connections"}
	}
	runLimit := time.Duration(max(cfg.CleanUpRunningDays, 1)) * 24 * time.Hour
	if !r.StartedAt.IsZero() && now.Sub(r.StartedAt) >= runLimit {
		return &CleanUpReason{Label: "Running for " + FormatShortDuration(now.Sub(r.StartedAt))}
	}
	if r.MemoryGrowth >= 500*1048576 {
		return &CleanUpReason{Label: "Leaking · +" + FormatBytes(uint64(r.MemoryGrowth)), IsLeak: true}
	}
	return nil
}

func buildHostSegments(servers []ServerRow, sysMem *scan.SystemMemory) []HostMemorySegment {
	if sysMem == nil || sysMem.Total == 0 {
		return nil
	}
	total := float64(sysMem.Total)
	used := float64(min(sysMem.Used, sysMem.Total))
	avail := total - used

	var nativeSum uint64
	var segs []HostMemorySegment
	for _, s := range servers {
		if s.IsContainer || s.MemoryBytes == 0 {
			continue
		}
		nativeSum += s.MemoryBytes
	}
	scale := 1.0
	if float64(nativeSum) > used && nativeSum > 0 {
		scale = used / float64(nativeSum)
	}
	var nativeChart float64
	seen := map[int]bool{}
	for _, s := range servers {
		if s.IsContainer || s.MemoryBytes == 0 || seen[s.Port] {
			continue
		}
		seen[s.Port] = true
		chartBytes := float64(s.MemoryBytes) * scale
		nativeChart += chartBytes
		segs = append(segs, HostMemorySegment{
			ID:         fmt.Sprintf("native:%d", s.Port),
			Name:       fmt.Sprintf("%s :%d", s.ProjectName, s.Port),
			Bytes:      s.MemoryBytes,
			Fraction:   chartBytes / total,
			ColorIndex: s.ColorIndex,
			Kind:       "native",
		})
	}
	if other := used - nativeChart; other > 0.5 {
		segs = append(segs, HostMemorySegment{
			ID:       "other",
			Name:     "System & other",
			Bytes:    uint64(other),
			Fraction: other / total,
			Kind:     "other",
		})
	}
	if avail > 0 {
		segs = append(segs, HostMemorySegment{
			ID:       "available",
			Name:     "Available",
			Bytes:    uint64(avail),
			Fraction: avail / total,
			Kind:     "available",
		})
	}
	return segs
}

// ArrangeSections sorts and groups servers into native + Compose/Docker sections.
func ArrangeSections(servers []ServerRow, mode ServerSort, heldOrder []int) []ServerSection {
	sorted := append([]ServerRow(nil), servers...)
	if len(heldOrder) > 0 {
		rank := make(map[int]int, len(heldOrder))
		for i, p := range heldOrder {
			rank[p] = i
		}
		sort.SliceStable(sorted, func(i, j int) bool {
			ri, okI := rank[sorted[i].Port]
			rj, okJ := rank[sorted[j].Port]
			if okI && okJ {
				return ri < rj
			}
			if okI != okJ {
				return okI
			}
			return sorted[i].Port < sorted[j].Port
		})
	} else {
		SortServers(sorted, mode)
	}

	var native []ServerRow
	var groupOrder []string
	byGroup := map[string][]ServerRow{}
	for _, s := range sorted {
		if !s.IsContainer {
			native = append(native, s)
			continue
		}
		key := "Docker/" + s.ComposeProject
		if _, ok := byGroup[key]; !ok {
			groupOrder = append(groupOrder, key)
		}
		byGroup[key] = append(byGroup[key], s)
	}

	var sections []ServerSection
	if len(native) > 0 {
		sections = append(sections, ServerSection{ID: "native", Servers: native})
	}
	for _, key := range groupOrder {
		rows := byGroup[key]
		title := "Docker"
		detail := ""
		if rows[0].ComposeProject != "" {
			title = rows[0].ComposeProject
			detail = "Docker"
		}
		var mem uint64
		for _, r := range rows {
			mem += r.MemoryBytes
		}
		sections = append(sections, ServerSection{
			ID:      key,
			Title:   title,
			Detail:  detail,
			Memory:  mem,
			Servers: rows,
		})
	}
	return sections
}

// SortServers sorts server rows in place by mode, falling back to port.
func SortServers(rows []ServerRow, mode ServerSort) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch mode {
		case SortUsage:
			if a.MemoryBytes != b.MemoryBytes {
				return a.MemoryBytes > b.MemoryBytes
			}
		case SortRecency:
			if !a.StartedAt.Equal(b.StartedAt) {
				return a.StartedAt.After(b.StartedAt)
			}
		case SortName:
			la, lb := strings.ToLower(a.Title()), strings.ToLower(b.Title())
			if la != lb {
				return la < lb
			}
		}
		return a.Port < b.Port
	})
}

func extractHostPorts(ports []string) []int {
	var out []int
	for _, mapping := range ports {
		left, _, ok := strings.Cut(mapping, "->")
		if !ok {
			continue
		}
		left = strings.TrimSpace(left)
		idx := strings.LastIndex(left, ":")
		if idx < 0 {
			continue
		}
		p, err := strconv.Atoi(left[idx+1:])
		if err == nil && p >= 1 && p <= 65535 {
			out = append(out, p)
		}
	}
	return out
}

// FormatBytes formats a byte count in binary MB or GB matching macOS DevDock.
func FormatBytes(value uint64) string {
	const mb = 1048576.0
	m := float64(value) / mb
	if m >= 1024 {
		return fmt.Sprintf("%.2f GB", m/1024)
	}
	return fmt.Sprintf("%.0f MB", m)
}

// FormatTotalMemory formats compact GB/MB totals for the header ("4.9 GB").
func FormatTotalMemory(value uint64) string {
	const mb = 1048576.0
	m := float64(value) / mb
	if m >= 1024 {
		s := fmt.Sprintf("%.1f", m/1024)
		s = strings.TrimSuffix(s, ".0")
		return s + " GB"
	}
	return fmt.Sprintf("%.0f MB", m)
}

// FormatPercent formats CPU usage matching macOS Format.percent.
func FormatPercent(value float64) string {
	if value <= 0 {
		return "0%"
	}
	if value < 0.1 {
		return "<0.1%"
	}
	if value < 10 {
		return fmt.Sprintf("%.1f%%", value)
	}
	return fmt.Sprintf("%.0f%%", value)
}

// FormatDuration formats a duration ("<1m", "12m", "2h 15m", "3d").
func FormatDuration(d time.Duration) string {
	mins := int(d.Minutes())
	if mins < 1 {
		return "<1m"
	}
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	if hours < 24 {
		rem := mins % 60
		if rem == 0 {
			return fmt.Sprintf("%dh", hours)
		}
		return fmt.Sprintf("%dh %dm", hours, rem)
	}
	return fmt.Sprintf("%dd", hours/24)
}

// FormatShortDuration formats a compact duration ("1m", "3h", "2d").
func FormatShortDuration(d time.Duration) string {
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%dm", max(mins, 1))
	}
	hours := mins / 60
	if hours < 24 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dd", hours/24)
}

// AbbrevPath shortens a home-rooted directory path with ~ and middle ellipsis when deep.
func AbbrevPath(path, home string) string {
	if path == "" {
		return ""
	}
	display := path
	if home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		display = "~" + strings.TrimPrefix(path, home)
	}
	parts := strings.Split(strings.Trim(display, "/"), "/")
	if len(parts) <= 3 {
		return display
	}
	return parts[0] + "/…/" + filepath.Join(parts[len(parts)-2], parts[len(parts)-1])
}
