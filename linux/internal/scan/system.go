package scan

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const linuxClockHz = 100

// SystemMemory represents physical RAM usage from /proc/meminfo.
type SystemMemory struct {
	Total uint64
	Used  uint64
}

// Available returns free + reclaimable memory.
func (m SystemMemory) Available() uint64 {
	if m.Total <= m.Used {
		return 0
	}
	return m.Total - m.Used
}

// ReadSystemMemory parses MemTotal and MemAvailable from procfs.
func ReadSystemMemory(proc string) (SystemMemory, bool) {
	data, err := ReadBounded(filepath.Join(proc, "meminfo"), 1024*1024)
	if err != nil {
		return SystemMemory{}, false
	}
	var totalKB, availKB, freeKB uint64
	var hasTotal, hasAvail bool
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil || val >= 1<<50 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB = val
			hasTotal = true
		case "MemAvailable:":
			availKB = val
			hasAvail = true
		case "MemFree:":
			freeKB = val
		}
	}
	if !hasTotal || totalKB == 0 {
		return SystemMemory{}, false
	}
	if !hasAvail {
		availKB = freeKB
	}
	if availKB > totalKB {
		availKB = totalKB
	}
	return SystemMemory{
		Total: totalKB * 1024,
		Used:  (totalKB - availKB) * 1024,
	}, true
}

// SystemCPUSampler measures whole-host CPU utilization across /proc/stat polls.
type SystemCPUSampler struct {
	hasPrev  bool
	prevBusy uint64
	prevAll  uint64
}

// Sample reads /proc/stat and returns CPU percentage (0-100) since the last sample.
func (s *SystemCPUSampler) Sample(proc string) (float64, bool) {
	data, err := ReadBounded(filepath.Join(proc, "stat"), 1024*1024)
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, false
		}
		var vals [8]uint64
		for i := 1; i < len(fields) && i-1 < len(vals); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return 0, false
			}
			vals[i-1] = v
		}
		idle := vals[3] + vals[4]
		busy := vals[0] + vals[1] + vals[2] + vals[5] + vals[6] + vals[7]
		total := busy + idle
		if !s.hasPrev || total <= s.prevAll || busy < s.prevBusy {
			s.prevBusy, s.prevAll, s.hasPrev = busy, total, true
			return 0, false
		}
		pct := float64(busy-s.prevBusy) / float64(total-s.prevAll) * 100.0
		s.prevBusy, s.prevAll = busy, total
		return pct, true
	}
	return 0, false
}

// ProcInfo holds detailed procfs metadata for one current-user process.
type ProcInfo struct {
	PID         int
	PPID        int
	Comm        string
	State       string
	UID         uint32
	StartTicks  string
	CPUTicks    uint64
	MemoryBytes uint64
	Executable  string
	Directory   string
	Cmdline     []string
	Environ     map[string]string
}

// IsStopped reports whether the process is currently stopped via SIGSTOP / Ctrl-Z.
func (p ProcInfo) IsStopped() bool {
	return p.State == "T" || p.State == "t"
}

// ProcessNode represents one entry in a server's process tree.
type ProcessNode struct {
	PID         int
	Name        string
	Depth       int
	MemoryBytes uint64
	CPU         float64
}

// Sample captures one memory and CPU reading at a point in time.
type Sample struct {
	Time   time.Time
	Memory uint64
	CPU    float64
}

// StoppedHost is a display-only in-memory record of an exited native host.
type StoppedHost struct {
	Port      int
	Name      string
	Context   string
	StoppedAt time.Time
}

