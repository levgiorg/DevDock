# DevDock Linux companion and tray

DevDock on Linux ships two binaries sharing the same core scanner:

- **`devdock` (CLI)**: static `CGO_ENABLED=0` terminal companion with **zero runtime dependencies**, no telemetry, no privileged helper, and no remote Docker context support.
- **`devdock-tray` (Desktop tray)**: StatusNotifierItem (`org.kde.StatusNotifierItem`) tray icon + Gio desktop window mirroring the macOS menu bar flow:
  - Native on KDE Plasma; works on GNOME with the AppIndicator extension, and exits with a clear message if no tray host is running (pass `--window` to open the window standalone).
  - Live current-user TCP listeners, process trees, CPU/RAM 10-minute history charts, host memory bar, Git branches/worktrees, framework detection, and Claude Code / Codex session attribution.
  - Docker container mappings (including stopped containers and Compose groups) via local Unix socket only.
  - Confirmed `Stop`, `Restart`, `Pause`, and `Resume` actions with pre-signal procfs identity re-validation (PID start ticks, UID, executable, working directory, single-port ownership, protected & infrastructure exclusions).
  - Opt-in desktop notifications via `org.freedesktop.Notifications` (disabled by default), user-only XDG autostart (`~/.config/autostart/devdock-tray.desktop`), and safe `~/.local/bin/wtp` symlink install.
  - `devdock-tray` links standard Linux desktop libraries (session D-Bus, Wayland/X11, `libxkbcommon`, OpenGL ES/EGL or Vulkan). Run both binaries as your ordinary user.

```sh
./devdock list
./devdock list --json
./devdock list --docker=false
./devdock --version
./devdock docker stop FULL_64_CHARACTER_CONTAINER_ID
./devdock-tray
./devdock-tray --window
```

CLI native inspection (`devdock list`) remains **read-only**. In `devdock-tray`, native process actions require interactive confirmation and fresh procfs identity checks; shared socket owners, multi-port processes, shells, agent processes, and protected databases are refused. Restrictive procfs permissions, PID/network namespaces, and exited processes can limit visibility.

Docker discovery uses only rootless `/run/user/<uid>/docker.sock`, Docker Desktop's `~/.docker/run/docker.sock`, or `/var/run/docker.sock`. It ignores `DOCKER_HOST`, remote contexts and network proxies. It shows full container IDs, state, image and TCP mappings, including configured stopped-container mappings. Operations are start, stop, restart, pause and unpause. A command asks you to type the full ID; `--yes` is an explicit automation opt-in. Identity, state and bindings are inspected again before the request. Read-only Docker access still gives the process access to a powerful daemon; do not grant Docker-group access solely for this utility.

Docker requests have socket-owner/type checks, endpoint/ID allowlists, deadlines, header/body bounds and no redirects. Very large or slow engines may return a warning instead of a complete listing. Inspect original Docker tools when a result is ambiguous. No root or sudo action is performed.

Build/test with the Go version pinned by `go.mod`:

```sh
cd linux
go test -race ./...
go vet ./...
cd ..
./scripts/build-linux.sh 2.8.0-beta.1 amd64
./scripts/build-linux.sh 2.8.0-beta.1 arm64
```

Release tarballs include the executable, this guide, LICENSE and third-party notices. Extract the archive, verify SHA256SUMS, then run `./devdock --help`; optionally copy it into your user's `~/.local/bin`. No installer script or automatic service is required.
