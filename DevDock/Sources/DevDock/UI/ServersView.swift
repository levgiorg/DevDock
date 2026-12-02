import SwiftUI

struct ServersView: View {
    @ObservedObject var monitor: ServerMonitor
    let openServer: (Server) -> Void
    let openSettings: () -> Void

    private let maxVisibleRows = 7
    /// Hold row order under the pointer so actions never jump between services.
    @State private var hoveredRow: Int?
    /// Clean up and Pause multiple are modes of this page: checkboxes slide in
    /// and the footer turns into Cancel / Stop or Pause.
    private enum SelectionMode { case cleanUp, pause }
    @State private var mode: SelectionMode?
    private var isCleaning: Bool { mode == .cleanUp }
    @AppStorage(Preferences.serverSort) private var sort = ServerSort.port
    /// Rows hold still under the pointer, so a re-sort can't move Stop onto another server.
    @State private var heldOrder: [Int]?
    @State private var selection: Set<Int> = []
    @State private var selectionIdentities: [Int: String] = [:]
    private enum Page { case home, history, sessions, stats }
    @State private var page: Page = .home
    @State private var memoryFocus: String?

    init(monitor: ServerMonitor, startCleaning: Bool = false, showingHistory: Bool = false, showingSessions: Bool = false, openServer: @escaping (Server) -> Void, openSettings: @escaping () -> Void) {
        self.monitor = monitor
        self.openServer = openServer
        self.openSettings = openSettings
        _page = State(initialValue: showingSessions ? .sessions : showingHistory ? .history : .home)
        _mode = State(initialValue: startCleaning ? .cleanUp : nil)
        let selected = startCleaning ? Self.suggestedSelection(monitor) : []
        _selection = State(initialValue: selected)
        _selectionIdentities = State(initialValue: Dictionary(uniqueKeysWithValues: monitor.servers.filter { selected.contains($0.port) }.map { ($0.port, $0.identityKey) }))
    }

    var body: some View {
        Group {
            switch page {
            case .home: homePage
            case .history: historyPage
            case .sessions: sessionsPage
            case .stats: MacStatsView { page = .home }
            }
        }
        .onChange(of: hoveredRow != nil) { _, holding in
            heldOrder = holding ? visibleServers.map(\.port) : nil
        }
    }

    private var homePage: some View {
        VStack(spacing: 0) {
            if monitor.runningServers.isEmpty && mode == nil {
                serversHeader.padding(Theme.inset)
            } else {
                summary
            }
            if visibleServers.isEmpty {
                SectionDivider()
            } else {
                SortDivider(sort: $sort)
            }
            if visibleServers.isEmpty {
                emptyState
            } else if rowsHeight > maxRowsHeight {
                ScrollView { rows }.frame(height: maxRowsHeight)
            } else {
                rows
            }
            SectionDivider()
            footer
        }
    }

    private var maxRowsHeight: CGFloat { CGFloat(maxVisibleRows) * 52 + 12 }
    private var rowsHeight: CGFloat {
        CGFloat(visibleServers.count) * 52 + CGFloat(sections.filter { $0.title != nil }.count) * ServerSectionHeader.height + 12
    }

    /// Protected processes (databases) can't be stopped from Clean up or paused
    /// in bulk, so hide them there.
    private var sections: [ServerSection] {
        let servers: [Server]
        switch mode {
        case .cleanUp: servers = monitor.runningServers.filter { !$0.isProtected }
        case .pause: servers = pausableServers
        case nil: servers = monitor.runningServers
        }
        guard let heldOrder else { return ServerSection.arrange(sort.sorted(servers), sort: sort) }
        let held = servers.sorted { (heldOrder.firstIndex(of: $0.port) ?? .max) < (heldOrder.firstIndex(of: $1.port) ?? .max) }
        return ServerSection.arrange(held, sort: nil)
    }

    private var visibleServers: [Server] { sections.flatMap(\.servers) }

    private var pausableServers: [Server] {
        monitor.runningServers.filter { !$0.isProtected && !$0.isPaused }
    }

    private var selectedServers: [Server] {
        visibleServers.filter { selection.contains($0.port) && selectionIdentities[$0.port] == $0.identityKey }
    }

    // MARK: - Summary