// ReadProcInfo reads bounded procfs state for pid (returns false if unreadable or wrong UID).
func ReadProcInfo(proc string, pid int, uid uint32, includeDetails bool) (ProcInfo, bool) {
	base := filepath.Join(proc, strconv.Itoa(pid))
	st, err := os.Stat(base)
	if err != nil {
		return ProcInfo{}, false
	}
	statT, ok := st.Sys().(*syscall.Stat_t)
	if !ok || statT.Uid != uid {
		return ProcInfo{}, false
	}
	statData, err := ReadBounded(filepath.Join(base, "stat"), 65536)
	if err != nil {
		return ProcInfo{}, false
	}
	parsed, ok := parseStat(statData)
	if !ok {
		return ProcInfo{}, false
	}
	commBytes, _ := ReadBounded(filepath.Join(base, "comm"), 4096)
	comm := strings.TrimSpace(string(commBytes))
	if comm == "" {
		comm = parsed.comm
	}
	statusData, _ := ReadBounded(filepath.Join(base, "status"), 65536)
	mem := parseVmRSS(string(statusData))

	info := ProcInfo{
		PID:         pid,
		PPID:        parsed.ppid,
		Comm:        Clean(comm),
		State:       parsed.state,
		UID:         uid,
		StartTicks:  parsed.startTicks,
		CPUTicks:    parsed.utime + parsed.stime,
		MemoryBytes: mem,
	}
	if includeDetails {
		info.Executable, _ = os.Readlink(filepath.Join(base, "exe"))
		info.Directory, _ = os.Readlink(filepath.Join(base, "cwd"))
		if cmdBytes, err := ReadBounded(filepath.Join(base, "cmdline"), 128*1024); err == nil {
			info.Cmdline = splitNullArgs(cmdBytes)
		}
		if envBytes, err := ReadBounded(filepath.Join(base, "environ"), 256*1024); err == nil {
			info.Environ = parseEnviron(envBytes)
		}
	}
	return info, true
}

// ReadProcessMap enumerates all current-user processes in procfs.
func ReadProcessMap(proc string, uid uint32) (map[int]ProcInfo, error) {
	entries, err := boundedEntries(proc)
	if err != nil {
		return nil, err
	}
	out := make(map[int]ProcInfo, 128)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if info, ok := ReadProcInfo(proc, pid, uid, false); ok {
			out[pid] = info
		}
	}
	return out, nil
}

// CountInboundTCP counts established (state 01) connections targeting each local listening port.
func CountInboundTCP(proc string) map[int]int {
	counts := map[int]int{}
	for _, name := range []string{"tcp", "tcp6"} {
		data, err := ReadBounded(filepath.Join(proc, "net", name), 8*1024*1024)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) < 4 || f[3] != "01" {
				continue
			}
			_, port, err := DecodeAddress(f[1])
			if err != nil {
				continue
			}
			counts[port]++
		}
	}
	return counts
}

// PrettyCommand formats raw argv into a concise command string.
func PrettyCommand(args []string, comm string) string {
	var cleanArgs []string
	for _, a := range args {
		trimmed := strings.TrimSpace(a)
		if trimmed != "" {
			cleanArgs = append(cleanArgs, trimmed)
		}
	}
	if len(cleanArgs) == 0 {
		return Clean(comm)
	}
	exe := filepath.Base(cleanArgs[0])
	parts := append([]string(nil), cleanArgs...)
	if (exe == "node" || exe == "bun" || exe == "deno") && len(parts) > 1 {
		script := parts[1]
		tools := []string{"npm", "npx", "pnpm", "yarn", "vite", "next", "astro", "nuxt", "storybook", "tsx", "turbo"}
		replaced := false
		for _, tool := range tools {
			if strings.Contains(script, "/"+tool+"/") || strings.Contains(script, "/"+tool+"-cli") || filepath.Base(script) == tool {
				parts = append([]string{tool}, parts[2:]...)
				replaced = true
				break
			}
		}
		if !replaced && (strings.HasPrefix(script, "/") || strings.HasPrefix(script, ".")) {
			parts = append([]string{filepath.Base(script)}, parts[2:]...)
		}
	} else {
		parts[0] = exe
	}
	for i, p := range parts {
		if strings.HasPrefix(p, "/") {
			parts[i] = filepath.Base(p)
		}
		parts[i] = Clean(parts[i])
	}
	return strings.Join(parts, " ")
}

type parsedStat struct {
	comm       string
	state      string
	ppid       int
	utime      uint64
	stime      uint64
	startTicks string
}

