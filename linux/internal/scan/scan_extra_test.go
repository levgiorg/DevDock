package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestResolveProjectFrameworksAndGit(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "work", "my-next")
	if err := os.MkdirAll(filepath.Join(proj, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "package.json"), []byte(`{"name":"web-app","dependencies":{"next":"15.2.1"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".git", "HEAD"), []byte("ref: refs/heads/feat/ui\n"), 0600); err != nil {
		t.Fatal(err)
	}
	info := ResolveProject(proj, "node server.js", home)
	if info.Name != "web-app" || info.Framework != "Next.js 15" || info.Branch != "feat/ui" {
		t.Fatalf("unexpected project info: %+v", info)
	}
	if info.ListBranch(false) != "ui" || info.ListBranch(true) != "feat/ui" || info.DisplayName(false) != "ui" {
		t.Fatalf("unexpected branch formatting: %+v", info)
	}

	pyDir := filepath.Join(home, "py")
	_ = os.MkdirAll(pyDir, 0700)
	_ = os.WriteFile(filepath.Join(pyDir, "pyproject.toml"), []byte("[project]\nname = \"api\"\n"), 0600)
	if p := ResolveProject(pyDir, "uvicorn main:app", home); p.Framework != "Uvicorn" || p.Name != "api" {
		t.Fatalf("unexpected python project: %+v", p)
	}

	railsDir := filepath.Join(home, "rails")
	_ = os.MkdirAll(filepath.Join(railsDir, "config"), 0700)
	_ = os.WriteFile(filepath.Join(railsDir, "Gemfile"), []byte("source 'https://rubygems.org'\n"), 0600)
	_ = os.WriteFile(filepath.Join(railsDir, "config", "application.rb"), []byte(""), 0600)
	if p := ResolveProject(railsDir, "rails s", home); p.Framework != "Rails" {
		t.Fatalf("unexpected rails project: %+v", p)
	}
}

func TestSystemMemoryAndCPU(t *testing.T) {
	proc := t.TempDir()
	_ = os.WriteFile(filepath.Join(proc, "meminfo"), []byte("MemTotal:       16384000 kB\nMemFree:         2000000 kB\nMemAvailable:    8192000 kB\n"), 0600)
	mem, ok := ReadSystemMemory(proc)
	if !ok || mem.Total != 16384000*1024 || mem.Used != 8192000*1024 || mem.Available() != 8192000*1024 {
		t.Fatalf("unexpected meminfo parse: ok=%v mem=%+v", ok, mem)
	}

	var sampler SystemCPUSampler
	_ = os.WriteFile(filepath.Join(proc, "stat"), []byte("cpu  100 0 100 800 0 0 0 0\nbtime 1700000000\n"), 0600)
	if _, ok := sampler.Sample(proc); ok {
		t.Fatal("first sample should not emit delta")
	}
	_ = os.WriteFile(filepath.Join(proc, "stat"), []byte("cpu  250 0 150 1100 0 0 0 0\nbtime 1700000000\n"), 0600)
	pct, ok := sampler.Sample(proc)
	if !ok || pct < 39.0 || pct > 41.0 {
		t.Fatalf("expected ~40%% CPU, got ok=%v pct=%.2f", ok, pct)
	}
}

func TestTreeEnrichAndStoppedHosts(t *testing.T) {
	proc := t.TempDir()
	home := t.TempDir()
	uid := uint32(os.Getuid())
	_ = os.WriteFile(filepath.Join(proc, "stat"), []byte("cpu  100 0 100 800 0 0 0 0\nbtime 1700000000\n"), 0600)
	_ = os.MkdirAll(filepath.Join(proc, "net"), 0700)
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp"), []byte("0: 0100007F:0BB8 0100007F:9999 01 0:0 0:0 0 1000 0 99\n"), 0600)
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp6"), []byte(""), 0600)

	projDir := filepath.Join(home, "app")
	_ = os.MkdirAll(projDir, 0700)
	_ = os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module example.com/demo\n"), 0600)

	// Parent npm (pid 100) -> child node server (pid 200)
	makeFakeProc(t, proc, 100, 1, "npm", "S", 50, 10000, "100", projDir, []string{"node", "/usr/lib/npm-cli.js", "run", "dev"}, nil)
	makeFakeProc(t, proc, 200, 100, "node", "S", 120, 20000, "110", projDir, []string{"node", "server.js"}, map[string]string{"CLAUDE_CODE_SESSION_ID": "11111111-1111-4111-8111-111111111111"})

	// Create matching Claude transcript
	claudeProj := filepath.Join(home, ".claude", "projects", "demo")
	_ = os.MkdirAll(claudeProj, 0700)
	_ = os.WriteFile(filepath.Join(claudeProj, "11111111-1111-4111-8111-111111111111.jsonl"), []byte(`{"type":"custom-title","customTitle":"Fix port monitor"}`+"\n"), 0600)

	tracker := NewHistoryTracker(home)
	raw := []Listener{{Port: 3000, Address: "127.0.0.1", PID: 200, Name: "node", Directory: projDir, StartTicks: "110", MemoryBytes: 20 * 1024 * 1024}}
	now := time.Unix(1700000100, 0)
	enriched, stopped := tracker.Enrich(proc, uid, home, raw, now, EnrichOptions{MinPort: 1, MaxPort: 65535, ShowBranches: true, LinkClaude: true})
	if len(enriched) != 1 || len(stopped) != 0 {
		t.Fatalf("unexpected enrich: enriched=%d stopped=%d", len(enriched), len(stopped))
	}
	e := enriched[0]
	if e.RootPID != 100 || len(e.Processes) != 2 || e.MemoryBytes != 30000*1024 {
		t.Fatalf("unexpected process tree: root=%d nodes=%d mem=%d", e.RootPID, len(e.Processes), e.MemoryBytes)
	}
	if e.Connections != 1 || e.Agent == nil || e.Agent.Title != "Fix port monitor" {
		t.Fatalf("unexpected connections/agent: conns=%d agent=%+v", e.Connections, e.Agent)
	}

	// Second scan 150s later with memory growth -> leak detection + CPU delta
	makeFakeProc(t, proc, 200, 100, "node", "S", 220, 600*1024, "110", projDir, []string{"node", "server.js"}, nil)
	enriched2, _ := tracker.Enrich(proc, uid, home, raw, now.Add(150*time.Second), EnrichOptions{MinPort: 1, MaxPort: 65535, ShowBranches: true, LinkClaude: true})
	if len(enriched2) != 1 || !enriched2[0].IsLeaking(500*1048576) || enriched2[0].CPU <= 0 {
		t.Fatalf("expected leak and positive CPU: growth=%d cpu=%.2f", enriched2[0].MemoryGrowth(), enriched2[0].CPU)
	}
	if _, ok := tracker.SampleHostCPU(proc); ok {
		t.Fatal("first host CPU sample should return false")
	}

	// Third scan with listener gone -> stopped host recorded
	enriched3, stopped3 := tracker.Enrich(proc, uid, home, nil, now.Add(160*time.Second), EnrichOptions{MinPort: 1, MaxPort: 65535})
	if len(enriched3) != 0 || len(stopped3) != 1 || stopped3[0].Port != 3000 {
		t.Fatalf("expected stopped host record: enriched=%d stopped=%+v", len(enriched3), stopped3)
	}
}

func TestCodexSessionResolverAndPrettyCommand(t *testing.T) {
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	sessDir := filepath.Join(codexDir, "sessions", "2026")
	_ = os.MkdirAll(sessDir, 0700)
	codexID := "44444444-4444-4444-8444-444444444444"
	work := filepath.Join(home, "proj")
	sub := filepath.Join(work, "apps", "web")
	_ = os.MkdirAll(sub, 0700)
	_ = os.WriteFile(filepath.Join(codexDir, "session_index.jsonl"),
		[]byte(fmt.Sprintf(`{"id":%q,"thread_name":"Audit Linux ports"}`+"\n", codexID)), 0600)
	_ = os.WriteFile(filepath.Join(sessDir, "s.jsonl"),
		[]byte(fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"timestamp":"2026-11-16T12:00:00Z"}}`+"\n", codexID, work)), 0600)

	r := NewAgentSessionResolver(home)
	sess := r.Resolve(map[string]string{}, sub, true, true)
	if sess == nil || sess.Kind != AgentCodex || sess.Title != "Audit Linux ports" {
		t.Fatalf("expected codex session match, got %+v", sess)
	}
	if IsValidSessionID("not-a-uuid") || !IsValidSessionID(codexID) {
		t.Fatal("unexpected session ID validation")
	}
	if PrettyCommand([]string{"/usr/bin/node", "/app/node_modules/.bin/vite", "--port", "5173"}, "node") != "vite --port 5173" {
		t.Fatalf("unexpected pretty command: %q", PrettyCommand([]string{"/usr/bin/node", "/app/node_modules/.bin/vite", "--port", "5173"}, "node"))
	}
	if PrettyCommand(nil, "python3") != "python3" {
		t.Fatal("empty args should fall back to comm")
	}
	if jsFramework(map[string]string{"storybook": "^8.1.0"}, "storybook dev") != "Storybook 8" {
		t.Fatal("expected Storybook 8")
	}
	if pythonFramework("fastapi dev", "") != "FastAPI" {
		t.Fatal("expected FastAPI")
	}
}

