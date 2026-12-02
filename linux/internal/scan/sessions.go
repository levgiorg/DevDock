package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AgentKind identifies a supported coding agent.
type AgentKind string

const (
	AgentClaudeCode AgentKind = "Claude Code"
	AgentCodex      AgentKind = "Codex"
)

// AgentSession describes a linked coding-agent session for a server.
type AgentSession struct {
	Kind       AgentKind
	ID         string
	Title      string
	Transcript string
	StartedAt  time.Time
	Directory  string
}

// ActiveAgentSession represents a currently running coding-agent process (read-only).
type ActiveAgentSession struct {
	Kind      AgentKind
	PID       int
	StartedAt time.Time
	Directory string
	SessionID string
}

// Evidence returns the display label matching macOS ActiveSessions.swift.
func (a ActiveAgentSession) Evidence() string {
	if a.SessionID == "" {
		return "Agent process detected"
	}
	return "Active session"
}

// IsValidSessionID validates a 36-character canonical UUID string.
func IsValidSessionID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// AgentSessionResolver resolves server-to-agent attribution from local bounded session files.
type AgentSessionResolver struct {
	home         string
	claudeCache  map[string]cachedClaude
	codexIndex   map[string]AgentSession
	codexIndexed time.Time
}

type cachedClaude struct {
	session   AgentSession
	checkedAt time.Time
}

// NewAgentSessionResolver constructs a resolver rooted at home.
func NewAgentSessionResolver(home string) *AgentSessionResolver {
	return &AgentSessionResolver{
		home:        home,
		claudeCache: map[string]cachedClaude{},
		codexIndex:  map[string]AgentSession{},
	}
}

// Resolve attributes a server to Claude Code (via CLAUDE_CODE_SESSION_ID) or Codex (via cwd).
func (r *AgentSessionResolver) Resolve(env map[string]string, cwd string, claude, codex bool) *AgentSession {
	if r == nil || r.home == "" {
		return nil
	}
	if claude {
		if id, ok := env["CLAUDE_CODE_SESSION_ID"]; ok && IsValidSessionID(id) {
			sess := r.claudeSession(id)
			return &sess
		}
	}
	if !codex || env["CLAUDE_CODE_SESSION_ID"] != "" || cwd == "" {
		return nil
	}
	r.refreshCodexIndexIfNeeded(time.Now())
	dir := filepath.Clean(cwd)
	for len(dir) > len(r.home) {
		if sess, ok := r.codexIndex[dir]; ok {
			copySess := sess
			return &copySess
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return nil
}

func (r *AgentSessionResolver) claudeSession(id string) AgentSession {
	if cached, ok := r.claudeCache[id]; ok && time.Since(cached.checkedAt) < 30*time.Second {
		return cached.session
	}
	transcript := r.findClaudeTranscript(id)
	var title, directory string
	var created time.Time
	if transcript != "" {
		head := readHeadText(transcript, 256*1024)
		tail := readTailText(transcript, 512*1024)
		title = lastClaudeTitle(tail)
		if title == "" {
			title = lastClaudeTitle(head)
		}
		if title == "" {
			title = firstClaudePrompt(head)
		}
		directory = firstJSONStringValue(head, "cwd")
		if info, err := os.Stat(transcript); err == nil {
			created = info.ModTime()
		}
	}
	sess := AgentSession{
		Kind:       AgentClaudeCode,
		ID:         id,
		Title:      Clean(title),
		Transcript: transcript,
		StartedAt:  created,
		Directory:  Clean(directory),
	}
	r.claudeCache[id] = cachedClaude{session: sess, checkedAt: time.Now()}
	return sess
}

func (r *AgentSessionResolver) findClaudeTranscript(id string) string {
	projects := filepath.Join(r.home, ".claude", "projects")
	entries, err := os.ReadDir(projects)
	if err != nil {
		return ""
	}
	limit := min(len(entries), 10000)
	for _, entry := range entries[:limit] {
		candidate := filepath.Join(projects, entry.Name(), id+".jsonl")
		info, err := os.Lstat(candidate)
		if err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

func lastClaudeTitle(text string) string {
	var title string
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, `"type":"custom-title"`) && !strings.Contains(line, `"type":"ai-title"`) {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if custom, ok := obj["customTitle"].(string); ok && custom != "" {
			return custom
		}
		if ai, ok := obj["aiTitle"].(string); ok && ai != "" {
			title = ai
		}
	}
	return title
}

func firstClaudePrompt(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, `"type":"user"`) {
			continue
		}
		var obj struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		trimmed := strings.TrimSpace(obj.Message.Content)
		if trimmed == "" || strings.HasPrefix(trimmed, "<") {
			continue
		}
		firstLine, _, _ := strings.Cut(trimmed, "\n")
		if len(firstLine) > 60 {
			return firstLine[:60]
		}
		return firstLine
	}
	return ""
}

func firstJSONStringValue(text, key string) string {
	needle := `"` + key + `"`
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, needle) {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if val, ok := obj[key].(string); ok && val != "" {
			return val
		}
	}
	return ""
}