func parseStat(data []byte) (parsedStat, bool) {
	s := string(data)
	start := strings.IndexByte(s, '(')
	end := strings.LastIndex(s, ") ")
	if start < 0 || end <= start {
		return parsedStat{}, false
	}
	comm := s[start+1 : end]
	f := strings.Fields(s[end+2:])
	if len(f) <= 19 {
		return parsedStat{}, false
	}
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return parsedStat{}, false
	}
	utime, err1 := strconv.ParseUint(f[11], 10, 64)
	stime, err2 := strconv.ParseUint(f[12], 10, 64)
	if err1 != nil || err2 != nil {
		return parsedStat{}, false
	}
	if _, err := strconv.ParseUint(f[19], 10, 64); err != nil {
		return parsedStat{}, false
	}
	return parsedStat{
		comm:       comm,
		state:      f[0],
		ppid:       ppid,
		utime:      utime,
		stime:      stime,
		startTicks: f[19],
	}, true
}

func splitNullArgs(data []byte) []string {
	parts := bytes.Split(data, []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	return out
}

func parseEnviron(data []byte) map[string]string {
	env := map[string]string{}
	for _, entry := range bytes.Split(data, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		k, v, ok := bytes.Cut(entry, []byte{'='})
		if ok && len(k) > 0 {
			env[string(k)] = string(v)
		}
	}
	return env
}

var (
	runnerNames = map[string]bool{
		"node": true, "npm": true, "npx": true, "pnpm": true, "yarn": true, "bun": true, "bunx": true, "deno": true,
		"turbo": true, "nx": true, "python": true, "python3": true, "uv": true, "poetry": true, "pipenv": true,
		"uvicorn": true, "gunicorn": true, "ruby": true, "bundle": true, "rails": true, "go": true, "air": true,
		"cargo": true, "java": true, "gradle": true, "mvn": true, "dotnet": true, "php": true, "mix": true,
		"beam.smp": true, "elixir": true,
	}
	shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "fish": true}
)

// RootPID climbs from listenerPID to the command that launched it, stopping before shells or agents.
func RootPID(listenerPID int, procs map[int]ProcInfo, listenerPorts map[int]int) int {
	current := listenerPID
	visited := map[int]bool{listenerPID: true}
	for {
		curInfo, ok := procs[current]
		if !ok || curInfo.PPID <= 1 {
			break
		}
		parent, ok := procs[curInfo.PPID]
		if !ok || visited[parent.PID] || listenerPorts[parent.PID] > 0 {
			break
		}
		visited[parent.PID] = true
		if runnerNames[parent.Comm] && !isAgentComm(parent.Comm) {
			current = parent.PID
			continue
		}
		if shellNames[parent.Comm] && parent.PPID > 1 {
			if gp, ok := procs[parent.PPID]; ok && !visited[gp.PID] && runnerNames[gp.Comm] && !isAgentComm(gp.Comm) && listenerPorts[gp.PID] == 0 {
				visited[gp.PID] = true
				current = gp.PID
				continue
			}
		}
		break
	}
	return current
}

func isAgentComm(comm string) bool {
	return comm == "claude" || comm == "codex"
}

// IsAgentTool reports whether only runtimes sit between listenerPID and an
// agent, with no shell. Agents start tool (MCP) servers as direct children and
// run dev servers through a shell.
func IsAgentTool(proc string, listenerPID int, procs map[int]ProcInfo) bool {
	current, ok := procs[listenerPID]
	visited := map[int]bool{listenerPID: true}
	for ok && current.PPID > 1 && !visited[current.PPID] {
		parent, found := procs[current.PPID]
		if !found {
			return false
		}
		visited[parent.PID] = true
		if isAgentComm(parent.Comm) {
			return true
		}
		// The native Claude Code binary is named after its version.
		if exe, err := os.Readlink(filepath.Join(proc, strconv.Itoa(parent.PID), "exe")); err == nil && strings.Contains(exe, "/claude/versions/") {
			return true
		}
		if !isRunnerComm(parent.Comm) {
			return false
		}
		current = parent
	}
	return false
}

// isRunnerComm also accepts versioned Python names such as python3.12.
func isRunnerComm(comm string) bool {
	if runnerNames[comm] {
		return true
	}
	version, found := strings.CutPrefix(comm, "python3.")
	if !found || version == "" {
		return false
	}
	return strings.Trim(version, "0123456789.") == ""
}

