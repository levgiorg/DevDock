package scan

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTCPParsing(t *testing.T) {
	data := []byte("0: 0100007F:1F90 00000000:0000 0A 0:0 0:0 0 1000 0 42\n1: 00000000000000000000000001000000:01BB 0:0 0A 0:0 0:0 0 1000 0 43\n2: 0100007F:1F90 0:0 01 0:0 0:0 0 1000 0 44")
	got := ParseTCP(data, 1000)
	if len(got) != 2 || got[0].address != "127.0.0.1" || got[0].port != 8080 || got[1].address != "::1" {
		t.Fatalf("unexpected sockets: %+v", got)
	}
	if len(ParseTCP(data, 1001)) != 0 {
		t.Fatal("cross-user socket leaked")
	}
	for _, value := range []string{"bad", "GG:1234", "0100007F:10000", "0100007F:0"} {
		if _, _, err := DecodeAddress(value); err == nil {
			t.Fatal(value)
		}
	}
}

func TestStartTicksHandlesParentheses(t *testing.T) {
	value := "12 (server ) with spaces) S " + strings.Repeat("0 ", 18) + "123 0"
	if StartTicks([]byte(value)) != "123" {
		t.Fatal(StartTicks([]byte(value)))
	}
	if StartTicks([]byte("bad")) != "" {
		t.Fatal("malformed stat accepted")
	}
}

func TestBoundedReadsAndWorktree(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "file")
	if err := os.WriteFile(p, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBounded(p, 2); err == nil {
		t.Fatal("oversize accepted")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBounded(link, 8); err == nil {
		t.Fatal("symlink accepted")
	}
	fifo := filepath.Join(root, "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := ReadBounded(fifo, 8); err == nil || time.Since(start) > time.Second {
		t.Fatal("FIFO did not fail promptly")
	}
	git := filepath.Join(root, ".git-meta", "worktrees", "wt1")
	if err := os.MkdirAll(git, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte("ref: refs/heads/feature/linux\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: .git-meta/worktrees/wt1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	info := ResolveGit(root)
	if info.Branch != "feature/linux" || !info.IsWorktree {
		t.Fatalf("unexpected git info: %+v", info)
	}
	if BranchFor(root) != "feature/linux" {
		t.Fatal("worktree branch missing")
	}
	if got := BranchName([]byte("0123456789abcdef0123456789abcdef01234567\n")); got != "01234567" {
		t.Fatalf("detached head mismatch: %q", got)
	}
}

func TestProjectNameManifests(t *testing.T) {
	if ProjectName("") != "Unknown" {
		t.Fatal("empty dir should be Unknown")
	}
	pkgDir := t.TempDir()
	nested := filepath.Join(pkgDir, "apps", "web")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"my-web\u202e"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ProjectName(nested); got != "my-web" {
		t.Fatalf("expected my-web, got %q", got)
	}

	goDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module github.com/acme/api-server\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ProjectName(goDir); got != "api-server" {
		t.Fatalf("expected api-server, got %q", got)
	}

	cargoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cargoDir, "Cargo.toml"), []byte("[package]\nname = \"rust-svc\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ProjectName(cargoDir); got != "rust-svc" {
		t.Fatalf("expected rust-svc, got %q", got)
	}

	pyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pyDir, "pyproject.toml"), []byte("[project]\nname = \"py-svc\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ProjectName(pyDir); got != "py-svc" {
		t.Fatalf("expected py-svc, got %q", got)
	}
}

func TestClean(t *testing.T) {
	if Clean("name\x1b]52;secret\n\u202eevil") != "name]52;secretevil" {
		t.Fatal("unsafe terminal controls")
	}
}

func TestRealLinuxListenerIsReadOnly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("real /proc integration requires Linux")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	processes, warnings := ScanProcesses("/proc", uint32(os.Getuid()))
	found := false
	for _, p := range processes {
		if p.PID == os.Getpid() && p.Port == port {
			found = p.StartTicks != "" && p.Executable != ""
		}
	}
	if !found {
		t.Fatalf("own listener not found: %v", warnings)
	}
	c, err := net.DialTimeout("tcp", l.Addr().String(), time.Second)
	if err != nil {
		t.Fatal("inspection interfered with listener:", err)
	}
	c.Close()
}

func TestProcessFixture(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, strconv.Itoa(os.Getpid()))
	if err := os.MkdirAll(filepath.Join(base, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "net"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"net/tcp":                             fmt.Sprintf("0: 0100007F:1F90 0:0 0A 0:0 0:0 0 %d 0 42\n", os.Getuid()),
		"net/tcp6":                            "",
		strconv.Itoa(os.Getpid()) + "/stat":   fmt.Sprintf("%d (fixture) S %s123 0", os.Getpid(), strings.Repeat("0 ", 18)),
		strconv.Itoa(os.Getpid()) + "/comm":   "fixture\n",
		strconv.Itoa(os.Getpid()) + "/status": "VmRSS:\t42 kB\n",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"fd/3": "socket:[42]", "exe": "/fixture", "cwd": root} {
		if err := os.Symlink(target, filepath.Join(base, name)); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := ScanProcesses(root, uint32(os.Getuid()))
	if len(got) != 1 || got[0].MemoryBytes != 42*1024 || got[0].Port != 8080 {
		t.Fatalf("%+v", got)
	}
}