func (r *AgentSessionResolver) refreshCodexIndexIfNeeded(now time.Time) {
	if now.Sub(r.codexIndexed) <= 60*time.Second {
		return
	}
	r.codexIndexed = now
	codexDir := filepath.Join(r.home, ".codex")
	titles := map[string]string{}
	for _, line := range strings.Split(readTailText(filepath.Join(codexDir, "session_index.jsonl"), 1024*1024), "\n") {
		var row struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if json.Unmarshal([]byte(line), &row) == nil && row.ID != "" && row.ThreadName != "" {
			titles[row.ID] = row.ThreadName
		}
	}

	sessionsRoot := filepath.Join(codexDir, "sessions")
	cutoff := now.Add(-72 * time.Hour)
	type entry struct {
		sess AgentSession
		mod  time.Time
	}
	found := map[string]entry{}
	visited := 0
	_ = filepath.WalkDir(sessionsRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		visited++
		if visited > 20000 {
			return filepath.SkipAll
		}
		if d.IsDir() || filepath.Ext(path) != ".jsonl" || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			return nil
		}
		head := readHeadText(path, 64*1024)
		firstLine, _, _ := strings.Cut(head, "\n")
		var meta struct {
			Payload struct {
				ID        string `json:"id"`
				CWD       string `json:"cwd"`
				Timestamp string `json:"timestamp"`
			} `json:"payload"`
		}
		if json.Unmarshal([]byte(firstLine), &meta) != nil {
			return nil
		}
		id, cwd := meta.Payload.ID, meta.Payload.CWD
		if !IsValidSessionID(id) || !strings.HasPrefix(cwd, "/") {
			return nil
		}
		if prev, ok := found[cwd]; ok && prev.mod.After(info.ModTime()) {
			return nil
		}
		started, _ := time.Parse(time.RFC3339Nano, meta.Payload.Timestamp)
		found[cwd] = entry{
			sess: AgentSession{
				Kind:       AgentCodex,
				ID:         id,
				Title:      Clean(titles[id]),
				Transcript: path,
				StartedAt:  started,
				Directory:  Clean(cwd),
			},
			mod: info.ModTime(),
		}
		return nil
	})
	next := make(map[string]AgentSession, len(found))
	for k, v := range found {
		next[k] = v.sess
	}
	r.codexIndex = next
}

