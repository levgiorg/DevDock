package scan

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode"
)

// Listener describes a current-user TCP listener discovered from Linux procfs.
type Listener struct {
	Port        int    `json:"port"`
	Address     string `json:"address"`
	PID         int    `json:"pid"`
	Name        string `json:"name"`
	Executable  string `json:"executable"`
	Directory   string `json:"directory"`
	Branch      string `json:"branch,omitempty"`
	StartTicks  string `json:"startTicks"`
	MemoryBytes uint64 `json:"memoryBytes"`
}

type socket struct {
	port    int
	address string
	inode   string
}

// Clean strips control characters and Unicode bidi overrides from untrusted strings.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
}

// ReadBounded reads a regular file without following symlinks or blocking on FIFOs.
func ReadBounded(path string, limit int64) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("file exceeds read limit")
	}
	return b, nil
}

// DecodeAddress parses a hex IP:port entry from /proc/net/tcp or tcp6.
func DecodeAddress(value string) (string, int, error) {
	host, portHex, ok := strings.Cut(value, ":")
	if !ok {
		return "", 0, fmt.Errorf("invalid address")
	}
	raw, err := hex.DecodeString(host)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return "", 0, fmt.Errorf("invalid address bytes")
	}
	for base := 0; base < len(raw); base += 4 {
		raw[base], raw[base+3] = raw[base+3], raw[base]
		raw[base+1], raw[base+2] = raw[base+2], raw[base+1]
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil || port == 0 {
		return "", 0, fmt.Errorf("invalid port")
	}
	return net.IP(raw).String(), int(port), nil
}

// ParseTCP extracts listening sockets owned by uid from /proc/net/tcp{,6} contents.
func ParseTCP(data []byte, uid uint32) []socket {
	result := []socket{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || f[3] != "0A" {
			continue
		}
		owner, err := strconv.ParseUint(f[7], 10, 32)
		if err != nil || uint32(owner) != uid {
			continue
		}
		address, port, err := DecodeAddress(f[1])
		if err != nil {
			continue
		}
		if _, err = strconv.ParseUint(f[9], 10, 64); err != nil || f[9] == "0" {
			continue
		}
		result = append(result, socket{port: port, address: address, inode: f[9]})
	}
	return result
}

// StartTicks extracts field 22 (process start time in clock ticks) from /proc/<pid>/stat.
func StartTicks(data []byte) string {
	end := strings.LastIndex(string(data), ") ")
	if end < 0 {
		return ""
	}
	f := strings.Fields(string(data[end+2:]))
	if len(f) <= 19 {
		return ""
	}
	if _, err := strconv.ParseUint(f[19], 10, 64); err != nil {
		return ""
	}
	return f[19]
}

// GitInfo holds a repository's current branch and whether the directory is a worktree.
type GitInfo struct {
	Branch     string
	IsWorktree bool
}

