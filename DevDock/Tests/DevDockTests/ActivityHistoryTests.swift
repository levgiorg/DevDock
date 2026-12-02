import Foundation
import Testing
@testable import DevDock

@MainActor
struct ActivityHistoryTests {
    private func host(port: Int = 3000, pid: Int32 = 4567) -> Server {
        Server(port: port, pid: pid, rootPid: pid, processName: "node", addresses: ["127.0.0.1"],
               cwd: "/tmp/demo", cwdExists: true, project: ProjectInfo(name: "demo"),
               processes: [ServerProcess(pid: pid, name: "node", depth: 0, memory: 100, cpu: 2)], processStarts: [pid: Date(timeIntervalSince1970: 10)], pauseTargets: [:],
               memory: 100, cpu: 2, connections: 0, history: [], lastActive: Date(), isProtected: false, isPaused: false)
    }

    private func container(running: Bool, paused: Bool = false, port: Int = 5432) -> Server {
        var server = host(port: port)
        server.container = ContainerInfo(id: String(repeating: "a", count: 64), name: "db", image: "postgres:16", runtime: .dockerDesktop(), publishedPorts: [port], isPaused: paused, isRunning: running)
        server.isPaused = paused
        return server
    }

    @Test func onlyActiveServicesCountAndPausedPortsStayVisible() {
        let monitor = ServerMonitor(initialServers: [host(), container(running: false)])
        #expect(monitor.runningServers.map(\.port) == [3000])
        #expect(monitor.stoppedContainers.map(\.port) == [5432])
        #expect(monitor.totalMemory == 100)
        #expect(monitor.stoppedServiceCount == 1)
        monitor.updateServers([container(running: false)])
        #expect(monitor.runningServers.isEmpty)
        #expect(monitor.totalMemory == 0)
        #expect(monitor.totalCPU == 0)
        #expect(!monitor.needsAttention)
        #expect(monitor.stoppedServiceCount == 2)
        monitor.updateServers([container(running: true, paused: true)])
        #expect(monitor.runningServers.count == 1)
        #expect(monitor.stoppedContainers.isEmpty)
    }

    @Test func nativeHistoryIsBoundedDeduplicatedAndNeverIncludesContainers() {
        let monitor = ServerMonitor(initialServers: [host(), container(running: true)])
        monitor.updateServers([], at: Date(timeIntervalSince1970: 100))
        #expect(monitor.recentHosts.count == 1)
        #expect(monitor.recentHosts[0].port == 3000)
        monitor.updateServers([host(pid: 9876)])
        #expect(monitor.recentHosts.isEmpty, "A reused port must not look stopped while its new listener is active")
        monitor.updateServers([], at: Date(timeIntervalSince1970: 200))
        #expect(monitor.recentHosts.count == 1)
        #expect(monitor.recentHosts[0].stoppedAt == Date(timeIntervalSince1970: 200))
        for port in 3100..<3210 {
            monitor.updateServers([host(port: port)])
            monitor.updateServers([])
        }
        #expect(monitor.stoppedHosts.count == 100)
        #expect(ServerMonitor().recentHosts.isEmpty, "Host history must not persist to disk or another monitor")
    }

    @Test func processReplacementOnSamePortRecordsOnlyDisplayHistory() {
        let monitor = ServerMonitor(initialServers: [host()])
        monitor.updateServers([host(pid: 9876)])
        #expect(monitor.stoppedHosts.count == 1)
        #expect(monitor.recentHosts.isEmpty)
        #expect(Set(Mirror(reflecting: monitor.stoppedHosts[0]).children.compactMap(\.label)) == ["port", "name", "context", "stoppedAt"])
    }

    @Test func stoppedContainersNeverQualifyForCleanup() {
        var stopped = container(running: false)
        stopped.cwdExists = false
        #expect(ServerMonitor.cleanUpReason(for: stopped, mode: .ask, idleThreshold: 1, longRunningThreshold: 1, deletedWorktree: true) == nil)
    }

    @Test func hostMemoryNeverAddsVMContainerAccounting() {
        let system = SystemMemory(total: 16000, used: 12000)
        let docker = AppMemory(id: "docker", name: "Docker", bundlePath: "/Applications/Docker.app", agent: nil, memory: 4000)
        let breakdown = MemoryBreakdown(servers: [host(), container(running: true)], system: system, apps: [docker])
        #expect(breakdown.devServers == 100, "Only native process usage belongs in a host breakdown")
        #expect(breakdown.topApps.first?.memory == 4000, "Do not subtract VM cgroup memory from host footprints")
        #expect(breakdown.devServers + breakdown.otherApps + breakdown.free == system.total)
        #expect(system.usedFraction == 0.75)
        #expect(SystemMemory(total: 0, used: 100).usedFraction == 0)
        #expect(SystemMemory(total: 100, used: 200).usedFraction == 1)
    }

    @Test func sessionsDoNotChangeTheServerCount() {
        let monitor = ServerMonitor(initialSessions: [ActiveAgentSession(kind: .codex, pid: 1234, startedAt: Date(), directory: "/tmp/project", sessionID: nil)])
        #expect(monitor.activeSessions.count == 1)
        #expect(monitor.runningServers.isEmpty)
        #expect(monitor.totalMemory == 0)
    }

    @Test func hostSegmentsExcludeContainerAccountingAndKeepMeasuredHoverValues() {
        var vm = container(running: true)
        vm.memory = 1_000_000
        let app = AppMemory(id: "docker", name: "Docker", bundlePath: nil, agent: nil, memory: 4000)
        let chart = HostMemoryBreakdown(servers: [host(), vm], system: SystemMemory(total: 16000, used: 12000), apps: [app, app])
        #expect(chart.segments.filter { $0.id == "app:docker" }.count == 1)
        #expect(chart.segments.first { $0.id == "app:docker" }?.measuredBytes == 4000)
        #expect(chart.segments.first { $0.id == "native:3000" }?.chartBytes == 100)
        #expect(!chart.segments.contains { $0.id == "native:5432" })
        #expect(abs(chart.segments.reduce(0) { $0 + $1.chartBytes } - 16000) < 0.01)
        #expect(chart.available == 4000)
    }

    @Test func overlappingFootprintsScaleOnlyWidthsAndNeverTheHostTotal() throws {
        let app = AppMemory(id: "docker", name: "Docker", bundlePath: nil, agent: nil, memory: 10000)
        let chart = HostMemoryBreakdown(servers: [host()], system: SystemMemory(total: 16000, used: 5000), apps: [app])
        let docker = try #require(chart.segments.first { $0.id == "app:docker" })
        #expect(docker.measuredBytes == 10000)
        #expect(docker.chartBytes < 5000)
        #expect(chart.used == 5000 && chart.available == 11000)
        #expect(abs(chart.segments.reduce(0) { $0 + $1.chartBytes } - 16000) < 0.01)
    }

    @Test func sharedNativePortsDoNotDuplicateChartBytesAndMissingMemoryStaysUnknown() {
        let chart = HostMemoryBreakdown(servers: [host(), host(port: 3001)], system: SystemMemory(total: 1000, used: 500), apps: [])
        #expect(chart.segments.first { $0.id == "native:3000" }?.chartBytes == 50)
        #expect(chart.segments.first { $0.id == "native:3001" }?.chartBytes == 50)
        #expect(chart.segments.first { $0.id == "native:3000" }?.measuredBytes == 100)
        #expect(HostMemoryBreakdown(servers: [host()], system: nil, apps: []).segments.isEmpty)
    }
}
