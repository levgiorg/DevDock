import Foundation

/// Display-only history. Never retain a PID, launch command, arguments or session
/// credentials, and never pass an entry to process-control code. Kept in memory.
struct StoppedHost: Identifiable, Equatable {
    let port: Int
    let name: String
    let context: String
    let stoppedAt: Date

    var id: String { "\(port):\(name):\(context)" }

    static func record(previous: [Server], current: [Server], history: [StoppedHost], at date: Date) -> [StoppedHost] {
        let identities = Set(current.map(\.identityKey))
        let ended = previous.filter { $0.container == nil && !identities.contains($0.identityKey) }.map {
            StoppedHost(port: $0.port, name: $0.listTitle, context: $0.project.name, stoppedAt: date)
        }
        var seen = Set<String>()
        return Array((ended + history).sorted { $0.stoppedAt > $1.stoppedAt }.filter { seen.insert($0.id).inserted }.prefix(100))
    }
}
