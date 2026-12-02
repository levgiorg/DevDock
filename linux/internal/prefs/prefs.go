package prefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/levgiorg/DevDock/linux/internal/scan"
)

// CleanUpMode controls whether cleanup suggestions are hidden or shown.
type CleanUpMode string

const (
	CleanUpOff CleanUpMode = "off"
	CleanUpAsk CleanUpMode = "ask"
)

// Config holds user preferences persisted under $XDG_CONFIG_HOME/devdock/config.json.
type Config struct {
	ScanIntervalSec        int         `json:"scanIntervalSec"`
	MinPort                int         `json:"minPort"`
	MaxPort                int         `json:"maxPort"`
	CleanUpMode            CleanUpMode `json:"cleanUpMode"`
	CleanUpNotify          bool        `json:"cleanUpNotify"`
	CleanUpDeletedWorktree bool        `json:"cleanUpDeletedWorktree"`
	CleanUpIdleHours       int         `json:"cleanUpIdleHours"`
	CleanUpRunningDays     int         `json:"cleanUpRunningDays"`
	ForceQuitSeconds       int         `json:"forceQuitSeconds"`
	ProtectedProcesses     []string    `json:"protectedProcesses"`
	NotificationsEnabled   bool        `json:"notificationsEnabled"`
	ThresholdGB            float64     `json:"thresholdGB"`
	LeakWarnings           bool        `json:"leakWarnings"`
	SnoozeMinutes          int         `json:"snoozeMinutes"`
	StartStopAlerts        bool        `json:"startStopAlerts"`
	LinkClaude             bool        `json:"linkClaude"`
	LinkCodex              bool        `json:"linkCodex"`
	ShowBranches           bool        `json:"showBranches"`
	ShowBranchPrefixes     bool        `json:"showBranchPrefixes"`
	ShowContainers         bool        `json:"showContainers"`
	PreferredEditor        string      `json:"preferredEditor"`
}

// DefaultConfig returns the macOS-aligned defaults (telemetry off, cleanup off, alerts opt-in).
func DefaultConfig() Config {
	return Config{
		ScanIntervalSec:        2,
		MinPort:                1,
		MaxPort:                65535,
		CleanUpMode:            CleanUpOff,
		CleanUpNotify:          true,
		CleanUpDeletedWorktree: true,
		CleanUpIdleHours:       4,
		CleanUpRunningDays:     3,
		ForceQuitSeconds:       3,
		ProtectedProcesses:     []string{"postgres", "redis-server", "mongod", "mysqld", "mysql"},
		NotificationsEnabled:   false,
		ThresholdGB:            2.0,
		LeakWarnings:           true,
		SnoozeMinutes:          60,
		StartStopAlerts:        false,
		LinkClaude:             true,
		LinkCodex:              true,
		ShowBranches:           true,
		ShowBranchPrefixes:     false,
		ShowContainers:         true,
		PreferredEditor:        "auto",
	}
}

// Normalized returns a copy of c with out-of-range fields clamped to safe bounds.
func (c Config) Normalized() Config {
	def := DefaultConfig()
	if c.ScanIntervalSec != 1 && c.ScanIntervalSec != 2 && c.ScanIntervalSec != 5 && c.ScanIntervalSec != 10 {
		c.ScanIntervalSec = def.ScanIntervalSec
	}
	if c.MinPort < 1 || c.MinPort > 65535 {
		c.MinPort = def.MinPort
	}
	if c.MaxPort < c.MinPort || c.MaxPort > 65535 {
		c.MaxPort = 65535
	}
	if c.CleanUpMode != CleanUpOff && c.CleanUpMode != CleanUpAsk {
		c.CleanUpMode = CleanUpOff
	}
	if c.CleanUpIdleHours < 1 || c.CleanUpIdleHours > 168 {
		c.CleanUpIdleHours = def.CleanUpIdleHours
	}
	if c.CleanUpRunningDays < 1 || c.CleanUpRunningDays > 90 {
		c.CleanUpRunningDays = def.CleanUpRunningDays
	}
	if c.ForceQuitSeconds < 1 || c.ForceQuitSeconds > 60 {
		c.ForceQuitSeconds = def.ForceQuitSeconds
	}
	if c.ThresholdGB < 0.5 || c.ThresholdGB > 1024 {
		c.ThresholdGB = def.ThresholdGB
	}
	if c.SnoozeMinutes < 1 || c.SnoozeMinutes > 1440 {
		c.SnoozeMinutes = def.SnoozeMinutes
	}
	if c.PreferredEditor == "" {
		c.PreferredEditor = "auto"
	}
	if c.ProtectedProcesses == nil {
		c.ProtectedProcesses = append([]string(nil), def.ProtectedProcesses...)
	}
	return c
}

// ProtectedSet returns the protected process names as a lookup set.
func (c Config) ProtectedSet() map[string]bool {
	set := make(map[string]bool, len(c.ProtectedProcesses))
	for _, p := range c.ProtectedProcesses {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			set[trimmed] = true
		}
	}
	return set
}

// ConfigPath returns the user-scoped config.json path.
func ConfigPath(configHome, home string) string {
	base := ResolveConfigHome(configHome, home)
	return filepath.Join(base, "devdock", "config.json")
}

