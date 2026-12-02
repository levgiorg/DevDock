package control

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/levgiorg/DevDock/linux/internal/docker"
)

type fakeOps struct {
	signals   []syscall.Signal
	killOnSig syscall.Signal
	procDir   string
	targetPID int
	spawned   bool
	spawnExe  string
	spawnArgs []string
}

func (f *fakeOps) Signal(pid int, sig syscall.Signal) error {
	f.signals = append(f.signals, sig)
	if sig != 0 && f.killOnSig == sig && f.procDir != "" {
		_ = os.RemoveAll(filepath.Join(f.procDir, strconv.Itoa(pid)))
		_ = os.WriteFile(filepath.Join(f.procDir, "net", "tcp"), []byte(""), 0600)
	}
	return nil
}

func (f *fakeOps) Spawn(exe string, args []string, _ string, _ map[string]string) error {
	f.spawned = true
	f.spawnExe = exe
	f.spawnArgs = append([]string(nil), args...)
	return nil
}

func setupProcFixture(t *testing.T, pid int, portHex string, startTicks, exePath, cwd string, comm string, extraPortHex string) string {
	t.Helper()
	proc := t.TempDir()
	uid := os.Getuid()
	_ = os.MkdirAll(filepath.Join(proc, "net"), 0700)
	tcpLines := fmt.Sprintf("0: 0100007F:%s 00000000:0000 0A 0:0 0:0 0 %d 0 42\n", portHex, uid)
	if extraPortHex != "" {
		tcpLines += fmt.Sprintf("1: 0100007F:%s 00000000:0000 0A 0:0 0:0 0 %d 0 43\n", extraPortHex, uid)
	}
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp"), []byte(tcpLines), 0600)
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp6"), []byte(""), 0600)

	base := filepath.Join(proc, strconv.Itoa(pid))
	_ = os.MkdirAll(filepath.Join(base, "fd"), 0700)
	fields := make([]string, 20)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[1] = "1"
	fields[19] = startTicks
	_ = os.WriteFile(filepath.Join(base, "stat"), []byte(fmt.Sprintf("%d (%s) %s\n", pid, comm, strings.Join(fields, " "))), 0600)
	_ = os.WriteFile(filepath.Join(base, "comm"), []byte(comm+"\n"), 0600)
	_ = os.WriteFile(filepath.Join(base, "status"), []byte("VmRSS:\t1024 kB\n"), 0600)
	_ = os.Symlink("socket:[42]", filepath.Join(base, "fd", "3"))
	if extraPortHex != "" {
		_ = os.Symlink("socket:[43]", filepath.Join(base, "fd", "4"))
	}
	_ = os.Symlink(exePath, filepath.Join(base, "exe"))
	_ = os.Symlink(cwd, filepath.Join(base, "cwd"))
	return proc
}

func TestValidationRejections(t *testing.T) {
	cwd := t.TempDir()
	pid := 50001
	proc := setupProcFixture(t, pid, "0BB8", "999", "/usr/bin/node", cwd, "node", "")
	uid := uint32(os.Getuid())
	protected := map[string]bool{"postgres": true}

	valid := Target{
		PID: pid, UID: uid, StartTicks: "999", Executable: "/usr/bin/node",
		Directory: cwd, Port: 3000, ProcessName: "node",
	}
	if r := DenialReason(valid, proc, os.Getpid(), uid, protected); r != "" {
		t.Fatalf("expected valid target, got %q", r)
	}

	// Container refusal
	cont := valid
	cont.IsContainer = true
	if DenialReason(cont, proc, os.Getpid(), uid, protected) == "" {
		t.Fatal("container target should be refused")
	}

	// Protected process refusal
	prot := valid
	prot.ProcessName = "postgres"
	if DenialReason(prot, proc, os.Getpid(), uid, protected) == "" {
		t.Fatal("protected process should be refused")
	}

	// Infrastructure refusal
	infra := valid
	infra.ProcessName = "sshd"
	if DenialReason(infra, proc, os.Getpid(), uid, protected) == "" {
		t.Fatal("infrastructure process should be refused")
	}

	// Stale start ticks
	stale := valid
	stale.StartTicks = "111"
	if DenialReason(stale, proc, os.Getpid(), uid, protected) == "" {
		t.Fatal("stale start ticks should be refused")
	}

	// Changed cwd
	moved := valid
	moved.Directory = "/tmp/other"
	if DenialReason(moved, proc, os.Getpid(), uid, protected) == "" {
		t.Fatal("changed directory should be refused")
	}

	// Multi-port PID refusal
	multiProc := setupProcFixture(t, pid, "0BB8", "999", "/usr/bin/node", cwd, "node", "0BB9")
	if DenialReason(valid, multiProc, os.Getpid(), uid, protected) == "" {
		t.Fatal("multi-port process should be refused")
	}
}

