# Active services, agent activity and host memory

Verified locally on macOS on 2026-11-14, on branch `codex/running-services-history`. These changes are installed locally; they have not been pushed or published as a new release.

## Behavior

- Home and the menu bar count active listening services. Stopped Docker mappings are hidden from Home and the badge. Paused listeners still own their ports and remain visible. The badge disappears when the count is zero.
- The clock-arrow **Stopped services** button shows existing stopped containers and previous native hosts. Native history is display-only, deduplicated, limited to 100 entries and held in memory for the app session. It never retains old PIDs, commands or process-control targets. Hosts must be started again in their terminal; Docker start operations still use the existing confirmed, freshly validated container controls.
- **Sessions**, behind the chat-bubbles button, is separate from the server count. It observes current-user agent processes and rechecks their birth times. Claude runtime metadata or a Codex session file currently open by its live process supplies a session identity; otherwise the entry says **Agent process detected**. Idle service helpers alone do not establish a chat session. No agent termination controls were added.
- The large memory summary always shows macOS **used / total** RAM. Native servers have colored segments and host apps have baseline segments, with an estimated remainder and available memory. Hover exposes measured process footprints while keeping the Mac total visible.
- Shared/compressed memory makes process footprints nonadditive. Segment widths are explicitly labelled estimates and scaled to fit the measured host usage when necessary; the measured hover values are preserved. Shared native processes divide their chart allocation between ports. The raw Docker runtime footprint is retained once. In-VM container accounting is never added to, or subtracted from, host footprints.
- The website demo mirrors the views and hover behavior, uses deterministic sample data and never operates on real processes. Its guide popover now fits both viewport width and height.

## Verification

| Check | Result |
| --- | --- |
| `scripts/verify.sh` | Passed: website unit/resource checks, policy/dependency audit/build, native tests, seven update-configuration tests, ShellCheck, Go race tests/vet, Actionlint, Git-history Gitleaks and whitespace checks |
| Native tests | 98 discovered; 94 executed successfully, including the opt-in read-only live session check; four opt-in destructive integration checks skipped |
| Browser tests | 14 desktop/mobile checks passed, including hover and keyboard focus, stable Mac total, stopped history, start confirmation and read-only Sessions |
| Memory regression cases | Host totals remain bounded; container figures are excluded; duplicate apps and shared native ports are not counted twice; overlapping footprints only change widths; missing host measurements remain unknown |
| Codex regression | A real session descriptor appeared after 77 other open descriptors. Filtering before limiting fixes detection. A fixture with 100 unrelated files and a metadata header larger than 64 KiB passes |
| Live session inspection | Both Claude Code and Codex session identities matched live local metadata/files; process-only detections remain explicitly labelled |
| Local application | Release-mode Apple Silicon build installed at `/Applications/DevDock.app`; strict/deep ad-hoc signature, identity/version, bundled legal notices and matching binary hash verified; no security settings or quarantine attributes changed |
| Actual menu bar UI | Installed segmented host breakdown, app/native footprint labels and constant Mac used/total observed. Stopped test-container exclusion/history was observed during the preceding local update |

Detailed local logs and live evidence remain in ignored `.context/hover-*` files. Public product screenshots use only deterministic fixtures: [empty Home](../images/audited-servers.png), [stopped services](../images/stopped-services.png), [host memory](../images/memory-breakdown.png), and [Sessions](../images/agent-sessions.png).

## Limits

The popover repeatedly closed during native pointer/session-navigation automation. Its installed display was observed, but a complete native hover interaction is **not claimed as verified**. Browser hover/keyboard behavior and native data/layout regressions pass. The four opt-in mutating live integration checks were not rerun for these presentation changes; inspection of existing Docker services was read-only.

Sessions does not enumerate every idle desktop tab: detection depends on process/runtime metadata and open session files. Only the metadata header is parsed, not conversation prompts. Reads are bounded, including a global Codex metadata budget and descriptor-count limit. Session-store format changes may require future adaptation.

The macOS total is authoritative for this display, but sampling and rounding can differ from Activity Monitor. Per-process footprints and chart attribution estimates are not exact physical ownership measurements. Container RAM is a separate VM measurement. These checks do not prove complete security or Apple notarization.
