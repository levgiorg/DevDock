package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidID reports whether id is a full 64-character lowercase hexadecimal container ID.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// ValidAction reports whether action is an allowlisted Docker container lifecycle action.
func ValidAction(action string) bool {
	switch action {
	case "start", "stop", "restart", "pause", "unpause":
		return true
	}
	return false
}

// Binding describes a container host port binding returned by Docker inspect.
type Binding struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

// Inspection holds the Docker container inspect payload used for pre-action validation.
type Inspection struct {
	ID    string `json:"Id"`
	Name  string `json:"Name"`
	State struct {
		Running   bool
		Paused    bool
		Status    string
		StartedAt string
	} `json:"State"`
	HostConfig struct {
		PortBindings map[string][]Binding
	} `json:"HostConfig"`
}

// PortStrings formats valid TCP port bindings in deterministic order.
func (i Inspection) PortStrings() []string {
	result := []string{}
	for internal, bindings := range i.HostConfig.PortBindings {
		port, protocol, ok := strings.Cut(internal, "/")
		if !ok || protocol != "tcp" {
			continue
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			continue
		}
		for _, b := range bindings {
			p, err := strconv.Atoi(b.HostPort)
			if err != nil || p < 1 || p > 65535 {
				continue
			}
			ip := b.HostIP
			if ip == "" {
				ip = "0.0.0.0"
			}
			if net.ParseIP(ip) == nil {
				continue
			}
			result = append(result, fmt.Sprintf("%s -> %d/tcp", net.JoinHostPort(ip, strconv.Itoa(p)), n))
		}
	}
	sort.Strings(result)
	return result
}

// Container describes a discovered Docker container and its TCP port mappings.
type Container struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Image          string   `json:"image"`
	State          string   `json:"state"`
	Ports          []string `json:"ports"`
	ComposeProject string   `json:"-"`
	ComposeService string   `json:"-"`
	WorkingDir     string   `json:"-"`
}

// ContainerStats captures one container's in-VM memory footprint and cumulative CPU nanoseconds.
type ContainerStats struct {
	MemoryBytes    uint64
	CPUNanoseconds uint64
	ReadAt         time.Time
}

// ImageName returns the short image repository basename without registry or tag.
func (c Container) ImageName() string {
	short := c.ShortImage()
	name, _, _ := strings.Cut(short, ":")
	return strings.ToLower(name)
}

// IsProtected reports whether the container runs a protected database service.
func (c Container) IsProtected(protected map[string]bool) bool {
	if protected[c.ImageName()] {
		return true
	}
	switch c.ImageName() {
	case "postgres", "postgresql", "postgis", "pgvector", "timescaledb":
		return protected["postgres"]
	case "mysql", "mariadb":
		return protected["mysql"] || protected["mysqld"]
	case "mongo", "mongodb":
		return protected["mongod"]
	case "redis":
		return protected["redis-server"]
	case "clickhouse", "cockroach", "cockroachdb", "yugabyte", "valkey", "keydb", "couchdb", "cassandra", "neo4j":
		return true
	}
	return false
}

// ShortImage strips registry prefix and digest from an image reference for compact UI display.
func (c Container) ShortImage() string {
	path, _, _ := strings.Cut(c.Image, "@")
	if idx := strings.LastIndex(path, "/"); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

// IsRunning reports whether the container is currently running or paused.
func (c Container) IsRunning() bool {
	return c.State == "running" || c.State == "paused"
}

// Client talks to a local Docker Unix socket with strict endpoint and response bounds.
type Client struct {
	http      *http.Client
	transport *http.Transport
}

// TrustedSocket verifies that path is an absolute Unix socket owned by the current user or root.
func TrustedSocket(path string) bool {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && (stat.Uid == uint32(os.Getuid()) || stat.Uid == 0)
}

// DiscoverSocket returns the first trusted local Docker Unix socket path, or empty string if none exists.
func DiscoverSocket() string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		fmt.Sprintf("/run/user/%d/docker.sock", os.Getuid()),
		filepath.Join(home, ".docker/run/docker.sock"),
		"/var/run/docker.sock",
	}
	for _, path := range candidates {
		if TrustedSocket(path) {
			return path
		}
	}
	return ""
}