func TestStopPauseResumeAndRestart(t *testing.T) {
	cwd := t.TempDir()
	pid := 50002
	proc := setupProcFixture(t, pid, "0BB8", "777", "/usr/bin/node", cwd, "node", "")
	uid := uint32(os.Getuid())
	target := Target{
		PID: pid, UID: uid, StartTicks: "777", Executable: "/usr/bin/node",
		Directory: cwd, Port: 3000, ProcessName: "node",
		LaunchArgs: []string{"/usr/bin/node", "server.js"}, LaunchDir: cwd,
	}

	ops := &fakeOps{}
	if err := Pause(target, proc, nil, ops); err != nil {
		t.Fatalf("pause failed: %v", err)
	}
	if err := Resume(target, proc, nil, ops); err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if len(ops.signals) != 2 || ops.signals[0] != syscall.SIGSTOP || ops.signals[1] != syscall.SIGCONT {
		t.Fatalf("unexpected pause/resume signals: %v", ops.signals)
	}

	// Stop that escalates from SIGTERM -> SIGKILL
	opsKill := &fakeOps{killOnSig: syscall.SIGKILL, procDir: proc}
	if err := Stop(target, proc, nil, 40*time.Millisecond, opsKill); err != nil {
		t.Fatalf("stop escalation failed: %v", err)
	}
	if len(opsKill.signals) < 3 || opsKill.signals[0] != syscall.SIGTERM || opsKill.signals[len(opsKill.signals)-1] != syscall.SIGKILL {
		t.Fatalf("expected SIGTERM + SIGCONT + SIGKILL, got %v", opsKill.signals)
	}

	// Restart with clean SIGTERM exit
	proc2 := setupProcFixture(t, pid, "0BB8", "888", "/usr/bin/node", cwd, "node", "")
	target.StartTicks = "888"
	opsRestart := &fakeOps{killOnSig: syscall.SIGTERM, procDir: proc2}
	if err := Restart(target, proc2, nil, 100*time.Millisecond, opsRestart); err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	if !opsRestart.spawned || opsRestart.spawnExe != "/usr/bin/node" || len(opsRestart.spawnArgs) != 1 || opsRestart.spawnArgs[0] != "server.js" {
		t.Fatalf("unexpected spawn: %+v", opsRestart)
	}

	// Reject shell launch args
	shellTarget := target
	shellTarget.Executable = "/bin/bash"
	shellTarget.LaunchArgs = []string{"/bin/bash", "-c", "node"}
	if CanLaunch(shellTarget) {
		t.Fatal("shell launch must be rejected")
	}
	// Reject zero byte or mismatched launchDir
	badDir := target
	badDir.LaunchDir = "/other"
	if CanLaunch(badDir) {
		t.Fatal("mismatched launch dir must be rejected")
	}
	if err := Restart(shellTarget, proc2, nil, 20*time.Millisecond, opsRestart); err == nil {
		t.Fatal("restart of shell must be refused")
	}
}

func TestSharedPortAndContainerAction(t *testing.T) {
	cwd := t.TempDir()
	pid := 50003
	proc := setupProcFixture(t, pid, "0BB8", "555", "/usr/bin/node", cwd, "node", "")
	uid := uint32(os.Getuid())

	// Add a second listener on port 3000 (shared port)
	pid2 := 50004
	tcpLines, _ := os.ReadFile(filepath.Join(proc, "net", "tcp"))
	tcpLines = append(tcpLines, []byte(fmt.Sprintf("1: 0100007F:0BB8 00000000:0000 0A 0:0 0:0 0 %d 0 44\n", uid))...)
	_ = os.WriteFile(filepath.Join(proc, "net", "tcp"), tcpLines, 0600)
	base2 := filepath.Join(proc, strconv.Itoa(pid2))
	_ = os.MkdirAll(filepath.Join(base2, "fd"), 0700)
	_ = os.Symlink("socket:[44]", filepath.Join(base2, "fd", "3"))
	stat2, _ := os.ReadFile(filepath.Join(proc, strconv.Itoa(pid), "stat"))
	_ = os.WriteFile(filepath.Join(base2, "stat"), stat2, 0600)

	target := Target{PID: pid, UID: uid, StartTicks: "555", Executable: "/usr/bin/node", Directory: cwd, Port: 3000, ProcessName: "node"}
	if DenialReason(target, proc, os.Getpid(), uid, nil) == "" {
		t.Fatal("shared port should be refused")
	}
	if DenialReason(target, proc, os.Getpid(), uid+1, nil) == "" {
		t.Fatal("wrong UID should be refused")
	}
	if err := Stop(target, proc, nil, 10*time.Millisecond, &fakeOps{}); err == nil {
		t.Fatal("stop on shared port should fail")
	}
	if err := Pause(target, proc, nil, &fakeOps{}); err == nil {
		t.Fatal("pause on shared port should fail")
	}

	if err := ContainerAction(filepath.Join(t.TempDir(), "missing.sock"), strings.Repeat("a", 64), "stop"); err == nil {
		t.Fatal("missing socket should error")
	}
	if err := ContainerAction("/var/run/docker.sock", "bad", "stop"); err == nil {
		t.Fatal("invalid container id should error")
	}

	dir, err := os.MkdirTemp("", "ddctrl-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("d", 64)
	insp := docker.Inspection{ID: id, Name: "/app"}
	insp.State.Running = true
	insp.State.Status = "running"
	srv := &http.Server{
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				_ = json.NewEncoder(w).Encode(insp)
				return
			}
			w.WriteHeader(204)
		}),
	}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	if err := ContainerAction(sock, id, "stop"); err != nil {
		t.Fatalf("ContainerAction stop failed: %v", err)
	}
	if err := ContainerAction(sock, id, "start"); err == nil {
		t.Fatal("start on running container should fail")
	}

	// Test CanLaunch with non-existent directory in Restart
	missingDirTarget := Target{
		PID: 50005, UID: uid, StartTicks: "1", Executable: "/usr/bin/node",
		Directory: filepath.Join(t.TempDir(), "deleted"), Port: 3000, ProcessName: "node",
		LaunchArgs: []string{"node", "index.js"},
	}
	missingDirTarget.LaunchDir = missingDirTarget.Directory
	if err := Restart(missingDirTarget, proc, nil, 10*time.Millisecond, &fakeOps{}); err == nil {
		t.Fatal("restart with missing directory should fail")
	}
}