// Descendants returns rootPID and its subtree in depth-first order.
func Descendants(rootPID int, procs map[int]ProcInfo) []struct {
	Info  ProcInfo
	Depth int
} {
	children := map[int][]int{}
	for pid, info := range procs {
		if pid != info.PPID {
			children[info.PPID] = append(children[info.PPID], pid)
		}
	}
	for ppid := range children {
		sort.Ints(children[ppid])
	}
	var out []struct {
		Info  ProcInfo
		Depth int
	}
	seen := map[int]bool{}
	var walk func(pid, depth int)
	walk = func(pid, depth int) {
		if seen[pid] {
			return
		}
		info, ok := procs[pid]
		if !ok {
			return
		}
		seen[pid] = true
		out = append(out, struct {
			Info  ProcInfo
			Depth int
		}{Info: info, Depth: depth})
		for _, child := range children[pid] {
			walk(child, depth+1)
		}
	}
	walk(rootPID, 0)
	return out
}

// EnrichedListener combines listener info with tree metrics, CPU/memory history, and project metadata.
type EnrichedListener struct {
	Listener
	RootPID        int
	SharedPort     bool
	MultiPort      bool
	Paused         bool
	DirectoryAlive bool
	Command        string
	LaunchArgs     []string
	LaunchDir      string
	Project        ProjectInfo
	Agent          *AgentSession
	CPU            float64
	Connections    int
	History        []Sample
	StartedAt      time.Time
	LastActive     time.Time
	Processes      []ProcessNode
}

// IdentityKey uniquely identifies a listener across scans for history and alerts.
func (e EnrichedListener) IdentityKey() string {
	return fmt.Sprintf("%d-%d-%s", e.Port, e.PID, e.StartTicks)
}

// MemoryGrowth returns memory growth across the history window when spanning >= 120s.
func (e EnrichedListener) MemoryGrowth() int64 {
	if len(e.History) < 2 {
		return 0
	}
	first, last := e.History[0], e.History[len(e.History)-1]
	if last.Time.Sub(first.Time) < 120*time.Second {
		return 0
	}
	return int64(last.Memory) - int64(first.Memory)
}

// IsLeaking reports whether memory grew by at least threshold bytes in the history window.
func (e EnrichedListener) IsLeaking(threshold uint64) bool {
	return e.MemoryGrowth() >= int64(threshold)
}

type prevProcCPU struct {
	startTicks string
	cpuTicks   uint64
	at         time.Time
}

// HistoryTracker maintains rolling 10-minute CPU/memory histories and stopped host history.
type HistoryTracker struct {
	historyWindow time.Duration
	prevCPU       map[int]prevProcCPU
	histories     map[string][]Sample
	lastActive    map[string]time.Time
	previousHosts []StoppedHost
	prevVisible   map[string]EnrichedListener
	sysSampler    SystemCPUSampler
	agentResolver *AgentSessionResolver
	bootTime      time.Time
}

// NewHistoryTracker initializes a stateful tracker for live desktop polling.
func NewHistoryTracker(home string) *HistoryTracker {
	return &HistoryTracker{
		historyWindow: 10 * time.Minute,
		prevCPU:       map[int]prevProcCPU{},
		histories:     map[string][]Sample{},
		lastActive:    map[string]time.Time{},
		prevVisible:   map[string]EnrichedListener{},
		agentResolver: NewAgentSessionResolver(home),
		bootTime:      readBootTime("/proc"),
	}
}

