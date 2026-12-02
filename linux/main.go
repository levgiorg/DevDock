// DevDock for Linux is a terminal companion. Native process inspection is
// read-only; Docker mutations require a full ID and explicit confirmation.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/levgiorg/DevDock/linux/internal/docker"
	"github.com/levgiorg/DevDock/linux/internal/scan"
)

var version = "development"

type report struct {
	Processes  []scan.Listener    `json:"processes"`
	Containers []docker.Container `json:"containers"`
	Warnings   []string           `json:"warnings"`
}

func run(args []string, in io.Reader, out, errout io.Writer) error {
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		fmt.Fprintf(out, "DevDock %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	}
	if len(args) > 0 && args[0] == "docker" {
		return dockerCommand(args[1:], in, out, errout)
	}
	flags := flag.NewFlagSet("devdock list", flag.ContinueOnError)
	flags.SetOutput(errout)
	asJSON := flags.Bool("json", false, "Print machine-readable JSON")
	withDocker := flags.Bool("docker", true, "Inspect a known local Docker Unix socket")
	if len(args) > 0 && args[0] == "list" {
		args = args[1:]
	}
	flags.Usage = func() {
		fmt.Fprintln(errout, "DevDock Linux terminal companion\nUsage: devdock [list] [--json] [--docker=false]\n       devdock docker <start|stop|restart|pause|unpause> <full-container-id> [--yes]\n       devdock --version\n\nNative process inspection is read-only. No root permission, telemetry or remote Docker contexts.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected argument; use --help")
	}
	if runtime.GOOS != "linux" {
		return errors.New("Linux /proc is required; use the native DevDock app on macOS")
	}
	processes, warnings := scan.ScanProcesses("/proc", uint32(os.Getuid()))
	result := report{Processes: processes, Containers: []docker.Container{}, Warnings: warnings}
	if *withDocker {
		socket := docker.DiscoverSocket()
		if socket != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			client := docker.NewClient(socket)
			defer client.Close()
			containers, err := client.List(ctx)
			if err != nil {
				result.Warnings = append(result.Warnings, "Docker: "+scan.Clean(err.Error()))
			} else {
				result.Containers = containers
			}
		}
	}
	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PORT\tPID\tPROCESS\tMEMORY\tPROJECT / BRANCH")
	for _, p := range result.Processes {
		project := p.Directory
		if p.Branch != "" {
			project += " · " + p.Branch
		}
		fmt.Fprintf(w, "%d\t%d\t%s\t%d MiB\t%s\n", p.Port, p.PID, scan.Clean(p.Name), p.MemoryBytes/(1024*1024), scan.Clean(project))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(result.Processes) == 0 {
		fmt.Fprintln(out, "No readable current-user TCP listeners.")
	}
	for _, c := range result.Containers {
		fmt.Fprintf(out, "Docker %s  %s  %s  %s\n", scan.Clean(c.Name), c.ID, scan.Clean(c.State), scan.Clean(strings.Join(c.Ports, ", ")))
	}
	for _, warning := range result.Warnings {
		fmt.Fprintln(errout, "Warning:", scan.Clean(warning))
	}
	return nil
}

func dockerCommand(args []string, in io.Reader, out, _ io.Writer) error {
	if len(args) < 2 {
		return errors.New("usage: devdock docker <start|stop|restart|pause|unpause> <full-container-id> [--yes]")
	}
	action, id := args[0], args[1]
	if !docker.ValidAction(action) || !docker.ValidID(id) {
		return errors.New("use a supported action and an exact 64-character lowercase container ID")
	}
	for _, arg := range args[2:] {
		if arg != "--yes" {
			return errors.New("unexpected argument")
		}
	}
	yes := len(args) > 2
	socket := docker.DiscoverSocket()
	if socket == "" {
		return errors.New("no trusted local Docker Unix socket found")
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
	fmt.Fprintf(out, "%s container %s (%s), ports %s\n", action, scan.Clean(expected.Name), id, scan.Clean(strings.Join(expected.PortStrings(), ", ")))
	if !yes {
		fmt.Fprintln(out, "Type the complete container ID to confirm:")
		line, err := bufio.NewReader(io.LimitReader(in, 256)).ReadString('\n')
		if err != nil {
			return errors.New("confirmation requires the full ID followed by Enter")
		}
		if strings.TrimSpace(line) != id {
			return errors.New("cancelled; container identity was not confirmed")
		}
	}
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := client.Perform(ctx, action, expected); err != nil {
		return err
	}
	fmt.Fprintln(out, "Docker action accepted. Run devdock list to refresh state.")
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "devdock:", scan.Clean(err.Error()))
		os.Exit(1)
	}
}