    private var summary: some View {
        VStack(alignment: .leading, spacing: 10) {
            serversHeader
            if mode == nil {
                let breakdown = HostMemoryBreakdown(servers: monitor.runningServers, system: monitor.systemMemory, apps: monitor.otherApps)
                Text("Mac memory used").font(Theme.caption).foregroundStyle(Theme.text2)
                HStack(alignment: .lastTextBaseline, spacing: 5) {
                    if let system = monitor.systemMemory {
                        Text(Format.total(system.used).number).font(Theme.display).foregroundStyle(Theme.text1)
                        Text("\(Format.total(system.used).unit) / \(Format.total(system.total).number) \(Format.total(system.total).unit)")
                            .font(Theme.mono).foregroundStyle(Theme.text3)
                    } else {
                        Text("Measuring…").font(Theme.body).foregroundStyle(Theme.text3)
                    }
                    Spacer(minLength: 0)
                }
                HostMemoryBar(monitor: monitor, breakdown: breakdown, focus: $memoryFocus, highlightedPort: hoveredRow)
                    .frame(height: 16)
                memoryHoverDetail(breakdown)
                HStack {
                    Text("Servers \(Format.bytesString(monitor.totalMemory))")
                        .font(Theme.caption).foregroundStyle(Theme.text2)
                    Spacer(minLength: 0)
                    CPUToggle(monitor: monitor)
                }
                if monitor.runningServers.contains(where: { $0.container != nil }) {
                    Text("Container RAM is measured inside the VM. Docker’s host memory is already part of Mac usage.")
                        .font(Theme.caption).foregroundStyle(Theme.text3).fixedSize(horizontal: false, vertical: true)
                }
            } else {
                Text(Format.bytesString(ServerResources(selectedServers).memory)).font(Theme.display).foregroundStyle(Theme.text1)
                Text(mode == .pause ? "Pick servers to pause" : "Pick servers to stop")
                    .font(Theme.body).foregroundStyle(Theme.text2)
            }
        }
        .padding(EdgeInsets(top: 12, leading: Theme.inset, bottom: 16, trailing: Theme.inset))
    }

    private func memoryHoverDetail(_ breakdown: HostMemoryBreakdown) -> some View {
        let segment = breakdown.segments.first { $0.id == memoryFocus }
        return HStack(spacing: 6) {
            if let path = segment?.app?.bundlePath {
                Image(nsImage: AppIcons.icon(for: path)).resizable().frame(width: 14, height: 14)
            } else if let kind = segment?.app?.agent {
                AgentGlyph(kind: kind, size: 12)
            }
            Text(segment?.name ?? "Host breakdown (estimated)")
                .font(Theme.caption).foregroundStyle(Theme.text2).lineLimit(1)
            Spacer(minLength: 4)
            Text(segment.map { item in
                let value = item.measuredBytes ?? item.chartByteCount
                let suffix: String
                switch item.kind {
                case .native, .app: suffix = " footprint"
                case .other: suffix = " estimated"
                case .available: suffix = " available"
                }
                return Format.bytesString(value) + suffix
            } ?? "Hover to inspect")
            .font(Theme.monoCaption).foregroundStyle(Theme.text3).lineLimit(1)
        }.frame(height: 18)
    }

    private var rows: some View {
        VStack(spacing: 0) {
            ForEach(sections) { section in
                if section.title != nil {
                    ServerSectionHeader(section: section, canStop: mode == nil) {
                        Usage.record(.stop)
                        monitor.stop(section.servers)
                    }
                }
                ForEach(section.servers) { server in
                    ServerRow(server: server, monitor: monitor,
                              selecting: mode != nil ? RowSelection(isSelected: selection.contains(server.port),
                                                                    reason: isCleaning ? monitor.cleanUpReason(for: server) : nil) : nil,
                              onHover: { hovering in
                                  if hovering { hoveredRow = server.port } else if hoveredRow == server.port { hoveredRow = nil }
                              },
                              open: { mode != nil ? toggle(server.port) : openServer(server) })
                }
            }
        }
        .padding(6)
    }

    private var emptyState: some View {
        VStack(spacing: 12) {
            DotGridView(glyph: .idle, size: 48)
            Text(monitor.hasScanned ? L10n.text("Nothing running") : L10n.text("Scanning…"))
                .font(Theme.body)
                .foregroundStyle(Theme.text2)
            Text(mode == nil ? "Stopped services are in history." : "No eligible servers.")
                .font(Theme.caption)
                .foregroundStyle(Theme.text3)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 28)
    }