// Enrich augments raw listeners with process trees, CPU deltas, 10-min history, and project/agent info.
func (h *HistoryTracker) Enrich(proc string, uid uint32, home string, listeners []Listener, now time.Time, opts EnrichOptions) ([]EnrichedListener, []StoppedHost) {
	procs, err := ReadProcessMap(proc, uid)
	if err != nil {
		procs = map[int]ProcInfo{}
	}
	inbound := CountInboundTCP(proc)

	portOwners := map[int]map[int]bool{}
	pidPorts := map[int]map[int]bool{}
	listenerPortsCount := map[int]int{}
	for _, l := range listeners {
		if portOwners[l.Port] == nil {
			portOwners[l.Port] = map[int]bool{}
		}
		portOwners[l.Port][l.PID] = true
		if pidPorts[l.PID] == nil {
			pidPorts[l.PID] = map[int]bool{}
		}
		pidPorts[l.PID][l.Port] = true
		listenerPortsCount[l.PID] = len(pidPorts[l.PID])
	}

	seenKeys := map[string]bool{}
	livePIDs := map[int]bool{}
	out := make([]EnrichedListener, 0, len(listeners))

	for _, l := range listeners {
		if l.Port < opts.MinPort || l.Port > opts.MaxPort {
			continue
		}
		if IsAgentTool(proc, l.PID, procs) {
			continue
		}
		detail, hasDetail := ReadProcInfo(proc, l.PID, uid, true)
		rootPID := RootPID(l.PID, procs, listenerPortsCount)
		tree := Descendants(rootPID, procs)
		if len(tree) == 0 && hasDetail {
			tree = []struct {
				Info  ProcInfo
				Depth int
			}{{Info: detail, Depth: 0}}
		}

		var totalMem uint64
		var totalCPU float64
		nodes := make([]ProcessNode, 0, len(tree))
		for _, item := range tree {
			livePIDs[item.Info.PID] = true
			cpu := h.sampleCPU(item.Info, now)
			totalMem += item.Info.MemoryBytes
			totalCPU += cpu
			name := item.Info.Comm
			if pDetail, ok := ReadProcInfo(proc, item.Info.PID, uid, true); ok && len(pDetail.Cmdline) > 0 {
				name = PrettyCommand(pDetail.Cmdline, item.Info.Comm)
			}
			nodes = append(nodes, ProcessNode{
				PID:         item.Info.PID,
				Name:        name,
				Depth:       item.Depth,
				MemoryBytes: item.Info.MemoryBytes,
				CPU:         cpu,
			})
		}
		if totalMem == 0 {
			totalMem = l.MemoryBytes
		}

		rootDetail, _ := ReadProcInfo(proc, rootPID, uid, true)
		cmdStr := PrettyCommand(rootDetail.Cmdline, l.Name)
		if cmdStr == "" && hasDetail {
			cmdStr = PrettyCommand(detail.Cmdline, l.Name)
		}

		dir := l.Directory
		if dir == "" {
			dir = rootDetail.Directory
		}
		_, dirErr := os.Stat(dir)
		dirAlive := dir != "" && dirErr == nil

		project := ResolveProject(dir, cmdStr, home)
		if !opts.ShowBranches {
			project.Branch = ""
		}

		env := mergeEnvChain(proc, l.PID, rootPID, uid, procs)
		var agent *AgentSession
		if h.agentResolver != nil {
			agent = h.agentResolver.Resolve(env, dir, opts.LinkClaude, opts.LinkCodex)
		}

		key := fmt.Sprintf("%d-%d-%s", l.Port, l.PID, l.StartTicks)
		seenKeys[key] = true
		conns := inbound[l.Port]
		paused := hasDetail && detail.IsStopped()
		if paused || totalCPU >= 2.0 || conns > 0 || h.lastActive[key].IsZero() {
			h.lastActive[key] = now
		}

		hist := append(h.histories[key], Sample{Time: now, Memory: totalMem, CPU: totalCPU})
		cutoff := now.Add(-h.historyWindow)
		trimIdx := 0
		for trimIdx < len(hist) && hist[trimIdx].Time.Before(cutoff) {
			trimIdx++
		}
		hist = append([]Sample(nil), hist[trimIdx:]...)
		h.histories[key] = hist

		startedAt := parseStartTime(h.bootTime, rootDetail.StartTicks)
		if startedAt.IsZero() {
			startedAt = parseStartTime(h.bootTime, l.StartTicks)
		}

		el := EnrichedListener{
			Listener: Listener{
				Port:        l.Port,
				Address:     l.Address,
				PID:         l.PID,
				Name:        l.Name,
				Executable:  l.Executable,
				Directory:   dir,
				Branch:      project.Branch,
				StartTicks:  l.StartTicks,
				MemoryBytes: totalMem,
			},
			RootPID:        rootPID,
			SharedPort:     len(portOwners[l.Port]) > 1,
			MultiPort:      len(pidPorts[l.PID]) > 1,
			Paused:         paused,
			DirectoryAlive: dirAlive,
			Command:        cmdStr,
			LaunchArgs:     detail.Cmdline,
			LaunchDir:      detail.Directory,
			Project:        project,
			Agent:          agent,
			CPU:            totalCPU,
			Connections:    conns,
			History:        hist,
			StartedAt:      startedAt,
			LastActive:     h.lastActive[key],
			Processes:      nodes,
		}
		out = append(out, el)
	}

	// Record display-only stopped hosts that disappeared since the last scan.
	h.recordStopped(out, now)

	for k := range h.histories {
		if !seenKeys[k] {
			delete(h.histories, k)
		}
	}
	for k := range h.lastActive {
		if !seenKeys[k] {
			delete(h.lastActive, k)
		}
	}
	for pid := range h.prevCPU {
		if !livePIDs[pid] {
			delete(h.prevCPU, pid)
		}
	}

	return out, append([]StoppedHost(nil), h.previousHosts...)
}

