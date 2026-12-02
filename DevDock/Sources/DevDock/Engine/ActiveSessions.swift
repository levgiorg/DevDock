import Darwin
import Foundation

/// Read-only activity, separate from listening servers. No stop/restart actions
/// or prompt contents: a detected agent process is not proof of an open chat.
struct ActiveAgentSession: Identifiable, Equatable {
    let kind: AgentKind
    let pid: pid_t
    let startedAt: Date
    let directory: String?
    let sessionID: String?
    var id: String { "\(kind.rawValue):\(sessionID ?? "process-\(pid)-\(startedAt.timeIntervalSince1970)")" }
    var evidence: String { sessionID == nil ? "Agent process detected" : "Active session" }
}

final class ActiveSessionScanner: @unchecked Sendable {
    struct Inspector {
        var processes = ProcessInspector.allProcesses
        var executable = ProcessInspector.executablePath
        var arguments = ProcessInspector.arguments
        var directory = ProcessInspector.currentDirectory
        var snapshot = ProcessInspector.snapshot
        var openFiles: ([pid_t]) -> String = { pids in
            guard !pids.isEmpty else { return "" }
            return BoundedCommand.run("/usr/sbin/lsof", ["-nP", "-a", "-p", pids.map(String.init).joined(separator: ","), "-Fpn"], timeout: 2, limit: 2 * 1024 * 1024) ?? ""
        }
    }
    private let home: URL
    private let inspector: Inspector
    private var checkedAt = Date.distantPast
    private var cached: [ActiveAgentSession] = []
    private var enabled: [Bool] = []

    init(home: URL = FileManager.default.homeDirectoryForCurrentUser, inspector: Inspector = Inspector()) {
        self.home = home
        self.inspector = inspector
    }

    func scan(claude: Bool, codex: Bool, now: Date = Date(), processes: [pid_t: ProcSnapshot]? = nil) -> [ActiveAgentSession] {
        let age = now.timeIntervalSince(checkedAt)
        if enabled == [claude, codex], age >= 0, age < 5 { return cached }
        checkedAt = now
        enabled = [claude, codex]
        guard claude || codex else { cached = []; return [] }
        let candidates = (processes ?? inspector.processes()).values.filter { $0.uid == getuid() }.sorted { $0.pid < $1.pid }.compactMap { process -> (ProcSnapshot, AgentKind)? in
            guard let path = inspector.executable(process.pid), let kind = Self.kind(path: path, comm: process.comm),
                  kind == .claudeCode ? claude : codex else { return nil }
            return (process, kind)
        }.prefix(256)
        let files = Self.openFilesByPID(inspector.openFiles(candidates.filter { $0.1 == .codex }.map { $0.0.pid }))
        var rows: [ActiveAgentSession] = []
        var metadataBudget = 4 * 1024 * 1024
        var metadataReads = 0
        for (process, kind) in candidates {
            let cwd = inspector.directory(process.pid)
            var sessions: [ActiveAgentSession] = []
            if kind == .claudeCode,
               let data = BoundedFile.read(home.appendingPathComponent(".claude/sessions/\(process.pid).json").path, limit: 16 * 1024, complete: true),
               let meta = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
               meta["pid"] as? Int == Int(process.pid),
               let id = meta["sessionId"] as? String, AgentSessionResolver.isValidSessionID(id),
               let started = meta["startedAt"] as? Double,
               started / 1000 >= process.startTime.timeIntervalSince1970 - 5,
               started / 1000 <= now.timeIntervalSince1970 + 30 {
                sessions.append(ActiveAgentSession(kind: kind, pid: process.pid, startedAt: process.startTime, directory: meta["cwd"] as? String ?? cwd, sessionID: id))
            }
            if kind == .codex {
                // Filter before bounding: desktop agents may have many libraries,
                // sockets and pipes open before their session transcript descriptor.
                let transcripts = (files[process.pid] ?? []).filter {
                    $0.hasPrefix(home.appendingPathComponent(".codex/sessions").path + "/") && $0.hasSuffix(".jsonl")
                }
                for path in transcripts.prefix(64) {
                    guard metadataBudget > 0, metadataReads < 64 else { break }
                    let limit = min(1024 * 1024, metadataBudget)
                    let data = BoundedFile.read(path, limit: limit, firstLine: true)
                    metadataReads += 1
                    metadataBudget -= data?.count ?? limit
                    guard let data,
                          let meta = try? JSONSerialization.jsonObject(with: data) as? [String: Any], meta["type"] as? String == "session_meta",
                          let payload = meta["payload"] as? [String: Any], let id = payload["id"] as? String, AgentSessionResolver.isValidSessionID(id) else { continue }
                    sessions.append(ActiveAgentSession(kind: kind, pid: process.pid, startedAt: process.startTime, directory: payload["cwd"] as? String ?? cwd, sessionID: id))
                }
            }
            if sessions.isEmpty {
                let arguments = inspector.arguments(process.pid)?.arguments ?? []
                // Desktop/MCP server helpers are infrastructure, not chat sessions.
                if kind == .codex && arguments.dropFirst().contains(where: { ["app-server", "mcp-server", "exec-server", "stdio-to-uds"].contains($0) }) { continue }
                sessions.append(ActiveAgentSession(kind: kind, pid: process.pid, startedAt: process.startTime, directory: cwd, sessionID: nil))
            }
            guard let current = inspector.snapshot(process.pid), current.uid == getuid(), current.startTime == process.startTime else { continue }
            rows.append(contentsOf: sessions)
        }
        var seen = Set<String>()
        cached = rows.filter { seen.insert($0.id).inserted }
        return cached
    }

    static func kind(path: String, comm: String) -> AgentKind? {
        let name = (path as NSString).lastPathComponent
        if name == "claude" || comm == "claude" || path.contains("/claude/versions/") { return .claudeCode }
        if name == "codex" || comm == "codex" { return .codex }
        return nil
    }

    static func openFilesByPID(_ output: String) -> [pid_t: [String]] {
        var pid: pid_t?
        var paths: [pid_t: [String]] = [:]
        for line in output.split(separator: "\n") {
            if line.first == "p" { pid = pid_t(line.dropFirst()) }
            if line.first == "n", let pid { paths[pid, default: []].append(String(line.dropFirst())) }
        }
        return paths
    }
}
