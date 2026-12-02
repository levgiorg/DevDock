package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/levgiorg/DevDock/linux/internal/ui"
)

func TestParseArgs(t *testing.T) {
	var errBuf bytes.Buffer
	cfg, help, err := parseArgs([]string{"--version"}, &errBuf)
	if err != nil || help || !cfg.showVersion {
		t.Fatalf("unexpected version parse: cfg=%+v help=%v err=%v", cfg, help, err)
	}

	cfg, help, err = parseArgs([]string{"--help"}, &errBuf)
	if err != nil || !help {
		t.Fatalf("unexpected help parse: help=%v err=%v", help, err)
	}

	cfg, help, err = parseArgs([]string{"--window", "--snapshot", "out.png", "--sample", "--page", "detail"}, &errBuf)
	if err != nil || help || !cfg.showWindow || cfg.snapshotPath != "out.png" || !cfg.sampleData || cfg.snapshotPage != "detail" {
		t.Fatalf("unexpected flags parse: cfg=%+v help=%v err=%v", cfg, help, err)
	}

	if _, _, err := parseArgs([]string{"extra"}, &errBuf); err == nil {
		t.Fatal("expected error for unexpected positional argument")
	}
}

func TestValidLocalURL(t *testing.T) {
	for _, good := range []string{"http://localhost:3000", "http://127.0.0.1:8080"} {
		if !validLocalURL(good) {
			t.Fatalf("expected valid local URL: %s", good)
		}
	}
	for _, bad := range []string{
		"https://example.com:3000",
		"http://user@localhost:3000",
		"file:///etc/passwd",
		"http://localhost:0",
		"http://localhost:70000",
		"javascript:alert(1)",
	} {
		if validLocalURL(bad) {
			t.Fatalf("rejected invalid URL check: %s", bad)
		}
	}
}

func TestSnapshotForCaptureSample(t *testing.T) {
	snap := snapshotForCapture(true, "/home/dev")
	if len(snap.Servers) != 4 || len(snap.RunningServers()) != 3 || !snap.HasScanned {
		t.Fatalf("unexpected sample snapshot: servers=%d running=%d", len(snap.Servers), len(snap.RunningServers()))
	}
	if !strings.Contains(snap.Servers[0].Title(), "linux tray") {
		t.Fatalf("unexpected first listener title: %q", snap.Servers[0].Title())
	}
}

func TestNotificationStopTarget(t *testing.T) {
	request := windowRequest{port: 3000, stopIdentity: "original"}
	snap := ui.Snapshot{Servers: []ui.ServerRow{{Port: 3000, IdentityKey: "replacement"}}}
	if _, ok := request.stopTarget(snap); ok {
		t.Fatal("matched replacement on reused port")
	}
	snap.Servers[0].IdentityKey = "original"
	if _, ok := request.stopTarget(snap); !ok {
		t.Fatal("missed original listener")
	}
	snap.Servers[0].IsContainer = true
	if _, ok := request.stopTarget(snap); ok {
		t.Fatal("matched a stopped container")
	}
}
