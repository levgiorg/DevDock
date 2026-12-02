package prefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLoadSaveAndNormalize(t *testing.T) {
	home := t.TempDir()
	cfgHome := filepath.Join(home, ".config")

	// Missing config falls back to safe defaults (notifications off, cleanup off).
	def := Load(cfgHome, home)
	if def.NotificationsEnabled || def.CleanUpMode != CleanUpOff || def.ScanIntervalSec != 2 {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	custom := def
	custom.NotificationsEnabled = true
	custom.CleanUpMode = CleanUpAsk
	custom.ThresholdGB = 4.5
	custom.ScanIntervalSec = 5
	custom.ProtectedProcesses = []string{"postgres", "redis-server"}
	if err := Save(cfgHome, home, custom); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	loaded := Load(cfgHome, home)
	if !loaded.NotificationsEnabled || loaded.CleanUpMode != CleanUpAsk || loaded.ThresholdGB != 4.5 || loaded.ScanIntervalSec != 5 {
		t.Fatalf("round-trip mismatch: %+v", loaded)
	}
	if !loaded.ProtectedSet()["postgres"] || loaded.ProtectedSet()["nginx"] {
		t.Fatalf("unexpected protected set: %+v", loaded.ProtectedSet())
	}

	// Out-of-range values clamp cleanly.
	bad := Config{ScanIntervalSec: 99, MinPort: -1, MaxPort: 99999, CleanUpMode: "automatic", ThresholdGB: 0.1, SnoozeMinutes: 0}
	norm := bad.Normalized()
	if norm.ScanIntervalSec != 2 || norm.MinPort != 1 || norm.MaxPort != 65535 || norm.CleanUpMode != CleanUpOff || norm.ThresholdGB != 2.0 {
		t.Fatalf("unexpected normalization: %+v", norm)
	}
}

func TestAutostart(t *testing.T) {
	home := t.TempDir()
	cfgHome := filepath.Join(home, ".config")
	if AutostartEnabled(cfgHome, home) {
		t.Fatal("autostart should initially be disabled")
	}
	if err := SetAutostart(cfgHome, home, "relative/path", true); err == nil {
		t.Fatal("relative exec path must be rejected")
	}
	if err := SetAutostart(cfgHome, home, "/home/dev/.local/bin/devdock-tray", true); err != nil {
		t.Fatalf("enable autostart failed: %v", err)
	}
	if !AutostartEnabled(cfgHome, home) {
		t.Fatal("autostart should be enabled")
	}
	data, err := os.ReadFile(AutostartPath(cfgHome, home))
	if err != nil || !strings.Contains(string(data), `Exec="/home/dev/.local/bin/devdock-tray"`) {
		t.Fatalf("unexpected desktop file: %q err=%v", string(data), err)
	}
	if err := SetAutostart(cfgHome, home, "", false); err != nil {
		t.Fatalf("disable autostart failed: %v", err)
	}
	if AutostartEnabled(cfgHome, home) {
		t.Fatal("autostart should be removed")
	}
}

func TestWtpInstallAndNonOverwrite(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(binDir, 0755)
	cli := filepath.Join(binDir, "devdock")
	trayExe := filepath.Join(binDir, "devdock-tray")
	_ = os.WriteFile(cli, []byte("#!/bin/sh\n"), 0755)
	_ = os.WriteFile(trayExe, []byte("#!/bin/sh\n"), 0755)

	if got := ResolveSiblingCLI(trayExe); got == "" {
		t.Fatal("expected sibling devdock CLI")
	}
	if st, _ := CheckWtp(cli, home); st != WtpNotInstalled {
		t.Fatalf("expected notInstalled, got %s", st)
	}
	if err := InstallWtp(cli, home); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if st, _ := CheckWtp(cli, home); st != WtpInstalled {
		t.Fatalf("expected installed, got %s", st)
	}
	// Idempotent install when already pointing to same binary
	if err := InstallWtp(cli, home); err != nil {
		t.Fatalf("idempotent install failed: %v", err)
	}
	if err := UninstallWtp(cli, home); err != nil {
		t.Fatalf("uninstall failed: %v", err)
	}
	if st, _ := CheckWtp(cli, home); st != WtpNotInstalled {
		t.Fatalf("expected notInstalled after uninstall, got %s", st)
	}

	// Refuse to overwrite another existing command
	existing := WtpLinkPath(home)
	_ = os.WriteFile(existing, []byte("other-tool"), 0755)
	if st, _ := CheckWtp(cli, home); st != WtpOther {
		t.Fatalf("expected WtpOther, got %s", st)
	}
	if err := InstallWtp(cli, home); err == nil {
		t.Fatal("must refuse to overwrite existing wtp")
	}
	// Uninstall must not remove someone else's command
	_ = UninstallWtp(cli, home)
	if _, err := os.Stat(existing); err != nil {
		t.Fatal("existing foreign command was removed")
	}
}