// ResolveGit walks up from directory to read the current Git branch and worktree status.
func ResolveGit(directory string) GitInfo {
	current := directory
	for depth := 0; depth < 32 && current != ""; depth++ {
		git := filepath.Join(current, ".git")
		if info, err := os.Lstat(git); err == nil {
			if info.IsDir() {
				data, err := ReadBounded(filepath.Join(git, "HEAD"), 32768)
				if err == nil {
					return GitInfo{Branch: BranchName(data)}
				}
				return GitInfo{}
			}
			data, err := ReadBounded(git, 32768)
			if err != nil {
				return GitInfo{}
			}
			if !strings.HasPrefix(string(data), "gitdir: ") {
				return GitInfo{}
			}
			pointer := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir: "))
			if !filepath.IsAbs(pointer) {
				pointer = filepath.Join(current, pointer)
			}
			head, err := ReadBounded(filepath.Join(pointer, "HEAD"), 32768)
			if err != nil {
				return GitInfo{}
			}
			return GitInfo{
				Branch:     BranchName(head),
				IsWorktree: strings.Contains(filepath.ToSlash(pointer), "/worktrees/"),
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return GitInfo{}
}

// BranchFor returns the active Git branch or short commit hash for directory.
func BranchFor(directory string) string {
	return ResolveGit(directory).Branch
}

// BranchName parses a Git HEAD file payload into a branch name or 8-char commit hash.
func BranchName(data []byte) string {
	value := strings.TrimSpace(string(data))
	if strings.HasPrefix(value, "ref: refs/heads/") {
		return Clean(strings.TrimPrefix(value, "ref: refs/heads/"))
	}
	if len(value) == 40 || len(value) == 64 {
		if _, err := hex.DecodeString(value); err == nil {
			return value[:8]
		}
	}
	return ""
}

// ProjectName reads a bounded project name from common manifests, falling back to folder name.
func ProjectName(directory string) string {
	if directory == "" {
		return "Unknown"
	}
	current := directory
	for depth := 0; depth < 16 && current != "" && current != "/"; depth++ {
		if data, err := ReadBounded(filepath.Join(current, "package.json"), 256*1024); err == nil {
			var pkg struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(data, &pkg) == nil && strings.TrimSpace(pkg.Name) != "" {
				return Clean(strings.TrimSpace(pkg.Name))
			}
		}
		if data, err := ReadBounded(filepath.Join(current, "go.mod"), 64*1024); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "module ") {
					mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
					if base := filepath.Base(mod); base != "." && base != "/" && base != "" {
						return Clean(base)
					}
				}
			}
		}
		if data, err := ReadBounded(filepath.Join(current, "Cargo.toml"), 64*1024); err == nil {
			if name := tomlName(string(data), "package"); name != "" {
				return Clean(name)
			}
		}
		if data, err := ReadBounded(filepath.Join(current, "pyproject.toml"), 64*1024); err == nil {
			if name := tomlName(string(data), "project"); name != "" {
				return Clean(name)
			}
			if name := tomlName(string(data), "tool.poetry"); name != "" {
				return Clean(name)
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	base := filepath.Base(directory)
	if base == "." || base == "/" || base == "" {
		return "Unknown"
	}
	return Clean(base)
}

func tomlName(text, section string) string {
	inSection := false
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "[") {
			inSection = line == "["+section+"]"
			continue
		}
		if !inSection || !strings.HasPrefix(line, "name") {
			continue
		}
		_, rest, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		if len(rest) >= 2 && ((rest[0] == '"' && rest[len(rest)-1] == '"') || (rest[0] == '\'' && rest[len(rest)-1] == '\'')) {
			return strings.TrimSpace(rest[1 : len(rest)-1])
		}
	}
	return ""
}

// ScanProcesses inspects procfs for current-user listening TCP sockets with verified start ticks.
func ScanProcesses(proc string, uid uint32) ([]Listener, []string) {
	result := []Listener{}
	warnings := []string{}
	sockets := map[string][]socket{}
	for _, name := range []string{"tcp", "tcp6"} {
		data, err := ReadBounded(filepath.Join(proc, "net", name), 8*1024*1024)
		if err != nil {
			warnings = append(warnings, "Cannot read /proc/net/"+name)
			continue
		}
		for _, s := range ParseTCP(data, uid) {
			sockets[s.inode] = append(sockets[s.inode], s)
		}
	}
	entries, err := boundedEntries(proc)
	if err != nil {
		return result, append(warnings, "Cannot enumerate /proc")
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		base := filepath.Join(proc, entry.Name())
		info, err := os.Stat(base)
		if err != nil {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != uid {
			continue
		}
		before, err := ReadBounded(filepath.Join(base, "stat"), 65536)
		if err != nil {
			continue
		}
		started := StartTicks(before)
		if started == "" {
			continue
		}
		fds, err := boundedEntries(filepath.Join(base, "fd"))
		if err != nil {
			continue
		}
		owned := map[string]bool{}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(base, "fd", fd.Name()))
			if err == nil && strings.HasPrefix(link, "socket:[") && strings.HasSuffix(link, "]") {
				owned[strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")] = true
			}
		}
		name, _ := ReadBounded(filepath.Join(base, "comm"), 4096)
		exe, _ := os.Readlink(filepath.Join(base, "exe"))
		cwd, _ := os.Readlink(filepath.Join(base, "cwd"))
		status, _ := ReadBounded(filepath.Join(base, "status"), 65536)
		memory := parseVmRSS(string(status))
		after, err := ReadBounded(filepath.Join(base, "stat"), 65536)
		if err != nil || StartTicks(after) != started {
			continue
		}
		branch := ""
		matched := false
		for inode := range owned {
			for _, s := range sockets[inode] {
				if !matched {
					branch = BranchFor(cwd)
					matched = true
				}
				result = append(result, Listener{
					Port:        s.port,
					Address:     s.address,
					PID:         pid,
					Name:        strings.TrimSpace(string(name)),
					Executable:  exe,
					Directory:   cwd,
					Branch:      branch,
					StartTicks:  started,
					MemoryBytes: memory,
				})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Port != result[j].Port {
			return result[i].Port < result[j].Port
		}
		if result[i].PID != result[j].PID {
			return result[i].PID < result[j].PID
		}
		return result[i].Address < result[j].Address
	})
	return result, warnings
}

func parseVmRSS(status string) uint64 {
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				value, err := strconv.ParseUint(fields[1], 10, 64)
				if err == nil && value < 1<<50 {
					return value * 1024
				}
			}
		}
	}
	return 0
}

func boundedEntries(path string) ([]os.DirEntry, error) {
	directory, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(65537)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > 65536 {
		return nil, fmt.Errorf("directory exceeds inspection limit")
	}
	return entries, nil
}