// SampleHostCPU returns the current host CPU percentage from /proc/stat.
func (h *HistoryTracker) SampleHostCPU(proc string) (float64, bool) {
	return h.sysSampler.Sample(proc)
}

func (h *HistoryTracker) sampleCPU(info ProcInfo, now time.Time) float64 {
	prev, ok := h.prevCPU[info.PID]
	h.prevCPU[info.PID] = prevProcCPU{startTicks: info.StartTicks, cpuTicks: info.CPUTicks, at: now}
	if !ok || prev.startTicks != info.StartTicks || info.CPUTicks < prev.cpuTicks {
		return 0
	}
	elapsed := now.Sub(prev.at).Seconds()
	if elapsed <= 0 {
		return 0
	}
	cpuSecs := float64(info.CPUTicks-prev.cpuTicks) / linuxClockHz
	return (cpuSecs / elapsed) * 100.0
}

func (h *HistoryTracker) recordStopped(current []EnrichedListener, now time.Time) {
	curMap := map[string]EnrichedListener{}
	for _, el := range current {
		curMap[el.IdentityKey()] = el
	}
	var ended []StoppedHost
	for k, prev := range h.prevVisible {
		if _, alive := curMap[k]; !alive {
			ended = append(ended, StoppedHost{
				Port:      prev.Port,
				Name:      prev.Project.DisplayName(false),
				Context:   prev.Project.Name,
				StoppedAt: now,
			})
		}
	}
	h.prevVisible = curMap
	if len(ended) == 0 {
		return
	}
	combined := append(ended, h.previousHosts...)
	sort.Slice(combined, func(i, j int) bool {
		return combined[i].StoppedAt.After(combined[j].StoppedAt)
	})
	seen := map[string]bool{}
	deduped := make([]StoppedHost, 0, min(len(combined), 100))
	for _, item := range combined {
		id := fmt.Sprintf("%d:%s:%s", item.Port, item.Name, item.Context)
		if seen[id] {
			continue
		}
		seen[id] = true
		deduped = append(deduped, item)
		if len(deduped) == 100 {
			break
		}
	}
	h.previousHosts = deduped
}

// EnrichOptions controls optional metadata resolution during scanning.
type EnrichOptions struct {
	MinPort      int
	MaxPort      int
	ShowBranches bool
	LinkClaude   bool
	LinkCodex    bool
}

func mergeEnvChain(proc string, listenerPID, rootPID int, uid uint32, procs map[int]ProcInfo) map[string]string {
	var chain []int
	cur := listenerPID
	extra := 2
	seenRoot := false
	for len(chain) < 10 && cur > 1 {
		chain = append(chain, cur)
		if cur == rootPID {
			seenRoot = true
		}
		if seenRoot {
			if extra <= 0 {
				break
			}
			extra--
		}
		p, ok := procs[cur]
		if !ok {
			break
		}
		cur = p.PPID
	}
	merged := map[string]string{}
	for i := len(chain) - 1; i >= 0; i-- {
		if detail, ok := ReadProcInfo(proc, chain[i], uid, true); ok {
			for k, v := range detail.Environ {
				merged[k] = v
			}
		}
	}
	return merged
}

func readBootTime(proc string) time.Time {
	data, err := ReadBounded(filepath.Join(proc, "stat"), 1024*1024)
	if err != nil {
		return time.Time{}
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "btime ") {
			sec, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
			if err == nil && sec > 0 {
				return time.Unix(sec, 0)
			}
		}
	}
	return time.Time{}
}

func parseStartTime(boot time.Time, startTicks string) time.Time {
	if boot.IsZero() || startTicks == "" {
		return time.Time{}
	}
	ticks, err := strconv.ParseUint(startTicks, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return boot.Add(time.Duration(ticks) * time.Second / linuxClockHz)
}
