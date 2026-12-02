# DevDock

> Every dev server on your Mac, in the menu bar. DevDock is a free, open-source macOS menu bar app that shows what’s running on localhost: each dev server’s port, project, git branch, uptime, memory and CPU, and the Claude Code, Codex, Conductor or Pane session that started it. Stop the ones you forgot about in one click.

- Website and interactive demo: local preview at http://localhost:3000
- Local package: `DevDock/.build/DevDock.dmg` after running the build scripts
- Source code (MIT): https://github.com/levgiorg/DevDock
- Guides: http://localhost:3000/guides
- Price: free. No account.
- Maintained by George Levis (https://github.com/levgiorg)

## What it does

- **Every active dev server at a glance.** Port, project name, git branch, uptime and memory for each local server, with stable port colors and a segmented host memory bar. Hover a native-server or app segment for its measured footprint; the Mac total stays visible. Segment widths are labelled estimates and normalized when shared/compressed process footprints overlap. The large memory summary shows Mac used / total RAM; server workload RAM is separate. Container cgroup memory and Docker’s host footprint use different accounting and must not be added together. Sort the list by usage, recency, name or port. The menu bar counts active services only, including paused listeners that still own their ports; when none are running, it shows just the icon and the home view is empty. The clock-arrow **Stopped services** button opens stopped containers and previous native hosts. Native history contains only display metadata, stays in memory for the current app session and is limited to 100 entries; restart those hosts from your terminal. Existing stopped containers remain discoverable through Docker and can be started after confirmation.
- **Standalone Sessions view.** The chat-bubbles button opens read-only live Claude Code and Codex activity, even when no server is listening. Current-user process birth times are checked. Claude runtime PID/session metadata and Codex files currently open by a live agent identify sessions where available; otherwise entries explicitly say “Agent process detected.” Idle desktop/MCP service helpers are not treated as chat sessions. This view does not change the server count, parse prompts, or stop agents. Detection depends on local runtime metadata/file availability and does not enumerate every idle desktop tab.
- **Knows which agent started it.** Servers launched by Claude Code, Codex, Conductor or [Pane](https://runpane.com) link back to the session that started them, so you can resume the conversation (`claude --resume`, `codex resume`), find the Conductor workspace, or open the Pane terminal that started the server.
- **Leak detection.** When a server passes 2 GB of memory or grows more than 500 MB in ten minutes, its memory reading and the menu bar icon turn amber and you get one notification with Details, Stop and Snooze. Thresholds are adjustable.
- **Mac Stats.** Open Mac Stats at the top of Servers for CPU across all cores, used and total memory, free space on the home volume, internal drive I/O, and Wi-Fi/Ethernet transfer rates. Energy shows battery charge and source, time estimates when macOS reports them, Low Power Mode, and thermal state. The tab samples locally every two seconds while open and keeps up to two minutes of recent trends in memory.
- **Resource charts.** Ten minutes of memory and CPU history per server, summed across its own process tree.
- **Clean up.** Preselects servers from deleted git worktrees or idle for hours, then stops the freshly verified listening process in bulk. Postgres, Redis, MongoDB and MySQL are protected by default. Cleanup can be Off or Ask; leaking servers are never stopped automatically.
- **Stop and restart.** Stop sends SIGTERM to the verified listening process, then SIGKILL after a short delay. Restart reruns the original command in the same folder.
- **Pause and resume.** Pause freezes the verified listening process with SIGSTOP: it keeps its port and memory but uses no CPU, and requests wait until you resume it with SIGCONT. Pause multiple picks several at once, leaving out protected databases. Clean up doesn’t suggest or automatically stop paused servers. If you started the server itself in a terminal, without a launcher like `npm run dev`, the shell reports it as suspended; after resuming, run `fg` there to get Ctrl-C back.
- **Containers.** Ports published by Docker Desktop, OrbStack, Colima and Rancher Desktop containers are grouped below native servers, one group per compose project, with the runtime, the compose folder’s git branch and the group’s total memory. Each row shows the service with its icon, the image, and the container’s memory and CPU. Stop, Restart and Pause act on the container through the runtime’s Docker Engine socket (like `docker stop`), never on the runtime itself, and Stop all stops a whole group. Clean up only lists a container when it leaks, and database images are protected. Turn it off in Settings → Integrations.
- **Pull requests (optional).** Show a branch’s pull request through the GitHub CLI you’re already signed in to.
- **Terminal UI.** `wtp` shows the same servers, details and Clean up in your terminal. `wtp list --json` prints them as JSON for scripts and coding agents.
- **Global shortcut.** ⌥⌘P opens the popover.
The app, terminal and website use English. User-supplied project names, paths and branches retain their original Unicode text.
- **Native.** Written in Swift. No Electron, no Dock icon. Light and dark mode.

## Install

1. Browse [DevDock releases](/download) or build locally with `./DevDock/build-app.sh` and `./DevDock/make-dmg.sh`, then open `DevDock/.build/DevDock.dmg`.
2. Drag DevDock onto the Applications shortcut, then open it from Applications.
3. Start a dev server, then click the DevDock mark in the menu bar or press ⌥⌘P.

The prebuilt download is for Apple Silicon Macs running macOS 14 Sonoma or later. Automatic update checks and downloads default to off. To build from source you need Swift 6.2 or later: `cd DevDock && swift build`.

## The wtp command

Onboarding offers to install `wtp`, or click Install… in Settings → General → Terminal. It links `~/.local/bin/wtp` to the app.

```
wtp               Browse, open and stop servers
wtp list          Print servers and exit
wtp list --json   Print servers as JSON
wtp list --port N Show one port in the configured scan range (works with --json)
wtp --version     Print the version
```

`wtp list --json` prints an array of servers. Each has `port`, `url`, `pid` (for container rows, a `container` object with `id`, `name`, `image`, `runtime`, `composeProject` and `composeService` instead), `name`, `branch`, `framework`, `folder`, `command`, `startedAt`, `memoryBytes`, `cpuPercent`, `status` (`running`, `attention`, `idle` or `paused`), `protected`, `processes` and, when an agent started it, `session` (`kind`, `id`, `title`).

## How it works

DevDock reads listening TCP sockets with `lsof`, then inspects each server’s process tree through `libproc` and `sysctl`: memory footprint, CPU time, working directory, arguments and environment. From the working directory it finds the project manifest (package.json, pyproject.toml, Cargo.toml, go.mod, Gemfile), framework and git branch. Session links come from environment variables that Claude Code, Conductor and Pane pass to the commands they run, and from Codex’s session files. It rescans every 2 seconds. In monorepos, sibling servers stay separate from their shared task runner. When one process serves several ports, each row shows its server’s usage; totals count each process once, and the memory bar divides shared usage between those ports. Process actions refuse multi-port or ambiguous listeners; manage those in their original terminal.

By default it watches ports 1–65535 and processes that look like dev servers: node, bun, deno, python, uvicorn, gunicorn, ruby, rails, puma, php, java, go, cargo, dotnet, elixir, nginx, postgres, redis, mongod, mysql and more. Both are configurable in Settings → Ports & processes. With the default process list, executables inside recognized projects are also detected even when their process name is application-specific. Custom process lists remain explicit filters. Standard Homebrew and python.org framework interpreters are supported, including their Python.app wrapper; backends embedded in desktop apps remain excluded. Ports held by a container runtime’s helper are the exception: they’re shown as container rows, matched to their container through the runtime’s Docker Engine socket.

Frameworks it recognizes include Next.js, Nuxt, Remix, Astro, SvelteKit, Vite, Expo, Angular, Create React App, Hono, Express, Storybook, Django, FastAPI, Flask, Rails, Rust and Go.

## Privacy

Telemetry is disabled in this build. The website has no analytics or automatic GitHub star request. Docker discovery uses only known local Unix sockets. GitHub pull request lookups require opt-in. Automatic update checks and downloads default to off. External links open when you select them.

## FAQ

### Is DevDock free?

Yes. It’s free and open source under the MIT license, with no account and no paid tier. There’s an optional tip jar. Once a month the app asks for a tip or a share. It stops after you tip, or you can turn it off in Settings → About.

### Does it work on Intel Macs or older macOS?

The prebuilt download is for Apple Silicon Macs on macOS 14 Sonoma or later. You can build it from source with Swift 6.2 or later.

### How is it different from `lsof` or `npx kill-port`?

Those answer one question about one port. DevDock keeps every dev server in view all the time, names them by project and branch, shows memory and CPU for the verified listening process, warns you about leaks, links servers to the agent session that started them, and stops the whole tree, not just one PID.

### Will it stop my database?

Not unless you choose to. Postgres, Redis, MongoDB and MySQL are protected from Clean up by default, and you can edit the protected list.

### Can a coding agent use it?

Yes. `wtp list --json` gives agents a machine-readable list of every server, its port, folder, branch, status and the session that started it, so an agent can reuse a running server instead of starting a duplicate on the next port.

### Does it show Docker containers?

Yes, for Docker Desktop, OrbStack, Colima and Rancher Desktop. Each active published container port gets its own home row; configured stopped ports are available through Stopped services. Each active row with the container’s name, memory and CPU, and the git branch of the folder `docker compose` ran in. Stopping it stops that container, not the runtime. Clean up only suggests a container when it leaks, because its traffic can stay inside the compose network where the Mac can’t see it. Database images such as Postgres, Redis, MySQL, MariaDB and MongoDB are protected. `wtp list --json` gives container rows a `container` object instead of a `pid`, so scripts can’t signal the runtime by mistake.

### Where is the menu bar icon?

It’s a small 5×5 dot grid showing a colon. If the menu bar is full, macOS hides icons that don’t fit: click » at its edge on macOS 27, or check System Settings → Menu Bar. Opening DevDock again from Finder or Spotlight shows the popover.
