![DevDock](docs/brand/midnight/github-banner.png)

# DevDock

A native macOS menu bar app for local development ports, processes, Git worktrees, coding-agent sessions and Docker containers, with Linux terminal and desktop tray companions. Maintained by [George Levis](https://github.com/levgiorg).

[![CI](https://github.com/levgiorg/DevDock/actions/workflows/verify.yml/badge.svg)](https://github.com/levgiorg/DevDock/actions/workflows/verify.yml)

[Source and issues](https://github.com/levgiorg/DevDock) · [Security review](docs/audit/REPORT.md) · [Verification](docs/audit/VERIFICATION.md) · [Devlog](DEVLOG.md) · [Brand assets](docs/brand/README.md)

![Native home view with no running services](docs/images/audited-servers.png)

The home view and menu bar count show active services only. With nothing running, the menu bar shows just the icon. Open **Stopped services** (the clock-arrow button) to see existing stopped containers and hosts seen earlier in the current app session. Configured container ports are not active listeners. Native host history is display-only, limited to 100 entries and kept in memory; start those hosts again from their original terminal.

![Stopped services available from history](docs/images/stopped-services.png)

Open **Sessions** (the chat-bubbles button) for read-only Claude Code and Codex activity, even without a listening server. A session identity is shown only when matched to live runtime metadata or an open session file; otherwise the row says **Agent process detected**. Agent activity never changes the server count.

The main memory summary shows **Mac memory used / total**, measured by macOS. Server workload RAM is shown separately. Container RAM uses in-VM accounting and overlaps the Docker runtime’s host memory; it is never added to the host breakdown. Hover native-server and app segments to see measured host footprints. Shared/compressed footprints can overlap, so segment widths are explicitly labelled estimates and normalized to the measured Mac total when necessary.

Open **Mac Stats** at the top of Servers to see whole-Mac CPU and memory, available space on your home volume, internal disk read/write activity, and Wi-Fi/Ethernet traffic. Energy shows battery level, charging state, macOS battery time estimates when available, Low Power Mode, and thermal state. Stats refresh every two seconds while the page is open.

![Mac Stats dashboard](docs/images/mac-stats.png)

- Discover local TCP listeners, PIDs, project folders, Git branches/worktrees and Claude Code session metadata.
- Inspect active ports, resource usage and known local Docker runtime mappings. Configured stopped-container ports are available separately in history.
- Confirm Stop, Restart, Pause and Resume against freshly checked process/container identity. Shared, ambiguous and protected infrastructure is refused.
- Use English throughout the native app, terminal UI, website and documentation. User project names and paths preserve Unicode.
- Keep telemetry disabled, cleanup Off or Ask, notification permission user initiated, and automatic updates off by default.
- Use the coordinated Midnight icon, adaptive menu-bar template and GitHub artwork.

## Build locally

Apple Silicon and macOS 14 or newer are the packaging target. The verified host and platform limitations are listed in the verification report. Swift 6.2+ Command Line Tools and Node 22.18+ are required; the tests use a pinned Swift Testing dependency.

```sh
./DevDock/build-app.sh
open DevDock/.build/DevDock.app
./DevDock/make-dmg.sh
```

With standalone Swift 6.4.2 Command Line Tools, the macOS 27.2 SDK can report a missing `SwiftUIMacros.StateMacro`. On this configuration, building and verifying with `SDKROOT=/Library/Developer/CommandLineTools/SDKs/MacOSX26.5.sdk` in the environment worked with the installed 26.5 SDK.

The disk image is `DevDock/.build/DevDock.dmg`. Local outputs are ad-hoc development artifacts and are not notarized distribution builds. Built apps, DMGs, credentials and test logs are excluded from Git.

For the optional terminal UI:

```sh
swift run --package-path DevDock DevDock --tui
swift run --package-path DevDock DevDock --tui list --json
swift run --package-path DevDock DevDock --tui list --port 3000 --json
```

The app can install the `wtp` terminal alias in `~/.local/bin`, without administrator permission or overwriting another command. It never installs a privileged helper.

## Linux build

The Linux companion supports x86-64 and ARM64:

- **`devdock` CLI**: static, zero-runtime-dependency terminal companion listing current-user TCP listeners, PIDs, executable paths, folders, memory, Git branches/worktrees, and local Docker identification, mappings and confirmed lifecycle actions (CLI native inspection is read-only).
- **`devdock-tray` (Desktop tray)**: StatusNotifierItem tray app for KDE Plasma (native) and GNOME (AppIndicator extension) with live listener & Docker Compose views, 10-minute CPU/memory charts, confirmed process & container controls, read-only Claude Code/Codex session attribution, opt-in `org.freedesktop.Notifications` alerts, XDG autostart, and `wtp` install. See [Linux guide](linux/README.md).

```sh
./scripts/build-linux.sh 2.8.0-beta.1 amd64
./scripts/build-linux.sh 2.8.0-beta.1 arm64
```

Release candidates are prepared as a macOS DMG plus Linux tarballs and `SHA256SUMS`. See [release policy and CI](docs/RELEASING.md). Experimental unnotarized macOS packages are explicitly labeled; do not treat them as notarized distribution builds.

## Website

```sh
npm ci --ignore-scripts
npm run dev
```

Open `http://localhost:3000`. The source repository is public. The website runs locally; no public DevDock domain or deployment is configured. The download buttons open GitHub Releases in source-only previews. To serve a local disk image, place it in `public/DevDock.dmg` before building the site. Set `NEXT_PUBLIC_SITE_URL` before a separately approved deployment. Demo actions are simulated.

## Verify

```sh
./scripts/verify.sh
npm run test:browser
python3 scripts/live-integration.py
```

The live harness requires local Docker Desktop and mutates only its own uniquely labeled disposable fixtures. It never stops arbitrary user containers or processes. Native UI interaction, test evidence and exclusions are documented in [verification](docs/audit/VERIFICATION.md).

## CI

Every push to `main` and pull request runs website/browser/security checks, native macOS tests/build, and native Linux amd64/arm64 tests, race detection, vet, dependency auditing and real disposable Docker lifecycle fixtures. Actions are pinned by commit; PR jobs have read-only permissions and no signing secrets. Release artifacts expire after seven days in Actions; published release assets are separate. Standard hosted runner compute is free for this public repository; larger runners and separate storage usage can be charged.

## Security and release controls

Process actions validate the current user, exact PID birth time, executable, directory and port ownership. Delayed force-quit refreshes those checks. Docker actions use bounded local Unix-socket requests and immutable full container IDs with fresh state/mapping inspection. Remote Docker contexts are unsupported. These safeguards reduce risk; they do not prove complete security.

No website deployment workflow is configured. Publishing, notarization uploads, merges and deployments require separate approval. Release artifacts require Developer ID signing, hardened runtime, signed update metadata and accepted notarization. See [release setup](DevDock/UPDATES.md).

## License

[MIT](LICENSE), including George Levis's DevDock modifications. Required inherited copyright and dependency notices are retained in [LICENSE](LICENSE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md), and packaged with the app.