// ScanActiveSessions detects running Claude Code and Codex sessions from procfs without reading prompts.
func ScanActiveSessions(proc, home string, uid uint32, claude, codex bool, now time.Time) []ActiveAgentSession {
	if !claude && !codex {
		return nil
	}
	procs, err := ReadProcessMap(proc, uid)
	if err != nil {
		return nil
	}
	boot := readBootTime(proc)
	pids := make([]int, 0, len(procs))
	for pid := range procs {
		pids = append(pids, pid)
	}
	sort.Ints(pids)

	codexRoot := filepath.Join(home, ".codex", "sessions") + string(filepath.Separator)
	var rows []ActiveAgentSession
	seenIDs := map[string]bool{}
	candidates := 0

	for _, pid := range pids {
		if candidates >= 256 {
			break
		}
		p := procs[pid]
		detail, ok := ReadProcInfo(proc, pid, uid, true)
		if !ok {
			continue
		}
		kind, matched := detectAgentKind(detail.Executable, p.Comm)
		if !matched {
			continue
		}
		if (kind == AgentClaudeCode && !claude) || (kind == AgentCodex && !codex) {
			continue
		}
		candidates++
		started := parseStartTime(boot, p.StartTicks)
		var detected []ActiveAgentSession

		if kind == AgentClaudeCode {
			metaPath := filepath.Join(home, ".claude", "sessions", strconv.Itoa(pid)+".json")
			if data, err := ReadBounded(metaPath, 16*1024); err == nil {
				var meta struct {
					PID       int     `json:"pid"`
					SessionID string  `json:"sessionId"`
					StartedAt float64 `json:"startedAt"`
					CWD       string  `json:"cwd"`
				}
				if json.Unmarshal(data, &meta) == nil && meta.PID == pid && IsValidSessionID(meta.SessionID) {
					metaStart := meta.StartedAt / 1000.0
					procUnix := float64(started.Unix())
					if started.IsZero() || (metaStart >= procUnix-5 && metaStart <= float64(now.Unix())+30) {
						dir := meta.CWD
						if dir == "" {
							dir = detail.Directory
						}
						detected = append(detected, ActiveAgentSession{
							Kind:      kind,
							PID:       pid,
							StartedAt: started,
							Directory: Clean(dir),
							SessionID: meta.SessionID,
						})
					}
				}
			}
		}

		if kind == AgentCodex {
			if fds, err := boundedEntries(filepath.Join(proc, strconv.Itoa(pid), "fd")); err == nil {
				checked := 0
				for _, fd := range fds {
					if checked >= 64 {
						break
					}
					target, err := os.Readlink(filepath.Join(proc, strconv.Itoa(pid), "fd", fd.Name()))
					if err != nil || !strings.HasPrefix(target, codexRoot) || !strings.HasSuffix(target, ".jsonl") {
						continue
					}
					checked++
					head := readHeadText(target, 64*1024)
					first, _, _ := strings.Cut(head, "\n")
					var meta struct {
						Type    string `json:"type"`
						Payload struct {
							ID  string `json:"id"`
							CWD string `json:"cwd"`
						} `json:"payload"`
					}
					if json.Unmarshal([]byte(first), &meta) == nil && meta.Type == "session_meta" && IsValidSessionID(meta.Payload.ID) {
						dir := meta.Payload.CWD
						if dir == "" {
							dir = detail.Directory
						}
						detected = append(detected, ActiveAgentSession{
							Kind:      kind,
							PID:       pid,
							StartedAt: started,
							Directory: Clean(dir),
							SessionID: meta.Payload.ID,
						})
					}
				}
			}
		}

		if len(detected) == 0 {
			if kind == AgentCodex && isIdleCodexHelper(detail.Cmdline) {
				continue
			}
			detected = append(detected, ActiveAgentSession{
				Kind:      kind,
				PID:       pid,
				StartedAt: started,
				Directory: Clean(detail.Directory),
			})
		}

		after, ok := ReadProcInfo(proc, pid, uid, false)
		if !ok || after.StartTicks != p.StartTicks {
			continue
		}
		for _, item := range detected {
			key := string(item.Kind) + ":" + item.SessionID
			if item.SessionID == "" {
				key = string(item.Kind) + ":pid-" + strconv.Itoa(item.PID) + "-" + p.StartTicks
			}
			if !seenIDs[key] {
				seenIDs[key] = true
				rows = append(rows, item)
			}
		}
	}
	return rows
}

func detectAgentKind(exe, comm string) (AgentKind, bool) {
	base := filepath.Base(exe)
	if base == "claude" || comm == "claude" || strings.Contains(exe, "/claude/versions/") {
		return AgentClaudeCode, true
	}
	if base == "codex" || comm == "codex" {
		return AgentCodex, true
	}
	return "", false
}

func isIdleCodexHelper(cmdline []string) bool {
	if len(cmdline) <= 1 {
		return false
	}
	for _, arg := range cmdline[1:] {
		switch arg {
		case "app-server", "mcp-server", "exec-server", "stdio-to-uds":
			return true
		}
	}
	return false
}

func readHeadText(path string, limit int64) string {
	data, err := ReadBounded(path, limit)
	if err != nil {
		return ""
	}
	return string(data)
}

func readTailText(path string, limit int64) string {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	size := info.Size()
	if size > limit {
		if _, err := f.Seek(size-limit, 0); err != nil {
			return ""
		}
	}
	buf := make([]byte, min(size, limit))
	n, _ := f.Read(buf)
	text := string(buf[:n])
	if size > limit {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			text = text[idx+1:]
		}
	}
	return text
}