    private var historyPage: some View {
        VStack(spacing: 0) {
            PageHeader(title: "Stopped services", back: { page = .home })
                .padding(Theme.inset)
            SectionDivider()
            if monitor.stoppedServiceCount == 0 {
                VStack(spacing: 12) {
                    Image(systemName: "clock.arrow.circlepath").font(.system(size: 28)).foregroundStyle(Theme.text3)
                    Text("No stopped services").font(Theme.body).foregroundStyle(Theme.text2)
                }.frame(maxWidth: .infinity).padding(.vertical, 32)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        if !monitor.stoppedContainers.isEmpty {
                            historyHeading("Containers", caption: "Configured ports · not listening")
                            ForEach(ServerSection.arrange(sort.sorted(monitor.stoppedContainers), sort: sort)) { section in
                                if section.title != nil {
                                    ServerSectionHeader(section: section, canStop: false, stop: {})
                                }
                                ForEach(section.servers) { server in
                                    ServerRow(server: server, monitor: monitor, open: { openServer(server) })
                                }
                            }
                        }
                        if !monitor.recentHosts.isEmpty {
                            historyHeading("Previous hosts", caption: "Seen this app session · start again from your terminal")
                            ForEach(monitor.recentHosts) { host in
                                HStack(spacing: 12) {
                                    Text(":\(host.port)").font(Theme.monoMedium).foregroundStyle(Theme.text3).frame(width: 58, alignment: .leading)
                                    VStack(alignment: .leading, spacing: 3) {
                                        Text(host.name).font(Theme.bodyMedium).foregroundStyle(Theme.text1)
                                        Text("Stopped · \(host.context)").font(Theme.caption).foregroundStyle(Theme.text3)
                                    }.lineLimit(1).frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                                }.padding(.horizontal, 6).frame(height: 52)
                            }
                        }
                    }.padding(6)
                }.frame(maxHeight: maxRowsHeight)
            }
            SectionDivider()
            HStack {
                Image(systemName: "clock.arrow.circlepath").foregroundStyle(Theme.text3)
                Text("Stopped items do not count as running.").font(Theme.caption).foregroundStyle(Theme.text3)
                Spacer(minLength: 0)
            }.padding(Theme.inset)
        }
    }

    private var sessionsPage: some View {
        VStack(spacing: 0) {
            PageHeader(title: "Sessions", back: { page = .home }).padding(Theme.inset)
            SectionDivider()
            if monitor.activeSessions.isEmpty {
                VStack(spacing: 12) {
                    Image(systemName: "bubble.left.and.bubble.right").font(.system(size: 26)).foregroundStyle(Theme.text3)
                    Text("No sessions detected").font(Theme.body).foregroundStyle(Theme.text2)
                    Text("Enable Claude Code and Codex in Integrations.")
                        .font(Theme.caption).foregroundStyle(Theme.text3)
                }.frame(maxWidth: .infinity).padding(.vertical, 28)
            } else {
                ScrollView {
                    VStack(spacing: 0) {
                        ForEach(monitor.activeSessions) { session in
                            HStack(spacing: 10) {
                                AgentGlyph(kind: session.kind, size: 18)
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(session.kind.rawValue).font(Theme.bodyMedium).foregroundStyle(Theme.text1)
                                    Text([session.directory.map { ($0 as NSString).lastPathComponent }, session.evidence].compactMap { $0 }.joined(separator: " · "))
                                        .font(Theme.caption).foregroundStyle(Theme.text2)
                                    Text(session.sessionID.map { "Session \($0.prefix(8)) · PID \(session.pid)" } ?? "PID \(session.pid)")
                                        .font(Theme.monoCaption).foregroundStyle(Theme.text3)
                                }.lineLimit(1).frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                            }.padding(.horizontal, 10).padding(.vertical, 10)
                        }
                    }.padding(6)
                }.frame(maxHeight: maxRowsHeight)
            }
            SectionDivider()
            Text("Read-only agent activity · separate from the server count")
                .font(Theme.caption).foregroundStyle(Theme.text3).padding(Theme.inset)
        }
    }

    private var sessionsButton: some View {
        Button { page = .sessions } label: {
            HStack(spacing: 6) {
                Image(systemName: "bubble.left.and.bubble.right").font(.system(size: 14))
                if monitor.runningServers.isEmpty {
                    Text("Sessions").font(Theme.bodyMedium)
                }
            }.foregroundStyle(Theme.text2).frame(minWidth: 26, minHeight: 26).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Show sessions")
        .help("Claude Code and Codex activity")
    }

    private func historyHeading(_ title: String, caption: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(Theme.bodyMedium).foregroundStyle(Theme.text2)
            Text(caption).font(Theme.caption).foregroundStyle(Theme.text3).lineLimit(2)
        }.padding(.horizontal, 6).padding(.vertical, 10)
    }

    private var historyButton: some View {
        Button {
            hoveredRow = nil
            heldOrder = nil
            page = .history
        } label: {
            HStack(spacing: 7) {
                Image(systemName: "clock.arrow.circlepath").font(.system(size: 14, weight: .medium))
                if monitor.runningServers.isEmpty {
                    Text("Stopped services").font(Theme.bodyMedium)
                    if monitor.stoppedServiceCount > 0 {
                        Text(String(monitor.stoppedServiceCount)).font(Theme.monoCaption).foregroundStyle(Theme.text3)
                    }
                }
            }.foregroundStyle(Theme.text2).frame(minWidth: 26, minHeight: 26)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Show stopped services")
        .help("Show stopped containers and previously seen hosts")
    }

    private var serversHeader: some View {
        PageHeader(title: mode == .cleanUp ? "Clean up" : mode == .pause ? "Pause multiple" : "Servers")
            .overlay(alignment: .trailing) {
                if mode == nil { statsButton }
            }
    }

    private var statsButton: some View {
        Button {
            hoveredRow = nil
            heldOrder = nil
            page = .stats
        } label: {
            HStack(spacing: 5) {
                Image(systemName: "waveform.path").font(.system(size: 14, weight: .medium))
                Text("Mac Stats").font(Theme.bodyMedium)
            }
            .foregroundStyle(Theme.text2)
            .frame(minHeight: 26)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Monitor this Mac")
    }

    // MARK: - Footer

    @ViewBuilder private var footer: some View {
        if let mode {
            HStack(spacing: 8) {
                Button(L10n.text("Cancel")) { setMode(nil) }
                    .buttonStyle(PillButtonStyle())
                    .keyboardShortcut(.cancelAction)
                Button {
                    switch mode {
                    case .cleanUp:
                        Usage.record(.cleanUp)
                        for server in selectedServers { monitor.stop(server) }
                    case .pause:
                        Usage.record(.pause)
                        monitor.pause(selectedServers)
                    }
                    setMode(nil)
                } label: {
                    Text(selectionActionLabel(mode)).frame(maxWidth: .infinity)
                }
                .buttonStyle(PillButtonStyle(kind: mode == .cleanUp ? .destructive : .primary))
                .disabled(selectedServers.isEmpty)
                .opacity(selectedServers.isEmpty ? 0.5 : 1)
            }
            .padding(12)
            .transition(.opacity)
        } else {
            HStack(spacing: 8) {
                if !monitor.runningServers.isEmpty {
                    Button { setMode(.cleanUp) } label: {
                        HStack(spacing: 7) {
                            Image(systemName: "paintbrush")
                                .font(.system(size: 11, weight: .medium))
                            Text(L10n.text("Clean up"))
                            let count = monitor.suggestedCleanUpCount
                            if count > 0 {
                                Text(String(count)).font(Theme.monoCaption).foregroundStyle(Theme.text2)
                            }
                        }
                    }
                    .buttonStyle(PillButtonStyle())
                    .disabled(monitor.runningServers.isEmpty)

                    Button { setMode(.pause) } label: {
                        HStack(spacing: 7) {
                            Image(systemName: "pause.fill")
                                .font(.system(size: 11, weight: .medium))
                            Text(L10n.text("Pause multiple"))
                        }
                    }
                    .buttonStyle(PillButtonStyle())
                    .disabled(pausableServers.isEmpty)
                    .opacity(pausableServers.isEmpty ? 0.5 : 1)
                }

                sessionsButton

                Spacer(minLength: 0)

                historyButton

                Button(action: openSettings) {
                    Image(systemName: "gearshape")
                        .font(.system(size: 14))
                        .foregroundStyle(Theme.text2)
                        .frame(width: 26, height: 26)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .keyboardShortcut(",", modifiers: .command)
                .help(L10n.text("Settings"))
            }
            .padding(12)
            .transition(.opacity)
        }
    }

    // MARK: - Selection modes

    private func setMode(_ next: SelectionMode?) {
        withAnimation(.snappy(duration: 0.25)) {
            selection = next == .cleanUp ? Self.suggestedSelection(monitor) : []
            selectionIdentities = Dictionary(uniqueKeysWithValues: monitor.servers.filter { selection.contains($0.port) }.map { ($0.port, $0.identityKey) })
            mode = next
        }
    }

    private func selectionActionLabel(_ mode: SelectionMode) -> String {
        let count = selectedServers.count
        let noun = L10n.counted("server", "servers", count: count)
        switch mode {
        case .cleanUp:
            return count == 0 ? L10n.text("Stop servers") : L10n.format("Stop %d %@ · free %@", count, noun, Format.bytesString(ServerResources(selectedServers).memory))
        case .pause:
            return count == 0 ? L10n.text("Pause servers") : L10n.format("Pause %d %@", count, noun)
        }
    }

    private func toggle(_ port: Int) {
        withAnimation(.snappy(duration: 0.15)) {
            if selection.contains(port) { selection.remove(port); selectionIdentities[port] = nil }
            else if let server = monitor.server(port: port) { selection.insert(port); selectionIdentities[port] = server.identityKey }
        }
    }

    /// Everything Clean up suggests, except leaking servers, which are usually still in use.
    private static func suggestedSelection(_ monitor: ServerMonitor) -> Set<Int> {
        Set(monitor.cleanUpCandidates.compactMap { candidate in
            if case .leaking = candidate.reason { return nil }
            return candidate.server.port
        })
    }
}

/// One CPU reading at a time; click to switch between servers and the whole Mac.
private struct CPUToggle: View {
    @ObservedObject var monitor: ServerMonitor
    @AppStorage("servers.cpuShowsAll") private var showsAll = false

    var body: some View {
        Button {
            showsAll.toggle()
        } label: {
            HStack(spacing: 6) {
                Text(showsAll ? L10n.text("CPU (all)") : L10n.text("CPU (servers)")).font(Theme.body).foregroundStyle(Theme.text3)
                Text(Format.percent(showsAll ? (monitor.systemCPU ?? 0) : monitor.serversShareOfCPU))
                    .font(Theme.mono)
                    .foregroundStyle(Theme.text2)
                    .contentTransition(.numericText())
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(showsAll ? L10n.text("Whole Mac. Click for servers only.") : L10n.text("Dev servers, as a share of the whole Mac. Click for all."))
    }
}

/// The line above the rows, with the sort menu set into it in small text.
private struct SortDivider: View {
    @Binding var sort: ServerSort
    private let gap: CGFloat = 6

    var body: some View {
        HStack(spacing: gap) {
            SectionDivider()
            Menu {
                Picker(selection: $sort) {
                    ForEach(ServerSort.allCases) { option in
                        Text(option.label).tag(option)
                    }
                } label: {
                    EmptyView()
                }
                .pickerStyle(.inline)
                .labelsHidden()
            } label: {
                HStack(spacing: 3) {
                    Text(sort.label).font(Theme.caption).foregroundStyle(Theme.text3)
                    Image(systemName: "chevron.down")
                        .font(.system(size: 8, weight: .bold))
                        .foregroundStyle(Theme.text3)
                }
                .contentShape(Rectangle())
            }
            .menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
            .help(L10n.text("Sort servers"))
            SectionDivider().frame(width: Theme.inset - gap)
        }
        // Takes up no more room than the plain divider it replaces.
        .frame(height: 14)
        .padding(.vertical, -7)
        .zIndex(1)
    }
}

extension ServerSort {
    var label: String {
        switch self {
        case .usage: return L10n.text("Usage")
        case .recency: return L10n.text("Recency")
        case .name: return L10n.text("Name")
        case .port: return L10n.text("Port")
        }
    }
}

// MARK: - Row

/// Names a group of containers, with its total memory lined up with the rows'.
private struct ServerSectionHeader: View {
    static let height: CGFloat = 28

    let section: ServerSection
    let canStop: Bool
    let stop: () -> Void
    @State private var isHovered = false

    var body: some View {
        HStack(spacing: 5) {
            Text(section.title ?? "")
                .font(Theme.captionMedium)
                .foregroundStyle(Theme.text1)
                .lineLimit(1)
            if let detail = section.detail {
                Text(detail)
                    .font(Theme.caption)
                    .foregroundStyle(Theme.text3)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            Spacer(minLength: 6)
            if isHovered && canStop {
                IconButton(systemName: "stop.fill", tint: Theme.text1.opacity(0.8), background: .clear, size: 18, help: L10n.text("Stop all"), action: stop)
            }
            Text(Format.bytesString(section.memory))
                .font(Theme.monoCaption)
                .foregroundStyle(Theme.text3)
                .fixedSize()
        }
        .padding(.horizontal, 10)
        .frame(height: Self.height, alignment: .bottom)
        .padding(.bottom, 2)
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
    }
}

struct RowSelection {
    let isSelected: Bool
    let reason: CleanUpReason?
}

struct ServerRow: View {
    let server: Server
    @ObservedObject var monitor: ServerMonitor
    var isFocused = false
    var isDimmed = false
    /// Non-nil while the page is in Clean up or Pause multiple mode.
    var selecting: RowSelection?
    var onHover: (Bool) -> Void = { _ in }
    let open: () -> Void
    @State var isHovered = false

    var body: some View {
        let status = monitor.status(of: server)
        let attention = status == .attention
        HStack(spacing: 0) {
            if let selecting {
                Checkbox(isOn: selecting.isSelected)
                    .padding(.trailing, 12)
                    .transition(.move(edge: .leading).combined(with: .opacity))
            }

            PortLabel(port: server.port, status: status, color: Theme.portColor(at: monitor.colorIndex(for: server.port)))
                .frame(width: 58, alignment: .leading)

            VStack(alignment: .leading, spacing: 2) {
                Text(server.listTitle.replacingOccurrences(of: "-", with: " "))
                    .font(Theme.bodyMedium)
                    .foregroundStyle(Theme.text1)
                    .lineLimit(1)
                    .help(server.fullListTitle)
                if let reason = selecting?.reason {
                    HStack(spacing: 5) {
                        Image(systemName: reason.symbol).font(.system(size: 9, weight: .medium))
                        Text(reason.label).lineLimit(1)
                    }
                    .font(Theme.caption)
                    .foregroundStyle(reason.isLeak ? Theme.amber : Theme.text2)
                } else {
                    context(status: status)
                }
            }
            .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            .padding(.trailing, 10)

            Spacer(minLength: 0)

            Group {
                if isHovered && selecting == nil {
                    HStack(spacing: 2) {
                        IconButton(systemName: "arrow.up.right", size: 22, help: L10n.text("Open in browser")) {
                            Usage.record(.openBrowser)
                            NSWorkspace.shared.open(server.url)
                        }
                        .disabled(server.container?.isRunning == false)
                        IconButton(systemName: server.isPaused || server.container?.isRunning == false ? "play.fill" : "pause.fill", tint: Theme.text1.opacity(0.8), background: .clear, size: 22, help: L10n.text(server.container?.isRunning == false ? "Start container" : server.isPaused ? "Resume" : "Pause")) {
                            if !server.isPaused { Usage.record(.pause) }
                            monitor.togglePause(server)
                        }
                        IconButton(systemName: "stop.fill", tint: Theme.text1.opacity(0.8), background: .clear, size: 22, help: L10n.text("Stop")) {
                            Usage.record(.stop)
                            monitor.stop(server)
                        }
                        .disabled(server.container?.isRunning == false)
                    }
                } else {
                    Sparkline(values: server.history.map { Double($0.memory) },
                              color: attention ? Theme.amber : Theme.text1.opacity(0.7),
                              lineWidth: attention ? 1.5 : 1.25)
                        .frame(width: 40, height: 18)
                }
            }
            .frame(width: 70, height: 18, alignment: .trailing)

            Text(Format.bytesString(server.memory))
                .font(Theme.mono)
                .foregroundStyle(attention ? Theme.amber : Theme.text1.opacity(0.85))
                .lineLimit(1)
                .minimumScaleFactor(0.8)
                .frame(width: 64, alignment: .trailing)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 9)
        .opacity(isDimmed ? 0.35 : ((status == .idle && !server.cwdExists) || (status == .paused && !isHovered) ? 0.55 : 1))
        .hoverHighlight(isHovered || isFocused)
        .animation(.easeOut(duration: 0.12), value: isDimmed)
        .contentShape(Rectangle())
        .onHover { hovering in
            isHovered = hovering
            onHover(hovering)
        }
        .onTapGesture(perform: open)
    }

    @ViewBuilder private func context(status: ServerStatus) -> some View {
        if status == .attention, server.isLeaking() {
            attentionText(L10n.format("+%@ in %@", Format.bytesString(UInt64(server.memoryGrowth)), L10n.duration(historySpan)))
        } else if status == .attention {
            attentionText(L10n.format("Over %@ GB", MemoryChart.trim(Double(monitor.alertThreshold) / Format.gigabyte)))
        } else {
            HStack(spacing: 5) {
                if let agent = server.agent { AgentGlyph(kind: agent.kind, size: 10) }
                if let container = server.container {
                    ServiceGlyph(service: container.service)
                    Text(server.controlWarning ?? (container.isRunning ? [container.shortImage, contextText] : [contextText, container.shortImage]).filter { !$0.isEmpty }.joined(separator: " · "))
                        .lineLimit(1).truncationMode(.tail)
                        .help([container.image, contextText].filter { !$0.isEmpty }.joined(separator: " · "))
                } else if server.cwdExists, server.project.branch != nil {
                    Text([server.project.name.replacingOccurrences(of: "-", with: " "), contextText].filter { !$0.isEmpty }.joined(separator: " · "))
                        .lineLimit(1).truncationMode(.tail)
                        .help(server.project.name + " · " + contextText)
                } else {
                    Text(contextText).lineLimit(1)
                }
            }
            .font(Theme.caption)
            .foregroundStyle(Theme.text2)
        }
    }

    /// A container keeps its icon, so you can still see what's leaking.
    private func attentionText(_ text: String) -> some View {
        HStack(spacing: 5) {
            if let container = server.container { ServiceGlyph(service: container.service, color: Theme.amber) }
            Text(text).lineLimit(1).truncationMode(.tail).help(text)
        }
        .font(Theme.caption)
        .foregroundStyle(Theme.amber)
    }

    /// Uptime or idle time, prefixed with the location when there's no branch.
    private var contextText: String {
        if let warning = server.controlWarning { return warning }
        if server.container?.isRunning == false { return "Stopped" }
        if !server.cwdExists, !server.isPaused { return L10n.format("Worktree deleted · idle %@", L10n.duration(server.idleFor, short: true)) }
        let time = server.isPaused
            ? L10n.text("paused")
            : server.isIdle
                ? L10n.format("idle %@", L10n.duration(server.idleFor, short: true))
                : server.uptime.map { L10n.format("up %@", L10n.duration($0, short: true)) } ?? ""
        if server.project.branch != nil || server.container != nil { return time }
        return [server.locationLabel, time].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private var historySpan: TimeInterval {
        guard let first = server.history.first, let last = server.history.last else { return 0 }
        return last.time.timeIntervalSince(first.time)
    }
}

struct Checkbox: View {
    let isOn: Bool

    var body: some View {
        RoundedRectangle(cornerRadius: 5, style: .continuous)
            .fill(isOn ? Theme.text1 : Theme.fill)
            .overlay {
                if isOn {
                    Image(systemName: "checkmark").font(.system(size: 9, weight: .bold)).foregroundStyle(Theme.onPrimary)
                } else {
                    RoundedRectangle(cornerRadius: 5, style: .continuous).strokeBorder(Theme.text3, lineWidth: 1)
                }
            }
            .frame(width: 16, height: 16)
    }
}

extension CleanUpReason {
    var isLeak: Bool {
        if case .leaking = self { return true }
        return false
    }

    var symbol: String {
        switch self {
        case .worktreeDeleted: return "folder.badge.minus"
        case .idle: return "clock"
        case .longRunning: return "calendar"
        case .leaking: return "chart.line.uptrend.xyaxis"
        }
    }

    var label: String {
        switch self {
        case .worktreeDeleted: return L10n.text("Worktree deleted")
        case .idle(let duration): return L10n.format("Idle %@ · no connections", L10n.duration(duration, short: true))
        case .longRunning(let duration): return L10n.format("Running for %@", L10n.duration(duration, short: true))
        case .leaking(let growth): return L10n.format("Leaking · +%@", Format.bytesString(growth))
        }
    }
}

// MARK: - Memory bar

/// Native servers use port colors; host apps occupy the baseline. Docker's VM
/// stays inside its runtime app. Container cgroup usage never enters this bar.
struct HostMemoryBar: View {
    let monitor: ServerMonitor
    let breakdown: HostMemoryBreakdown
    @Binding var focus: String?
    var highlightedPort: Int?

    var body: some View {
        GeometryReader { geometry in
            let gap: CGFloat = 2
            let width = max(0, geometry.size.width - gap * CGFloat(max(0, breakdown.segments.count - 1)))
            HStack(spacing: gap) {
                ForEach(breakdown.segments) { segment in
                    let highlighted = focus == segment.id || (focus == nil && nativePort(segment) == highlightedPort && highlightedPort != nil)
                    RoundedRectangle(cornerRadius: 1.5)
                        .fill(color(segment, highlighted: highlighted))
                        .frame(height: highlighted ? 10 : nativePort(segment) != nil ? 8 : 4)
                        .frame(width: width * segment.chartBytes / Double(max(breakdown.total, 1)), height: geometry.size.height)
                        .contentShape(Rectangle())
                        .onHover { hovering in
                            if hovering { focus = segment.id } else if focus == segment.id { focus = nil }
                        }
                        .accessibilityElement(children: .ignore)
                        .accessibilityLabel(tooltip(segment))
                        .help(tooltip(segment))
                }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Mac memory usage; host breakdown estimates")
    }

    private func nativePort(_ segment: HostMemoryBreakdown.Segment) -> Int? {
        if case .native(let port) = segment.kind { return port }
        return nil
    }

    private func color(_ segment: HostMemoryBreakdown.Segment, highlighted: Bool) -> Color {
        switch segment.kind {
        case .native(let port): return Theme.portColor(at: monitor.colorIndex(for: port)).opacity(focus != nil && !highlighted ? 0.35 : 1)
        case .app: return Theme.text1.opacity(highlighted ? 0.7 : 0.2)
        case .other: return Theme.text1.opacity(highlighted ? 0.5 : 0.12)
        case .available: return Theme.memoryTrack
        }
    }

    private func tooltip(_ segment: HostMemoryBreakdown.Segment) -> String {
        let amount = Format.bytesString(segment.measuredBytes ?? segment.chartByteCount)
        switch segment.kind {
        case .native, .app: return "\(segment.name) · \(amount) host process footprint. Segment width is estimated; shared/compressed memory can overlap."
        case .other: return "System & other · \(amount) estimated remainder, including smaller apps and unattributed memory."
        case .available: return "Available · \(amount) of \(monitor.systemMemory.map { Format.bytesString($0.total) } ?? "unknown") Mac RAM."
        }
    }
}

struct MemoryBreakdown {
    let devServers: UInt64
    let otherApps: UInt64
    let free: UInt64
    let total: UInt64?
    /// Apps big enough to get their own segment (≥2% of RAM, at most eight).
    let topApps: [AppMemory]
    /// Used memory not covered by dev servers or top apps: system and small apps.
    let everythingElse: UInt64

    @MainActor
    init(monitor: ServerMonitor) {
        self.init(servers: monitor.runningServers, system: monitor.systemMemory, apps: monitor.otherApps)
    }

    init(servers: [Server], system: SystemMemory?, apps: [AppMemory]) {
        devServers = min(ServerResources(servers.filter { $0.container == nil }).memory, system?.used ?? .max)
        let used = system?.used ?? devServers
        otherApps = used > devServers ? used - devServers : 0
        free = system?.free ?? 0
        total = system?.total
        let minimum = UInt64(Double(total ?? 0) * 0.02)
        var budget = otherApps
        var picked: [AppMemory] = []
        for app in apps.prefix(8) where app.memory >= minimum && app.memory <= budget {
            picked.append(app)
            budget -= app.memory
        }
        topApps = picked
        everythingElse = budget
    }
}