// ResolveConfigHome resolves $XDG_CONFIG_HOME or falls back to ~/.config.
func ResolveConfigHome(configHome, home string) string {
	if configHome != "" && filepath.IsAbs(configHome) {
		return filepath.Clean(configHome)
	}
	return filepath.Join(home, ".config")
}

// Load reads config.json safely or returns DefaultConfig when absent/invalid.
func Load(configHome, home string) Config {
	path := ConfigPath(configHome, home)
	data, err := scan.ReadBounded(path, 256*1024)
	if err != nil {
		return DefaultConfig()
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig()
	}
	return cfg.Normalized()
}

// Save writes cfg atomically with user-only permissions (0700 dir, 0600 file).
func Save(configHome, home string, cfg Config) error {
	path := ConfigPath(configHome, home)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg.Normalized(), "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// AutostartPath returns the user-only XDG autostart desktop file path.
func AutostartPath(configHome, home string) string {
	return filepath.Join(ResolveConfigHome(configHome, home), "autostart", "devdock-tray.desktop")
}

// AutostartEnabled reports whether the user autostart desktop entry exists.
func AutostartEnabled(configHome, home string) bool {
	info, err := os.Lstat(AutostartPath(configHome, home))
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular()
}

// SetAutostart writes or removes the user-scoped XDG autostart entry.
func SetAutostart(configHome, home, execPath string, enabled bool) error {
	path := AutostartPath(configHome, home)
	if !enabled {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !filepath.IsAbs(execPath) || strings.ContainsAny(execPath, "\r\n\x00") {
		return errors.New("executable path must be an absolute single-line path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	escaped := strings.ReplaceAll(execPath, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	desktop := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=DevDock
Comment=Local development servers and Docker ports in your tray
Exec="%s"
Terminal=false
Categories=Development;Utility;
X-GNOME-Autostart-enabled=true
`, escaped)
	return os.WriteFile(path, []byte(desktop), 0600)
}

// WtpStatus describes the state of ~/.local/bin/wtp.
type WtpStatus string

const (
	WtpInstalled    WtpStatus = "installed"
	WtpNotInstalled WtpStatus = "notInstalled"
	WtpOther        WtpStatus = "other"
	WtpUnavailable  WtpStatus = "unavailable"
)

// WtpLinkPath returns ~/.local/bin/wtp.
func WtpLinkPath(home string) string {
	return filepath.Join(home, ".local", "bin", "wtp")
}

// ResolveSiblingCLI finds the `devdock` CLI binary beside trayExecutable or on PATH.
func ResolveSiblingCLI(trayExecutable string) string {
	if trayExecutable != "" && filepath.IsAbs(trayExecutable) {
		resolved, err := filepath.EvalSymlinks(trayExecutable)
		if err == nil {
			sibling := filepath.Join(filepath.Dir(resolved), "devdock")
			if info, err := os.Stat(sibling); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
				return sibling
			}
		}
	}
	return ""
}

// CheckWtp inspects ~/.local/bin/wtp without modifying the filesystem.
func CheckWtp(targetCLI, home string) (WtpStatus, string) {
	if targetCLI == "" || !filepath.IsAbs(targetCLI) {
		return WtpUnavailable, ""
	}
	resolvedTarget, err := filepath.EvalSymlinks(targetCLI)
	if err != nil {
		resolvedTarget = filepath.Clean(targetCLI)
	}
	linkPath := WtpLinkPath(home)
	dest, err := os.Readlink(linkPath)
	if err != nil {
		if _, statErr := os.Lstat(linkPath); statErr == nil {
			return WtpOther, linkPath
		}
		return WtpNotInstalled, ""
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(linkPath), dest)
	}
	resolvedDest, err := filepath.EvalSymlinks(dest)
	if err != nil {
		resolvedDest = filepath.Clean(dest)
	}
	if resolvedDest == resolvedTarget {
		return WtpInstalled, resolvedDest
	}
	return WtpOther, resolvedDest
}

// InstallWtp creates ~/.local/bin/wtp without administrator rights or overwriting another command.
func InstallWtp(targetCLI, home string) error {
	if !filepath.IsAbs(targetCLI) || !filepath.IsAbs(home) || strings.ContainsAny(targetCLI+home, "\x00") {
		return errors.New("target and home paths must be absolute")
	}
	localDir := filepath.Join(home, ".local")
	binDir := filepath.Join(localDir, "bin")
	uid := uint32(os.Getuid())
	for _, dir := range []string{localDir, binDir} {
		if _, err := os.Lstat(dir); os.IsNotExist(err) {
			if err := os.Mkdir(dir, 0755); err != nil {
				return err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return errors.New("command directory must be a user-owned directory")
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != uid || info.Mode().Perm()&0022 != 0 {
			return errors.New("command directory must be owned by you without group or other write access")
		}
	}
	linkPath := WtpLinkPath(home)
	if dest, err := os.Readlink(linkPath); err == nil && dest == targetCLI {
		return nil
	}
	// os.Symlink fails atomically with EEXIST and never overwrites another command.
	if err := os.Symlink(targetCLI, linkPath); err != nil {
		return errors.New("an existing command at ~/.local/bin/wtp will not be replaced")
	}
	return nil
}

// UninstallWtp removes ~/.local/bin/wtp only when it currently points to targetCLI.
func UninstallWtp(targetCLI, home string) error {
	status, _ := CheckWtp(targetCLI, home)
	if status != WtpInstalled {
		return nil
	}
	return os.Remove(WtpLinkPath(home))
}