func TestScanActiveSessionsClaudeAndCodex(t *testing.T) {
	proc := t.TempDir()
	home := t.TempDir()
	uid := uint32(os.Getuid())
	_ = os.WriteFile(filepath.Join(proc, "stat"), []byte("btime 1700000000\n"), 0600)

	workDir := filepath.Join(home, "repo")
	_ = os.MkdirAll(workDir, 0700)

	// Claude session JSON
	claudeID := "22222222-2222-4222-8222-222222222222"
	_ = os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0700)
	_ = os.WriteFile(filepath.Join(home, ".claude", "sessions", "301.json"),
		[]byte(fmt.Sprintf(`{"pid":301,"sessionId":%q,"startedAt":1700000005000,"cwd":%q}`, claudeID, workDir)), 0600)
	makeFakeProc(t, proc, 301, 1, "claude", "S", 10, 1024, "100", workDir, []string{"claude"}, nil)

	// Codex process with open transcript fd + idle codex mcp-server helper
	codexID := "33333333-3333-4333-8333-333333333333"
	codexSessDir := filepath.Join(home, ".codex", "sessions", "2026")
	_ = os.MkdirAll(codexSessDir, 0700)
	codexFile := filepath.Join(codexSessDir, "rollout.jsonl")
	_ = os.WriteFile(codexFile, []byte(fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q}}`+"\n", codexID, workDir)), 0600)
	makeFakeProc(t, proc, 302, 1, "codex", "S", 10, 1024, "200", workDir, []string{"codex"}, nil)
	_ = os.Symlink(codexFile, filepath.Join(proc, "302", "fd", "7"))
	makeFakeProc(t, proc, 303, 1, "codex", "S", 10, 1024, "300", workDir, []string{"codex", "mcp-server"}, nil)

	sessions := ScanActiveSessions(proc, home, uid, true, true, time.Unix(1700000010, 0))
	if len(sessions) != 2 {
		t.Fatalf("expected 2 active sessions (helper excluded), got %+v", sessions)
	}
	if sessions[0].SessionID != claudeID || sessions[0].Evidence() != "Active session" {
		t.Fatalf("unexpected claude active session: %+v", sessions[0])
	}
	if sessions[1].SessionID != codexID {
		t.Fatalf("unexpected codex active session: %+v", sessions[1])
	}
}

func makeFakeProc(t *testing.T, proc string, pid, ppid int, comm, state string, cpuTicks, rssKB uint64, startTicks, dir string, cmdline []string, env map[string]string) {
	t.Helper()
	base := filepath.Join(proc, strconv.Itoa(pid))
	_ = os.MkdirAll(filepath.Join(base, "fd"), 0700)
	// Fields after ") ": 0=state 1=ppid ... 11=utime 12=stime ... 19=startticks
	fields := make([]string, 20)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = state
	fields[1] = strconv.Itoa(ppid)
	fields[11] = strconv.FormatUint(cpuTicks, 10)
	fields[12] = "0"
	fields[19] = startTicks
	statLine := fmt.Sprintf("%d (%s) %s\n", pid, comm, strings.Join(fields, " "))
	_ = os.WriteFile(filepath.Join(base, "stat"), []byte(statLine), 0600)
	_ = os.WriteFile(filepath.Join(base, "comm"), []byte(comm+"\n"), 0600)
	_ = os.WriteFile(filepath.Join(base, "status"), []byte(fmt.Sprintf("VmRSS:\t%d kB\n", rssKB)), 0600)
	_ = os.WriteFile(filepath.Join(base, "cmdline"), []byte(strings.Join(cmdline, "\x00")+"\x00"), 0600)
	var envBuf strings.Builder
	for k, v := range env {
		envBuf.WriteString(k)
		envBuf.WriteByte('=')
		envBuf.WriteString(v)
		envBuf.WriteByte(0)
	}
	_ = os.WriteFile(filepath.Join(base, "environ"), []byte(envBuf.String()), 0600)
	_ = os.Remove(filepath.Join(base, "exe"))
	_ = os.Remove(filepath.Join(base, "cwd"))
	_ = os.Symlink("/usr/bin/"+comm, filepath.Join(base, "exe"))
	_ = os.Symlink(dir, filepath.Join(base, "cwd"))
}

// Agents start MCP servers directly, but run dev servers through a shell.
func TestAgentToolServersStayHidden(t *testing.T) {
	proc := t.TempDir()
	home := t.TempDir()
	uid := uint32(os.Getuid())
	_ = os.WriteFile(filepath.Join(proc, "stat"), []byte("cpu  100 0 100 800 0 0 0 0\nbtime 1700000000\n"), 0600)
	_ = os.MkdirAll(filepath.Join(proc, "net"), 0700)
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp"), []byte(""), 0600)
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp6"), []byte(""), 0600)
	workDir := filepath.Join(home, "repo")
	_ = os.MkdirAll(workDir, 0700)

	// The native Claude Code binary is named after its version.
	makeFakeProc(t, proc, 500, 1, "2.1.345", "S", 1, 1024, "100", workDir, []string{"claude"}, nil)
	_ = os.Remove(filepath.Join(proc, "500", "exe"))
	_ = os.Symlink("/home/me/.local/share/claude/versions/2.1.345", filepath.Join(proc, "500", "exe"))
	makeFakeProc(t, proc, 510, 500, "uv", "S", 1, 1024, "110", workDir, []string{"uv", "tool", "uvx", "serena"}, nil)
	makeFakeProc(t, proc, 520, 510, "python3.12", "S", 1, 1024, "120", workDir, []string{"python", "serena"}, nil)
	makeFakeProc(t, proc, 525, 520, "python3.12", "S", 1, 1024, "125", workDir, []string{"python", "-c", "dashboard"}, nil)
	makeFakeProc(t, proc, 530, 500, "zsh", "S", 1, 1024, "130", workDir, []string{"zsh", "-c", "npm run dev"}, nil)
	makeFakeProc(t, proc, 540, 530, "node", "S", 1, 1024, "140", workDir, []string{"node", "server.js"}, nil)
	makeFakeProc(t, proc, 550, 1, "codex", "S", 1, 1024, "150", workDir, []string{"codex"}, nil)
	makeFakeProc(t, proc, 560, 550, "node", "S", 1, 1024, "160", workDir, []string{"node", "mcp.js"}, nil)

	raw := []Listener{
		{Port: 24282, Address: "127.0.0.1", PID: 520, Name: "python3.12", Directory: workDir, StartTicks: "120"},
		{Port: 24224, Address: "127.0.0.1", PID: 525, Name: "python3.12", Directory: workDir, StartTicks: "125"},
		{Port: 3000, Address: "127.0.0.1", PID: 540, Name: "node", Directory: workDir, StartTicks: "140"},
		{Port: 3001, Address: "127.0.0.1", PID: 560, Name: "node", Directory: workDir, StartTicks: "160"},
	}
	enriched, _ := NewHistoryTracker(home).Enrich(proc, uid, home, raw, time.Unix(1700000100, 0), EnrichOptions{MinPort: 1, MaxPort: 65535})
	if len(enriched) != 1 || enriched[0].Port != 3000 {
		t.Fatalf("expected only the shell-launched dev server, got %+v", enriched)
	}
}