// NewClient constructs a bounded Docker API client pinned to socket.
func NewClient(socket string) *Client {
	transport := &http.Transport{
		Proxy:                  nil,
		MaxConnsPerHost:        2,
		MaxIdleConnsPerHost:    1,
		MaxResponseHeaderBytes: 16 * 1024,
		ResponseHeaderTimeout:  15 * time.Second,
		DisableCompression:     true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if !TrustedSocket(socket) {
				return nil, errors.New("untrusted local Docker socket")
			}
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", socket)
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   18 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Client{http: client, transport: transport}
}

// Close closes idle HTTP connections held by the Docker client.
func (c *Client) Close() { c.transport.CloseIdleConnections() }

// AllowedRequest enforces the allowlist of Docker Engine API endpoints and methods.
func AllowedRequest(method, path string) bool {
	if method == "GET" && path == "/containers/json?all=1" {
		return true
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 3 || parts[0] != "containers" || !ValidID(parts[1]) {
		return false
	}
	if method == "GET" {
		return parts[2] == "json" || parts[2] == "stats?stream=false&one-shot=true"
	}
	action := strings.TrimSuffix(parts[2], "?t=10")
	return method == "POST" && ValidAction(action) && (parts[2] == action || ((action == "stop" || action == "restart") && parts[2] == action+"?t=10"))
}

func (c *Client) request(ctx context.Context, method, path string, target any) error {
	if !AllowedRequest(method, path) {
		return errors.New("Docker endpoint is not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	response, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	const max = 8 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(response.Body, max+1))
	if err != nil {
		return err
	}
	if len(body) > max {
		return errors.New("Docker response exceeds limit")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Docker returned HTTP %d", response.StatusCode)
	}
	if target != nil {
		return json.Unmarshal(body, target)
	}
	return nil
}

// Inspect returns the current Docker inspect record for a validated 64-char container ID.
func (c *Client) Inspect(ctx context.Context, id string) (Inspection, error) {
	var i Inspection
	if !ValidID(id) {
		return i, errors.New("invalid full container ID")
	}
	err := c.request(ctx, "GET", "/containers/"+id+"/json", &i)
	if err == nil && (i.ID != id || !strings.HasPrefix(i.Name, "/")) {
		err = errors.New("container identity changed or is incomplete")
	}
	return i, err
}

// AllowedState reports whether action is valid for the container's current state.
func AllowedState(action string, i Inspection) bool {
	switch action {
	case "start":
		return !i.State.Running
	case "stop", "restart":
		return i.State.Running
	case "pause":
		return i.State.Running && !i.State.Paused
	case "unpause":
		return i.State.Running && i.State.Paused
	}
	return false
}

// Perform re-inspects expected before executing an allowlisted lifecycle action.
func (c *Client) Perform(ctx context.Context, action string, expected Inspection) error {
	if !ValidAction(action) || !ValidID(expected.ID) {
		return errors.New("invalid Docker action target")
	}
	current, err := c.Inspect(ctx, expected.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, expected) || !AllowedState(action, current) {
		return errors.New("container identity, state or port mappings changed; refresh before acting")
	}
	path := "/containers/" + current.ID + "/" + action
	if action == "stop" || action == "restart" {
		path += "?t=10"
	}
	return c.request(ctx, "POST", path, nil)
}

// Stats fetches one-shot cgroup memory and CPU usage for a running container.
func (c *Client) Stats(ctx context.Context, id string) (ContainerStats, error) {
	if !ValidID(id) {
		return ContainerStats{}, errors.New("invalid full container ID")
	}
	var raw struct {
		Read        string `json:"read"`
		MemoryStats struct {
			Usage uint64 `json:"usage"`
			Stats struct {
				InactiveFile      uint64 `json:"inactive_file"`
				TotalInactiveFile uint64 `json:"total_inactive_file"`
				Cache             uint64 `json:"cache"`
			} `json:"stats"`
		} `json:"memory_stats"`
		CPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
		} `json:"cpu_stats"`
	}
	if err := c.request(ctx, "GET", "/containers/"+id+"/stats?stream=false&one-shot=true", &raw); err != nil {
		return ContainerStats{}, err
	}
	reclaimable := raw.MemoryStats.Stats.InactiveFile
	if reclaimable == 0 {
		reclaimable = raw.MemoryStats.Stats.TotalInactiveFile
	}
	if reclaimable == 0 {
		reclaimable = raw.MemoryStats.Stats.Cache
	}
	mem := raw.MemoryStats.Usage
	if mem > reclaimable {
		mem -= reclaimable
	} else {
		mem = 0
	}
	readAt, err := time.Parse(time.RFC3339Nano, raw.Read)
	if err != nil {
		readAt = time.Now()
	}
	return ContainerStats{
		MemoryBytes:    mem,
		CPUNanoseconds: raw.CPUStats.CPUUsage.TotalUsage,
		ReadAt:         readAt,
	}, nil
}

// List returns running and stopped containers including configured TCP port mappings.
func (c *Client) List(ctx context.Context) ([]Container, error) {
	var raw []struct {
		ID     string `json:"Id"`
		Names  []string
		Image  string
		State  string
		Labels map[string]string
		Ports  []struct {
			IP          string
			PrivatePort int
			PublicPort  int
			Type        string
		}
	}
	if err := c.request(ctx, "GET", "/containers/json?all=1", &raw); err != nil {
		return nil, err
	}
	if len(raw) > 512 {
		return nil, errors.New("Docker listing exceeds 512-container safety limit")
	}
	result := []Container{}
	for _, r := range raw {
		if !ValidID(r.ID) {
			return nil, errors.New("Docker returned an invalid container ID")
		}
		item := Container{
			ID:             r.ID,
			Image:          r.Image,
			State:          r.State,
			Ports:          []string{},
			ComposeProject: r.Labels["com.docker.compose.project"],
			ComposeService: r.Labels["com.docker.compose.service"],
			WorkingDir:     r.Labels["com.docker.compose.project.working_dir"],
		}
		if len(r.Names) > 0 {
			item.Name = strings.TrimPrefix(r.Names[0], "/")
		}
		for _, p := range r.Ports {
			if p.Type == "tcp" && p.PublicPort > 0 && p.PublicPort < 65536 && p.PrivatePort > 0 && p.PrivatePort < 65536 {
				ip := p.IP
				if ip == "" {
					ip = "0.0.0.0"
				}
				if net.ParseIP(ip) != nil {
					item.Ports = append(item.Ports, fmt.Sprintf("%s -> %d/tcp", net.JoinHostPort(ip, strconv.Itoa(p.PublicPort)), p.PrivatePort))
				}
			}
		}
		if item.State != "running" && item.State != "paused" {
			i, err := c.Inspect(ctx, item.ID)
			if err != nil {
				return nil, err
			}
			item.Ports = i.PortStrings()
		}
		sort.Strings(item.Ports)
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}
