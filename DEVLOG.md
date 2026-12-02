# DevDock devlog

## 2026-12-02 · Mac Stats

- Added a Mac Stats button at the top of Servers. The dashboard shows CPU across all cores, used and total memory, free space on the home volume, internal disk read/write activity, and Wi-Fi/Ethernet send/receive rates.
- Energy shows battery level, power source, system battery time estimates when available, Low Power Mode, and thermal state. Disk I/O uses internal block storage counters. Network rates exclude loopback and VPN tunnel interfaces. [Apple power-source fields](https://developer.apple.com/documentation/iokit/1523867-iopsgetpowersourcedescription) · [Apple block storage statistics](https://developer.apple.com/documentation/iokit/kioblockstoragedriverstatisticskey)
- Sampling runs off the main thread every two seconds while the dashboard is open. It retains up to two minutes of recent trends in memory and discards invalid rate intervals after resets, missing samples, or long gaps.
- Mirrored the dashboard in the website demo with deterministic sample readings and refreshed the affected screenshots. The full verification suite passed, including live battery, CPU, memory, disk, and network reads on this MacBook. All 20 desktop and mobile browser checks passed.

## 2026-12-01 · Performance and reliability review

### macOS

- Added `wtp list --port N`, including the `ls` alias, JSON output, and a specific empty result for a port with no matching service. Invalid ports and unknown list flags return usage error 64. Existing unfiltered JSON output retains its array format.
- Shared the process table across listener discovery, session discovery and app memory accounting during each full refresh. One-shot CLI listings skip the independent host memory and sessions panel scans while retaining each listener’s resource usage and agent attribution.
- Reused the host memory breakdown for both the chart and its hover text. Container port reconciliation now uses a set of listening ports and avoids rebuilding the container index. Known listener types skip the fallback project-executable probe.
- Measured the original and updated debug executables on the same Mac, alternating their order and discarding one warm-up per executable. Across eight measured runs each, median `wtp list --json` wall time fell from 331 ms to 215 ms (35%). Runtime availability and the local workload affect this number.
- Fixed a packaged-app crash in the terminal Help screen and the `wtp language` command. The crash report pointed to opening the app’s own preferences domain as an optional suite and force-unwrapping it. Packaged invocations now use standard app preferences. The macOS CI job exercises the packaged language command.

### Linux

- A notification’s Stop action matches both the original identity and port against the active snapshot. A replacement listener on that port receives no stop prompt. D-Bus navigation and notification prompts now update widgets on the window’s rendering loop.
- Confirmation dialogs disable underlying page interactions. Closing a standalone window exits the tray process when there is no tray host. New action feedback clears the previous banner.
- Container metrics reuse history between polling intervals and discard cache entries for stopped or removed containers after a successful listing.

### Website

- Download buttons, guides, Markdown and structured metadata use a common download destination. Source-only builds open GitHub Releases. Bundled builds serve the local disk image. The legacy ZIP link follows the same selection.
- The demo terminal supports port lookup and reads the version from the app build metadata. Section links work in the stacked mobile layout. Escape closes the guide demo and returns keyboard focus to its trigger.
- Desktop scene loading prioritizes the current and adjacent sections. Measured in fresh Chromium sessions at 1280 × 800, the first landing view loaded 5 scene and wallpaper images totaling 1,234,903 bytes, down from 14 totaling 3,349,383 bytes (63% less). Guides loaded zero of those assets, down from 498,059 bytes. These figures cover image payloads only.

### Verification

- Built and launched the Apple Silicon release-mode application, exercised Servers → Keys → Servers → Quit in a pseudo-terminal, and verified its ad-hoc signature with `codesign --verify --deep --strict`. Visually inspected rendered SwiftUI screens including Servers, detail, Settings and onboarding. The host’s default standalone macOS 27.2 SDK lacked the SwiftUI State macro plugin. The installed 26.5 SDK built and tested the project successfully.
- Ran `scripts/verify.sh`, including the production website build, dependency audit, native tests, Go race tests and vet, update-configuration tests, ShellCheck, Actionlint, Git-history secret scan and whitespace checks. All passed. The native suite discovered 99 tests. The five opt-in cases also passed in separate runs, including read-only session discovery and four live fixture tests covering native controls, restart arguments, Git/session attribution and Docker lifecycle isolation.
- All 18 desktop and mobile Chromium cases passed, including demo stop/start, stopped history, memory inspection, sessions, keyboard dismissal, terminal lookup and download routing. Checked both download configurations and exercised valid and invalid port lookups in the packaged macOS executable.
- Built and ran the Linux ARM64 CLI and tray version command on Debian. Ran Go race tests and vet there. Rendered and visually inspected the tray’s five sample screens with Mesa software rendering.
- Local logs, timings and screenshots are in the ignored `.context/` directory. Direct macOS menu-bar clicking remained unavailable because the automation tool did not list DevDock as approved. A live Linux desktop notification round-trip and distribution signing/notarization remain unverified.
