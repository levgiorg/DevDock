import AppKit
import SwiftUI
import Testing
@testable import DevDock

/// Measure the row itself under the popover proposal. An outer fixed-width
/// frame would hide oversized child content and miss the original clipping bug.
@MainActor
struct LayoutTests {
    private final class Measurement { var size = CGSize.zero }
    private struct ProposedWidth: Layout {
        let width: CGFloat
        let measurement: Measurement
        func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
            let size = subviews[0].sizeThatFits(ProposedViewSize(width: width, height: nil))
            measurement.size = size
            return size
        }
        func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
            subviews[0].place(at: bounds.origin, anchor: .topLeading, proposal: ProposedViewSize(width: width, height: bounds.height))
        }
    }

    private func fixture(stopped: Bool, warning: String? = nil, port: Int = 54333) -> Server {
        var container = ContainerInfo(id: String(repeating: "a", count: 60) + String(format: "%04x", port), name: "database-\(port)", image: "registry.example.com/team/a-very-long-database-image-name:latest", runtime: .dockerDesktop(), publishedPorts: [port], composeProject: "demo-project")
        container.isRunning = !stopped
        return Server(port: port, pid: 12345, rootPid: 12345, processName: "database", addresses: ["127.0.0.1"],
                      cwd: "/tmp/project", cwdExists: true, project: ProjectInfo(name: String(repeating: "long-project-", count: 8)),
                      container: container, controlWarning: warning, processes: [], processStarts: [:], pauseTargets: [:],
                      memory: 0, cpu: 0, connections: 0, history: [], lastActive: Date(), isProtected: true, isPaused: false)
    }

    @Test func stoppedContainerAndLongContextFitBeforeAndDuringHover() {
        let monitor = ServerMonitor()
        let width = Theme.popoverWidth - 12
        for stopped in [false, true] {
            for warning in [nil, String(repeating: "Shared service must be managed in its terminal. ", count: 8)] as [String?] {
                var sizes: [CGSize] = []
                for hovered in [false, true] {
                    let measured = Measurement()
                    let row = ServerRow(server: fixture(stopped: stopped, warning: warning), monitor: monitor, open: {}, isHovered: hovered)
                    let host = NSHostingView(rootView: ProposedWidth(width: width, measurement: measured) { row })
                    host.frame = CGRect(x: 0, y: 0, width: width, height: 60)
                    host.layoutSubtreeIfNeeded()
                    _ = host.fittingSize
                    #expect(measured.size.width <= width + 0.5, "Row content must not push either edge outside the menu-bar popover")
                    #expect(measured.size.width > 0)
                    sizes.append(measured.size)
                }
                #expect(abs(sizes[0].width - sizes[1].width) < 0.5, "Hover must not move or widen the row")
                #expect(abs(sizes[0].height - sizes[1].height) < 0.5)
            }
        }
        if let directory = ProcessInfo.processInfo.environment["DEVDOCK_UI_EVIDENCE"] {
            let output = URL(fileURLWithPath: directory, isDirectory: true)
            try? FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            let fixtureMonitor = ServerMonitor(initialServers: (0..<8).map { fixture(stopped: true, port: 54330 + $0) })
            let app = NSApplication.shared
            app.appearance = NSAppearance(named: .darkAqua)
            let view = ServersView(monitor: fixtureMonitor, showingHistory: true, openServer: { _ in }, openSettings: {})
                .frame(width: Theme.popoverWidth)
                .background(Theme.popoverBackground)
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
            let height = NSHostingView(rootView: view).fittingSize.height
            let file = output.appendingPathComponent("stopped-containers.png")
            SnapshotRenderer.renderWindow(view, size: CGSize(width: Theme.popoverWidth, height: height), to: file, styleMask: .borderless)
            #expect(FileManager.default.fileExists(atPath: file.path))
        }
    }

    @Test func onboardingContainsOnlyLocalSetupAndPrivacySteps() {
        #expect(OnboardingStep.allCases == [.welcome, .leaks, .tools, .terminal, .usage, .done])
        #expect(OnboardingStep(rawValue: OnboardingStep.tools.rawValue + 1) == .terminal)
    }

    @Test func statsDashboardFitsWithFullAndMissingReadings() throws {
        let gib: UInt64 = 1_073_741_824
        let rates: [(Double, Double)] = [(800_000, 700_000), (4_400_000, 600_000), (2_100_000, 540_000)]
        let history = rates.enumerated().map { index, rate in
            MacStats(cpu: [17.0, 61.0, 22.0][index],
                     memory: .init(used: 13_200 * gib / 1000, total: 16 * gib),
                     storage: .init(used: 326_000_000_000, total: 512_000_000_000),
                     disk: .init(incoming: rate.0, outgoing: rate.1),
                     network: .init(incoming: rate.0 * 1.48, outgoing: 300_000),
                     energy: .init(source: .battery, batteryPercent: 76, minutesRemaining: 310,
                                   lowPower: false, thermalState: .nominal))
        }
        try Self.renderStats([], in: nil, named: "initial")
        try Self.renderStats(history, in: ProcessInfo.processInfo.environment["DEVDOCK_UI_EVIDENCE"], named: "mac-stats")
    }

    static func renderStats(_ history: [MacStats], in directory: String?, named name: String) throws {
        let app = NSApplication.shared
        app.appearance = NSAppearance(named: .darkAqua)
        let view = MacStatsDashboard(history: history, back: {})
        let measured = Measurement()
        let host = NSHostingView(rootView: ProposedWidth(width: Theme.popoverWidth, measurement: measured) { view })
        host.frame = CGRect(x: 0, y: 0, width: Theme.popoverWidth, height: 600)
        host.layoutSubtreeIfNeeded()
        _ = host.fittingSize
        #expect(measured.size.width <= Theme.popoverWidth + 0.5)
        #expect(measured.size.height > 300 && measured.size.height < 560)
        if let directory {
            let output = URL(fileURLWithPath: directory, isDirectory: true)
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            let file = output.appendingPathComponent("\(name).png")
            SnapshotRenderer.renderWindow(view.frame(width: Theme.popoverWidth).background(Theme.popoverBackground),
                size: CGSize(width: Theme.popoverWidth, height: measured.size.height), to: file, styleMask: .borderless)
            #expect(FileManager.default.fileExists(atPath: file.path))
        }
    }

    @Test func homeAndHistoryFitThePopover() {
        let app = NSApplication.shared
        app.appearance = NSAppearance(named: .darkAqua)
        var native = fixture(stopped: false, port: 3000)
        native.container = nil
        native.project = ProjectInfo(name: "sample-web", branch: "main")
        native.memory = 128 * 1024 * 1024
        native.processes = [ServerProcess(pid: native.pid, name: "node", depth: 0, memory: native.memory)]
        let monitor = ServerMonitor(initialServers: [native, fixture(stopped: true)])
        monitor.updateServers([fixture(stopped: true)])
        for (name, servers, history, sessions) in [
            ("empty-home", [fixture(stopped: true)], false, false),
            ("service-history", [fixture(stopped: true)], true, false),
            ("running-home", [native, fixture(stopped: true)], false, false),
            ("empty-history", [], true, false),
            ("sessions", [], false, true),
        ] {
            let sample = name == "service-history" ? monitor : ServerMonitor(initialServers: servers,
                initialSessions: [ActiveAgentSession(kind: .claudeCode, pid: 41201, startedAt: Date(), directory: "/tmp/sample-api", sessionID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"), ActiveAgentSession(kind: .codex, pid: 41202, startedAt: Date(), directory: "/tmp/sample-web", sessionID: nil)],
                initialMemory: SystemMemory(total: 16 * 1024 * 1024 * 1024, used: 13 * 1024 * 1024 * 1024),
                initialApps: [AppMemory(id: "docker", name: "Docker", bundlePath: nil, agent: nil, memory: 4 * 1024 * 1024 * 1024), AppMemory(id: "browser", name: "Browser", bundlePath: nil, agent: nil, memory: 2 * 1024 * 1024 * 1024)])
            let view = ServersView(monitor: sample, showingHistory: history, showingSessions: sessions, openServer: { _ in }, openSettings: {})
            let measured = Measurement()
            let host = NSHostingView(rootView: ProposedWidth(width: Theme.popoverWidth, measurement: measured) { view })
            host.frame = CGRect(x: 0, y: 0, width: Theme.popoverWidth, height: 600)
            host.layoutSubtreeIfNeeded()
            _ = host.fittingSize
            #expect(measured.size.width <= Theme.popoverWidth + 0.5)
            #expect(measured.size.height > 100 && measured.size.height < 620)
            if let directory = ProcessInfo.processInfo.environment["DEVDOCK_UI_EVIDENCE"] {
                let output = URL(fileURLWithPath: directory, isDirectory: true)
                try? FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
                SnapshotRenderer.renderWindow(view.frame(width: Theme.popoverWidth).background(Theme.popoverBackground),
                    size: CGSize(width: Theme.popoverWidth, height: measured.size.height),
                    to: output.appendingPathComponent("\(name).png"), styleMask: .borderless)
            }
        }
    }

    /// A window left at a taller page's height shrinks to the page, top edge fixed.
    @Test func popoverWindowShrinksToItsPageUnderTheMenuBar() {
        let window = NSWindow(contentRect: NSRect(x: 100, y: 200, width: 400, height: 664),
                              styleMask: .borderless, backing: .buffered, defer: true)
        let top = window.frame.maxY
        PopoverWindowFit.fit(window, toContentHeight: 360)
        #expect(window.contentRect(forFrameRect: window.frame).height == 360)
        #expect(window.frame.maxY == top)
        #expect(window.frame.width == 400)

        PopoverWindowFit.fit(window, toContentHeight: 0)
        #expect(window.frame.height == 360)
    }
}
