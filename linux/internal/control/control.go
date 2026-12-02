package control

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/levgiorg/DevDock/linux/internal/docker"
	"github.com/levgiorg/DevDock/linux/internal/scan"
)

// Target captures the immutable listener identity verified before sending any signal.
type Target struct {
	PID         int
	UID         uint32
	StartTicks  string
	Executable  string
	Directory   string
	Port        int
	ProcessName string
	IsContainer bool
	LaunchArgs  []string
	LaunchDir   string
	Environ     map[string]string
}

// SyscallOps abstracts OS process signalling and spawning for deterministic unit testing.
type SyscallOps interface {
	Signal(pid int, sig syscall.Signal) error
	Spawn(exe string, args []string, dir string, env map[string]string) error
}

type realOps struct{}

func (realOps) Signal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

func (realOps) Spawn(exe string, args []string, dir string, env map[string]string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		flat := make([]string, 0, len(env))
		for k, v := range env {
			flat = append(flat, k+"="+v)
		}
		cmd.Env = flat
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devNull.Close()
	cmd.Stdin = devNull
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	return cmd.Start()
}

var infrastructureNames = map[string]bool{
	"systemd": true, "init": true, "dbus-daemon": true, "launchd": true,
	"docker": true, "dockerd": true, "docker-proxy": true, "containerd": true,
	"limactl": true, "ssh": true, "sshd": true, "claude": true, "codex": true,
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true,
	"turbo": true, "nx": true,
}

// IsInfrastructure reports whether executable/comm belongs to protected system, shell, or agent tooling.
func IsInfrastructure(executable, comm string) bool {
	base := filepath.Base(executable)
	if infrastructureNames[comm] || infrastructureNames[base] {
		return true
	}
	lower := strings.ToLower(executable)
	return strings.Contains(lower, "@anthropic-ai/claude-code") || strings.Contains(lower, "/codex/")
}

// DenialReason re-inspects procfs and refuses ambiguous, shared, protected, or mutated processes.
func DenialReason(target Target, procRoot string, selfPID int, selfUID uint32, protected map[string]bool) string {
	if target.IsContainer {
		return "Containers must be controlled through Docker, not by signalling a host process."
	}
	if target.PID <= 1 || target.PID == selfPID || target.StartTicks == "" || target.Executable == "" || target.Directory == "" {
		return "The process identity is incomplete or protected. Refresh and try again."
	}
	if target.UID != selfUID {
		return "Only processes owned by the current user can be controlled."
	}
	if protected[target.ProcessName] || protected[filepath.Base(target.Executable)] {
		return "This process is on your protected list."
	}
	if IsInfrastructure(target.Executable, target.ProcessName) {
		return "This service is shared infrastructure, a shell, or an agent process."
	}

	fresh, ok := scan.ReadProcInfo(procRoot, target.PID, selfUID, true)
	if !ok || fresh.StartTicks != target.StartTicks {
		return "The process identity changed or exited. Refresh and try again."
	}
	if fresh.Executable != target.Executable || fresh.Directory != target.Directory {
		return "The process executable or working directory changed. Refresh and try again."
	}
	if IsInfrastructure(fresh.Executable, fresh.Comm) {
		return "This service is shared infrastructure, a shell, or an agent process."
	}

	listeners, _ := scan.ScanProcesses(procRoot, selfUID)
	portOwners := map[int]bool{}
	targetPorts := map[int]bool{}
	for _, l := range listeners {
		if l.Port == target.Port {
			portOwners[l.PID] = true
		}
		if l.PID == target.PID {
			targetPorts[l.Port] = true
		}
	}
	if len(portOwners) != 1 || !portOwners[target.PID] {
		return "Port ownership is ambiguous or the service stopped. Refresh and try again."
	}
	if len(targetPorts) > 1 {
		return "This process serves multiple ports. Manage it in its original terminal."
	}
	return ""
}

