import Darwin
import Foundation
import Testing
@testable import DevDock

struct ActiveSessionTests {
    private let id = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"

    private func inspector(kind: String = "codex", files: String = "", arguments: [String] = ["codex"]) -> ActiveSessionScanner.Inspector {
        let process = ProcSnapshot(pid: 1234, ppid: 1, comm: kind, startTime: Date(timeIntervalSince1970: 10))
        var inspector = ActiveSessionScanner.Inspector()
        inspector.processes = { [1234: process] }
        inspector.executable = { _ in "/usr/local/bin/\(kind)" }
        inspector.arguments = { _ in ProcArgs(executablePath: "/usr/local/bin/\(kind)", arguments: arguments, environment: [:]) }
        inspector.directory = { _ in "/tmp/sample" }
        inspector.snapshot = { _ in process }
        inspector.openFiles = { _ in files }
        return inspector
    }

    @Test func codexSessionMustHaveAnOpenMetadataFileNotJustAnOldTranscript() throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: home) }
        let folder = home.appendingPathComponent(".codex/sessions")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let log = folder.appendingPathComponent("sample.jsonl")
        var contents = try JSONSerialization.data(withJSONObject: ["type": "session_meta", "payload": ["id": id, "cwd": "/tmp/sample", "base_instructions": String(repeating: "x", count: 70000)]])
        contents.append(Data("\nUser conversation must not be returned or parsed.".utf8))
        try contents.write(to: log)
        let unrelated = (0..<100).map { "n/tmp/library-\($0)" }.joined(separator: "\n")
        let scanner = ActiveSessionScanner(home: home, inspector: inspector(files: "p1234\n\(unrelated)\nn\(log.path)\nn\(log.path)\n"))
        let rows = scanner.scan(claude: false, codex: true)
        #expect(rows.count == 1)
        #expect(rows[0].sessionID == id)
        #expect(rows[0].directory == "/tmp/sample")
        let idle = ActiveSessionScanner(home: home, inspector: inspector(arguments: ["codex", "app-server"]))
        #expect(idle.scan(claude: false, codex: true).isEmpty, "An old transcript on disk and a background helper do not prove an open session")
        #expect(scanner.scan(claude: false, codex: false).isEmpty)
        let firstLine = try #require(BoundedFile.read(log.path, limit: 1024 * 1024, firstLine: true))
        #expect(!String(decoding: firstLine, as: UTF8.self).contains("User conversation"))
    }

    @Test func staleClaudePIDMetadataAndReusedProcessesCannotClaimASession() throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: home) }
        let folder = home.appendingPathComponent(".claude/sessions")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let log = folder.appendingPathComponent("1234.json")
        func write(startedAt: Int) throws {
            try JSONSerialization.data(withJSONObject: ["pid": 1234, "sessionId": id, "cwd": "/tmp/sample", "startedAt": startedAt]).write(to: log)
        }
        try write(startedAt: 10000)
        let active = ActiveSessionScanner(home: home, inspector: inspector(kind: "claude"))
        #expect(active.scan(claude: true, codex: false)[0].sessionID == id)
        try write(startedAt: 1000)
        let stale = ActiveSessionScanner(home: home, inspector: inspector(kind: "claude"))
        #expect(stale.scan(claude: true, codex: false)[0].sessionID == nil)
        var reused = inspector(kind: "claude")
        reused.snapshot = { _ in ProcSnapshot(pid: 1234, ppid: 1, comm: "claude", startTime: Date(timeIntervalSince1970: 20)) }
        #expect(ActiveSessionScanner(home: home, inspector: reused).scan(claude: true, codex: false).isEmpty)
    }

    @Test func helpersAndOtherUsersAreExcludedAndUnavailableIdentityIsExplicit() {
        #expect(ActiveSessionScanner.kind(path: "/tmp/codex-code-mode-host", comm: "codex-code-mode") == nil)
        #expect(ActiveSessionScanner.kind(path: "/tmp/browser_crashpad_handler", comm: "browser_crashpad") == nil)
        var otherUser = inspector()
        otherUser.processes = { [1234: ProcSnapshot(pid: 1234, ppid: 1, comm: "codex", startTime: Date(), uid: getuid() + 1)] }
        #expect(ActiveSessionScanner(inspector: otherUser).scan(claude: true, codex: true).isEmpty)
        let processOnly = ActiveSessionScanner(inspector: inspector()).scan(claude: false, codex: true)
        #expect(processOnly[0].sessionID == nil)
        #expect(processOnly[0].evidence == "Agent process detected")
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["DEVDOCK_SESSION_EVIDENCE"] != nil))
    func liveSessionDetectionReadsOnlyLocalMetadata() throws {
        let path = try #require(ProcessInfo.processInfo.environment["DEVDOCK_SESSION_EVIDENCE"])
        var inspector = ActiveSessionScanner.Inspector()
        let openFiles = inspector.openFiles
        var evidence: [String: Any] = [:]
        inspector.openFiles = { pids in
            let output = openFiles(pids)
            evidence["codex_processes_inspected"] = pids.count
            evidence["open_file_output_bytes"] = output.utf8.count
            evidence["open_transcripts"] = output.split(separator: "\n").filter { $0.contains("/.codex/sessions/") && $0.hasSuffix(".jsonl") }.count
            evidence["metadata_checks"] = ActiveSessionScanner.openFilesByPID(output).values.flatMap { $0 }.filter { $0.contains("/.codex/sessions/") && $0.hasSuffix(".jsonl") }.map { path in
                let data = BoundedFile.read(path, limit: 64 * 1024)
                let first = data?.split(separator: 10).first
                let meta = first.flatMap { try? JSONSerialization.jsonObject(with: Data($0)) as? [String: Any] }
                let payload = meta?["payload"] as? [String: Any]
                return ["bounded_read": data != nil, "bytes": data?.count ?? 0, "first_line_bytes": first?.count ?? 0,
                        "metadata_parsed": meta != nil, "type_is_session_meta": meta?["type"] as? String == "session_meta",
                        "uuid_valid": (payload?["id"] as? String).map(AgentSessionResolver.isValidSessionID) ?? false,
                        "inside_home": path.hasPrefix(FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".codex/sessions").path + "/")] as [String: Any]
            }
            return output
        }
        let sessions = ActiveSessionScanner(inspector: inspector).scan(claude: true, codex: true)
        evidence["sessions"] = sessions.map { ["kind": $0.kind.rawValue, "pid": Int($0.pid), "session_identity_matched": $0.sessionID != nil] as [String: Any] }
        try JSONSerialization.data(withJSONObject: evidence, options: [.prettyPrinted, .sortedKeys]).write(to: URL(fileURLWithPath: path))
        #expect(Set(sessions.map(\.id)).count == sessions.count)
    }
}
