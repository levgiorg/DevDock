import Foundation

/// macOS supplies the authoritative used/total. Process footprints are useful
/// attribution measurements, but shared/compressed memory makes them nonadditive.
/// Scale only chart widths when necessary; never change the measured hover value.
struct HostMemoryBreakdown {
    struct Segment: Identifiable {
        enum Kind { case native(Int), app, other, available }
        let id: String
        let name: String
        let kind: Kind
        let measuredBytes: UInt64?
        let chartBytes: Double
        var app: AppMemory? = nil
        var chartByteCount: UInt64 {
            chartBytes >= Double(UInt64.max) ? .max : UInt64(max(0, chartBytes))
        }
    }

    let total: UInt64
    let used: UInt64
    let available: UInt64
    let segments: [Segment]

    init(servers: [Server], system: SystemMemory?, apps: [AppMemory]) {
        total = system?.total ?? 0
        used = min(system?.used ?? 0, total)
        available = total - used
        guard total > 0 else { segments = []; return }
        let native = servers.filter { $0.container == nil }
        let resources = ServerResources(native)
        // AppUsageScanner already excludes native-server PIDs. Keep each app
        // identity once even if a caller supplies duplicate observations.
        let uniqueApps = Dictionary(grouping: apps.filter { $0.memory > 0 }, by: \.id)
            .compactMap { $0.value.max { $0.memory < $1.memory } }
            .sorted { $0.memory == $1.memory ? $0.id < $1.id : $0.memory > $1.memory }
        let attributed = Double(resources.memory) + uniqueApps.reduce(0) { $0 + Double($1.memory) }
        let scale = attributed > 0 ? min(Double(used) / attributed, 1) : 1
        var items: [Segment] = []
        var seenPorts = Set<Int>()
        for server in native where seenPorts.insert(server.port).inserted {
            let share = resources.memoryByPort[server.port] ?? 0
            guard share > 0 else { continue }
            items.append(Segment(id: "native:\(server.port)", name: "\(server.project.name) :\(server.port)",
                                 kind: .native(server.port), measuredBytes: server.memory, chartBytes: share * scale))
        }
        for app in uniqueApps.prefix(8) {
            items.append(Segment(id: "app:\(app.id)", name: app.name, kind: .app,
                                 measuredBytes: app.memory, chartBytes: Double(app.memory) * scale, app: app))
        }
        let remaining = max(0, Double(used) - items.reduce(0) { $0 + $1.chartBytes })
        if remaining > 0.5 {
            items.append(Segment(id: "other", name: "System & other", kind: .other, measuredBytes: nil, chartBytes: remaining))
        }
        if available > 0 {
            items.append(Segment(id: "available", name: "Available", kind: .available, measuredBytes: available, chartBytes: Double(available)))
        }
        segments = items.filter { $0.chartBytes > 0 }
    }
}