// Stop validates identity, sends SIGTERM (+SIGCONT if stopped), waits, and re-validates before SIGKILL.
func Stop(target Target, procRoot string, protected map[string]bool, forceQuitDelay time.Duration, ops SyscallOps) error {
	if ops == nil {
		ops = realOps{}
	}
	if reason := DenialReason(target, procRoot, os.Getpid(), uint32(os.Getuid()), protected); reason != "" {
		return errors.New(reason)
	}
	if err := ops.Signal(target.PID, syscall.SIGTERM); err != nil {
		return err
	}
	// A SIGSTOP-paused process cannot handle SIGTERM until continued.
	_ = ops.Signal(target.PID, syscall.SIGCONT)

	if forceQuitDelay <= 0 {
		forceQuitDelay = 3 * time.Second
	}
	deadline := time.Now().Add(forceQuitDelay)
	for time.Now().Before(deadline) {
		if hasExited(target, procRoot, ops) {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Re-check full identity, port ownership, exe, and cwd before SIGKILL.
	if reason := DenialReason(target, procRoot, os.Getpid(), uint32(os.Getuid()), protected); reason == "" {
		_ = ops.Signal(target.PID, syscall.SIGKILL)
	}
	exitDeadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(exitDeadline) {
		if hasExited(target, procRoot, ops) {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	if hasExited(target, procRoot, ops) {
		return nil
	}
	return errors.New("the process could not be stopped safely")
}

// Pause sends SIGSTOP after re-validating target identity.
func Pause(target Target, procRoot string, protected map[string]bool, ops SyscallOps) error {
	return signalValidated(target, syscall.SIGSTOP, procRoot, protected, ops)
}

// Resume sends SIGCONT after re-validating target identity.
func Resume(target Target, procRoot string, protected map[string]bool, ops SyscallOps) error {
	return signalValidated(target, syscall.SIGCONT, procRoot, protected, ops)
}

func signalValidated(target Target, sig syscall.Signal, procRoot string, protected map[string]bool, ops SyscallOps) error {
	if ops == nil {
		ops = realOps{}
	}
	if reason := DenialReason(target, procRoot, os.Getpid(), uint32(os.Getuid()), protected); reason != "" {
		return errors.New(reason)
	}
	return ops.Signal(target.PID, sig)
}

// CanLaunch reports whether target has intact non-shell executable arguments safe to re-execute.
func CanLaunch(target Target) bool {
	if target.IsContainer || target.Executable == "" || !strings.HasPrefix(target.Executable, "/") || strings.ContainsRune(target.Executable, 0) {
		return false
	}
	if len(target.LaunchArgs) == 0 || target.LaunchArgs[0] == "" || target.Directory == "" || target.LaunchDir != target.Directory {
		return false
	}
	for _, arg := range target.LaunchArgs {
		if strings.ContainsRune(arg, 0) {
			return false
		}
	}
	base := filepath.Base(target.Executable)
	switch base {
	case "sh", "bash", "zsh", "dash", "fish", "env":
		return false
	}
	first := target.LaunchArgs[0]
	if first == target.Executable || first == base {
		return true
	}
	if strings.HasPrefix(first, "/") {
		r1, err1 := filepath.EvalSymlinks(first)
		r2, err2 := filepath.EvalSymlinks(target.Executable)
		return err1 == nil && err2 == nil && r1 == r2
	}
	return false
}

// Restart stops target after identity verification, confirms the port is free, and respawns intact argv.
func Restart(target Target, procRoot string, protected map[string]bool, forceQuitDelay time.Duration, ops SyscallOps) error {
	if ops == nil {
		ops = realOps{}
	}
	if !CanLaunch(target) {
		return errors.New("restart refused: executable arguments or directory cannot be verified")
	}
	if info, err := os.Stat(target.Directory); err != nil || !info.IsDir() {
		return errors.New("restart refused: working directory no longer exists")
	}
	if err := Stop(target, procRoot, protected, forceQuitDelay, ops); err != nil {
		return err
	}
	listeners, _ := scan.ScanProcesses(procRoot, target.UID)
	for _, l := range listeners {
		if l.Port == target.Port {
			return errors.New("restart refused: port is still occupied")
		}
	}
	return ops.Spawn(target.Executable, target.LaunchArgs[1:], target.Directory, target.Environ)
}

// ContainerAction executes an allowlisted Docker action with full pre-action identity re-check.
func ContainerAction(socket, id, action string) error {
	if socket == "" {
		socket = docker.DiscoverSocket()
	}
	if socket == "" {
		return errors.New("no trusted local Docker Unix socket found")
	}
	if !docker.ValidID(id) || !docker.ValidAction(action) {
		return errors.New("invalid Docker container ID or action")
	}
	client := docker.NewClient(socket)
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	expected, err := client.Inspect(ctx, id)
	cancel()
	if err != nil {
		return err
	}
	if !docker.AllowedState(action, expected) {
		return errors.New("container state does not allow this action")
	}
	actCtx, actCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer actCancel()
	return client.Perform(actCtx, action, expected)
}

func hasExited(target Target, procRoot string, ops SyscallOps) bool {
	if info, ok := scan.ReadProcInfo(procRoot, target.PID, target.UID, false); ok {
		return info.StartTicks != target.StartTicks
	}
	// If procRoot lacks the pid entry (e.g. removed after simulated SIGTERM), check signal 0.
	if _, err := os.Stat(filepath.Join(procRoot, strconv.Itoa(target.PID))); os.IsNotExist(err) {
		return true
	}
	err := ops.Signal(target.PID, 0)
	return errors.Is(err, syscall.ESRCH)
}
