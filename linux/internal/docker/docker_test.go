package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeDocker(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	// Short socket path avoids the 104-byte Unix domain socket path limit.
	directory, err := os.MkdirTemp("", "ddsock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	socket := filepath.Join(directory, "docker.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	go func() { _ = server.Serve(l) }()
	d := NewClient(socket)
	t.Cleanup(func() { d.Close(); _ = server.Close() })
	return d
}

func TestDockerFreshIdentityAndState(t *testing.T) {
	id := strings.Repeat("a", 64)
	current := Inspection{ID: id, Name: "/fixture"}
	current.State.Running = true
	current.State.Status = "running"
	current.HostConfig.PortBindings = map[string][]Binding{"8080/tcp": {{"127.0.0.1", "34567"}}}
	expected := current
	posts := 0
	d := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(current)
		} else {
			posts++
			if r.URL.RequestURI() != "/containers/"+id+"/stop?t=10" {
				t.Errorf("unexpected endpoint %s", r.URL)
			}
			w.WriteHeader(204)
		}
	})
	if err := d.Perform(context.Background(), "stop", expected); err != nil {
		t.Fatal(err)
	}
	if posts != 1 {
		t.Fatal(posts)
	}
	current.Name = "/renamed"
	if err := d.Perform(context.Background(), "stop", expected); err == nil || posts != 1 {
		t.Fatal("stale identity allowed")
	}
	current = expected
	current.HostConfig.PortBindings = map[string][]Binding{"8080/tcp": {{"127.0.0.1", "34568"}}}
	if err := d.Perform(context.Background(), "stop", expected); err == nil || posts != 1 {
		t.Fatal("stale port mappings allowed")
	}
	current = expected
	current.State.Running = false
	if err := d.Perform(context.Background(), "stop", expected); err == nil || posts != 1 {
		t.Fatal("stale state allowed")
	}
	for _, bad := range []string{"abc", "../other", strings.Repeat("A", 64)} {
		if ValidID(bad) {
			t.Fatal(bad)
		}
	}
	for _, path := range []string{"/containers/create", "/containers/../stop", "/containers/" + id + "/kill", "/info\r\nInjected: true"} {
		if AllowedRequest("POST", path) {
			t.Fatal(path)
		}
	}
}

func TestDockerMalformedAndStoppedMappings(t *testing.T) {
	id := strings.Repeat("b", 64)
	i := Inspection{ID: id, Name: "/stopped"}
	i.HostConfig.PortBindings = map[string][]Binding{"80/tcp": {{"127.0.0.1", "34567"}}, "53/udp": {{"", "53"}}, "90/tcp": {{"bad-ip", "bad"}}}
	d := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/containers/json" {
			fmt.Fprintf(w, `[{"Id":%q,"Names":["/stopped"],"State":"exited","Image":"ghcr.io/acme/postgres:16@sha256:deadbeef"}]`, id)
		} else {
			_ = json.NewEncoder(w).Encode(i)
		}
	})
	got, err := d.List(context.Background())
	if err != nil || len(got) != 1 || len(got[0].Ports) != 1 || got[0].Ports[0] != "127.0.0.1:34567 -> 80/tcp" {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].ShortImage() != "postgres:16" || got[0].IsRunning() {
		t.Fatalf("unexpected short image or running state: %+v", got[0])
	}
	malformed := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "not JSON") })
	if _, err := malformed.List(context.Background()); err == nil {
		t.Fatal("malformed JSON accepted")
	}
	if TrustedSocket("tcp://localhost:2375") || TrustedSocket(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("non-socket accepted")
	}
}

