import SwiftUI

enum PopoverRoute: Equatable {
    case servers
    case detail(port: Int)
}

struct PopoverRoot: View {
    @ObservedObject var monitor: ServerMonitor
    @State var route: PopoverRoute = .servers
    /// Snapshot mode uses this to render the Clean up state.
    var startCleaning = false
    @Environment(\.openWindow) private var openWindow
    @State private var contentHeight: CGFloat = 0

    var body: some View {
        Group {
            switch route {
            case .servers:
                ServersView(monitor: monitor,
                            startCleaning: startCleaning,
                            openServer: { server in navigate(to: .detail(port: server.port)) },
                            openSettings: openSettings)
                    .transition(.move(edge: .leading).combined(with: .opacity))
            case .detail(let port):
                if let server = monitor.server(port: port) {
                    ServerDetailView(server: server, monitor: monitor, back: { navigate(to: .servers) })
                        .transition(.move(edge: .trailing).combined(with: .opacity))
                } else {
                    // The server went away while we were looking at it.
                    Color.clear.frame(height: 1).onAppear { navigate(to: .servers) }
                }
            }
        }
        .alert("Action could not be completed", isPresented: Binding(
            get: { monitor.actionError != nil }, set: { if !$0 { monitor.actionError = nil } }
        )) { Button("OK") { monitor.actionError = nil } } message: { Text(monitor.actionError ?? "") }
        .frame(width: Theme.popoverWidth)
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
        .background(PopoverWindowFitter(height: contentHeight))
        .onDisappear { monitor.isWatched = false; StatusItemOpener.popoverVisible = false }
        .onAppear {
            StatusItemOpener.popoverVisible = true
            monitor.isWatched = true
            monitor.start()
            Usage.record(.popover)
            consumePendingRoute()
        }
        .onChange(of: monitor.pendingRoute) { _, _ in consumePendingRoute() }
    }

    private func consumePendingRoute() {
        guard let pending = monitor.pendingRoute else { return }
        monitor.pendingRoute = nil
        route = pending
    }

    private func navigate(to newRoute: PopoverRoute) {
        if case .detail = newRoute { Usage.record(.details) }
        withAnimation(.snappy(duration: 0.22)) { route = newRoute }
    }

    private func openSettings() {
        NSApplication.shared.activate(ignoringOtherApps: true)
        openWindow(id: "settings")
    }
}

/// MenuBarExtra only resizes its window to fit the page in apps built with the
/// macOS 26 SDK, and even then it can keep a taller page's height, leaving the
/// page floating in an oversized glass window. A moment after each page change,
/// resize, or reopen, set the window to the page's height, keeping its top edge
/// under the menu bar. When SwiftUI has already sized it, nothing changes.
private struct PopoverWindowFitter: NSViewRepresentable {
    let height: CGFloat

    final class FitterView: NSView {
        var height: CGFloat = 0 {
            didSet { if height != oldValue { scheduleFit() } }
        }
        private var observers: [NSObjectProtocol] = []

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            observers.forEach(NotificationCenter.default.removeObserver)
            observers = []
            guard let window else { return }
            observers = [NSWindow.didBecomeKeyNotification, NSWindow.didResizeNotification].map { name in
                NotificationCenter.default.addObserver(forName: name, object: window, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.scheduleFit() }
                }
            }
            scheduleFit()
        }

        private func scheduleFit() {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) { [weak self] in
                guard let self, let window = self.window else { return }
                PopoverWindowFit.fit(window, toContentHeight: self.height)
            }
        }
    }

    func makeNSView(context: Context) -> FitterView { FitterView() }

    func updateNSView(_ view: FitterView, context: Context) { view.height = height }
}

enum PopoverWindowFit {
    @MainActor
    static func fit(_ window: NSWindow, toContentHeight height: CGFloat) {
        let content = window.contentRect(forFrameRect: window.frame)
        guard height > 0, abs(content.height - height) > 1 else { return }
        let target = window.frameRect(forContentRect: NSRect(x: 0, y: 0, width: content.width, height: height)).height
        var frame = window.frame
        frame.origin.y = frame.maxY - target
        frame.size.height = target
        window.setFrame(frame, display: true)
    }
}