func TestDockerBoundsRedirectsAndDeadline(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"body": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, strings.Repeat("x", 8*1024*1024+1))
		},
		"header": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Oversized", strings.Repeat("x", 32768))
			_, _ = io.WriteString(w, "[]")
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://example.invalid/", http.StatusFound)
		},
		"deadline": func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	} {
		t.Run(name, func(t *testing.T) {
			d := fakeDocker(t, handler)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			started := time.Now()
			if _, err := d.List(ctx); err == nil {
				t.Fatal("unsafe response accepted")
			}
			if time.Since(started) > 2*time.Second {
				t.Fatal("request exceeded deadline")
			}
		})
	}
}

func TestAllowedState(t *testing.T) {
	var stopped Inspection
	var running Inspection
	running.State.Running = true
	var paused Inspection
	paused.State.Running = true
	paused.State.Paused = true

	if !AllowedState("start", stopped) || AllowedState("stop", stopped) {
		t.Fatal("unexpected stopped state rules")
	}
	if !AllowedState("stop", running) || !AllowedState("pause", running) || AllowedState("unpause", running) {
		t.Fatal("unexpected running state rules")
	}
	if !AllowedState("unpause", paused) || AllowedState("pause", paused) {
		t.Fatal("unexpected paused state rules")
	}
}

func TestContainerStatsComposeAndProtection(t *testing.T) {
	id := strings.Repeat("c", 64)
	d := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/containers/json?all=1":
			fmt.Fprintf(w, `[{"Id":%q,"Names":["/web-db-1"],"Image":"postgres:16-alpine","State":"running","Labels":{"com.docker.compose.project":"web","com.docker.compose.service":"db","com.docker.compose.project.working_dir":"/srv/web"},"Ports":[{"IP":"127.0.0.1","PrivatePort":5432,"PublicPort":5432,"Type":"tcp"}]}]`, id)
		case "/containers/" + id + "/stats?stream=false&one-shot=true":
			_, _ = io.WriteString(w, `{"read":"2026-11-16T12:00:00Z","memory_stats":{"usage":104857600,"stats":{"inactive_file":4857600}},"cpu_stats":{"cpu_usage":{"total_usage":500000000}}}`)
		default:
			w.WriteHeader(404)
		}
	})
	list, err := d.List(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("unexpected list: %+v err=%v", list, err)
	}
	c := list[0]
	if c.ComposeProject != "web" || c.ComposeService != "db" || c.WorkingDir != "/srv/web" {
		t.Fatalf("missing compose labels: %+v", c)
	}
	if !c.IsProtected(map[string]bool{"postgres": true}) {
		t.Fatal("postgres container should be protected")
	}
	if (Container{Image: "nginx:alpine"}).IsProtected(map[string]bool{"postgres": true}) {
		t.Fatal("nginx container should not be protected")
	}
	stats, err := d.Stats(context.Background(), id)
	if err != nil || stats.MemoryBytes != 100000000 || stats.CPUNanoseconds != 500000000 {
		t.Fatalf("unexpected stats: %+v err=%v", stats, err)
	}
	if _, err := d.Stats(context.Background(), "bad-id"); err == nil {
		t.Fatal("expected error for invalid ID")
	}
}

func TestDockerActualLifecycle(t *testing.T) {
	id := os.Getenv("DEVDOCK_TEST_CONTAINER")
	sentinel := os.Getenv("DEVDOCK_TEST_SENTINEL")
	if id == "" || sentinel == "" {
		t.Skip("requires uniquely labeled CI fixtures")
	}
	if !ValidID(id) || !ValidID(sentinel) || id == sentinel {
		t.Fatal("invalid fixture IDs")
	}
	d := NewClient("/var/run/docker.sock")
	defer d.Close()
	for _, action := range []string{"pause", "unpause", "restart", "stop", "start"} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		before, err := d.Inspect(ctx, id)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if err = d.Perform(ctx, action, before); err != nil {
			cancel()
			t.Fatal(action, err)
		}
		alive, err := d.Inspect(ctx, sentinel)
		cancel()
		if err != nil || !alive.State.Running {
			t.Fatal("sibling fixture affected", err)
		}
	}
}
