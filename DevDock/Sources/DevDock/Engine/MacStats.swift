import Darwin
import Foundation
import IOKit
import IOKit.ps

struct MacStats: Sendable {
    struct Capacity: Sendable {
        let used: UInt64
        let total: UInt64

        var available: UInt64 { total - used }
        var fraction: Double { total > 0 ? Double(used) / Double(total) : 0 }
    }

    struct Rates: Sendable, Equatable {
        let incoming: Double
        let outgoing: Double

        var combined: Double { incoming + outgoing }
    }

    struct Energy: Sendable {
        enum Source: String, Sendable {
            case battery = "On battery"
            case charging = "Charging"
            case adapter = "Plugged in"
        }

        let source: Source?
        let batteryPercent: Int?
        let minutesRemaining: Int?
        let lowPower: Bool
        let thermalState: ProcessInfo.ThermalState

        var thermalLabel: String {
            switch thermalState {
            case .nominal: return "Normal"
            case .fair: return "Elevated"
            case .serious: return "High"
            case .critical: return "Critical"
            @unknown default: return "Unavailable"
            }
        }
    }

    let cpu: Double?
    let memory: Capacity?
    let storage: Capacity?
    let disk: Rates?
    let network: Rates?
    let energy: Energy
}

struct IOByteCounters: Equatable {
    let incoming: UInt64
    let outgoing: UInt64
}

/// Match counters by source so plugging in a device or resetting an interface
/// can't turn its lifetime byte count into a spike.
struct IORateSampler {
    private var previous: (counters: [UInt64: IOByteCounters], time: ContinuousClock.Instant)?

    mutating func sample(_ counters: [UInt64: IOByteCounters]?, at time: ContinuousClock.Instant) -> MacStats.Rates? {
        let last = previous
        previous = counters.map { ($0, time) }
        guard let last, let counters else { return nil }
        let interval = last.time.duration(to: time)
        guard interval > .zero, interval <= .seconds(8) else { return nil }
        let parts = interval.components
        let seconds = Double(parts.seconds) + Double(parts.attoseconds) / 1e18
        if counters.isEmpty && last.counters.isEmpty { return MacStats.Rates(incoming: 0, outgoing: 0) }

        var incoming = 0.0
        var outgoing = 0.0
        var comparable = false
        for (id, current) in counters {
            guard let before = last.counters[id],
                  current.incoming >= before.incoming, current.outgoing >= before.outgoing else { continue }
            comparable = true
            incoming += Double(current.incoming - before.incoming)
            outgoing += Double(current.outgoing - before.outgoing)
        }
        return comparable ? MacStats.Rates(incoming: incoming / seconds, outgoing: outgoing / seconds) : nil
    }
}

/// A sampler belongs to one open Stats page. It runs off the main actor and
/// does not depend on the dev server scan or start any subprocesses.
actor MacStatsSampler {
    private let cpu = SystemCPUSampler()
    private var disk = IORateSampler()
    private var network = IORateSampler()
    private var lastCPUAt: ContinuousClock.Instant?

    func sample() -> MacStats {
        let now = ContinuousClock.now
        let cpuValue = cpu.sample()
        let recent = lastCPUAt.map { $0.duration(to: now) <= .seconds(8) } ?? false
        lastCPUAt = now
        let memory = ProcessInspector.systemMemory().map { MacStats.Capacity(used: $0.used, total: $0.total) }
        return MacStats(cpu: recent ? cpuValue : nil, memory: memory, storage: Self.homeVolume(),
                        disk: disk.sample(Self.internalDiskCounters(), at: now),
                        network: network.sample(Self.networkCounters(), at: now), energy: Self.energy())
    }

    private static func homeVolume() -> MacStats.Capacity? {
        let home = FileManager.default.homeDirectoryForCurrentUser
        guard let values = try? home.resourceValues(forKeys: [.volumeTotalCapacityKey, .volumeAvailableCapacityKey]),
              let total = values.volumeTotalCapacity, total > 0,
              let free = values.volumeAvailableCapacity, free >= 0 else { return nil }
        return MacStats.Capacity(used: UInt64(total - min(total, free)), total: UInt64(total))
    }

    private static func energy() -> MacStats.Energy {
        let info = ProcessInfo.processInfo
        var source: MacStats.Energy.Source?
        var percent: Int?
        var minutes: Int?
        if let snapshot = IOPSCopyPowerSourcesInfo()?.takeRetainedValue(),
           let sources = IOPSCopyPowerSourcesList(snapshot)?.takeRetainedValue() as? [CFTypeRef] {
            for item in sources {
                guard let battery = IOPSGetPowerSourceDescription(snapshot, item)?.takeUnretainedValue() as? [String: Any],
                      battery[kIOPSTypeKey] as? String == kIOPSInternalBatteryType,
                      battery[kIOPSIsPresentKey] as? Bool != false else { continue }
                switch battery[kIOPSPowerSourceStateKey] as? String {
                case kIOPSBatteryPowerValue: source = .battery
                case kIOPSACPowerValue: source = battery[kIOPSIsChargingKey] as? Bool == true ? .charging : .adapter
                default: break
                }
                if let current = battery[kIOPSCurrentCapacityKey] as? Int,
                   let maximum = battery[kIOPSMaxCapacityKey] as? Int, current >= 0, maximum > 0 {
                    percent = Int((Double(min(current, maximum)) / Double(maximum) * 100).rounded())
                }
                if source == .battery {
                    minutes = battery[kIOPSTimeToEmptyKey] as? Int
                } else if source == .charging {
                    minutes = battery[kIOPSTimeToFullChargeKey] as? Int
                }
                if let estimate = minutes, estimate <= 0 { minutes = nil }
                break
            }
        }
        return MacStats.Energy(source: source, batteryPercent: percent, minutesRemaining: minutes,
                               lowPower: info.isLowPowerModeEnabled, thermalState: info.thermalState)
    }

    private static func internalDiskCounters() -> [UInt64: IOByteCounters]? {
        var iterator: io_iterator_t = 0
        guard IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("IOBlockStorageDriver"), &iterator) == KERN_SUCCESS else {
            return nil
        }
        defer { IOObjectRelease(iterator) }
        var result: [UInt64: IOByteCounters] = [:]
        while case let driver = IOIteratorNext(iterator), driver != 0 {
            defer { IOObjectRelease(driver) }
            var parent: io_registry_entry_t = 0
            guard IORegistryEntryGetParentEntry(driver, kIOServicePlane, &parent) == KERN_SUCCESS else { continue }
            defer { IOObjectRelease(parent) }
            // Filter physical internal drives so virtual or external disk I/O
            // doesn't get counted alongside the internal storage it may use.
            guard let properties = registryDictionary(parent, key: "Protocol Characteristics"),
                  properties["Physical Interconnect Location"] as? String == "Internal",
                  let stats = registryDictionary(driver, key: "Statistics"),
                  let read = stats["Bytes (Read)"], let written = stats["Bytes (Write)"],
                  let incoming = read as? UInt64, let outgoing = written as? UInt64 else { continue }
            var id: UInt64 = 0
            guard IORegistryEntryGetRegistryEntryID(driver, &id) == KERN_SUCCESS else { continue }
            result[id] = IOByteCounters(incoming: incoming, outgoing: outgoing)
        }
        return result.isEmpty ? nil : result
    }

    private static func registryDictionary(_ entry: io_registry_entry_t, key: String) -> [String: Any]? {
        IORegistryEntryCreateCFProperty(entry, key as CFString, kCFAllocatorDefault, 0)?.takeRetainedValue() as? [String: Any]
    }

    private static func networkCounters() -> [UInt64: IOByteCounters]? {
        var mib: [Int32] = [CTL_NET, PF_ROUTE, 0, 0, NET_RT_IFLIST2, 0]
        var length = 0
        guard sysctl(&mib, u_int(mib.count), nil, &length, nil, 0) == 0,
              (1...1_048_576).contains(length) else { return nil }
        var buffer = Data(count: length)
        let result = buffer.withUnsafeMutableBytes { sysctl(&mib, u_int(mib.count), $0.baseAddress, &length, nil, 0) }
        guard result == 0, length <= buffer.count else { return nil }
        return buffer.withUnsafeBytes { bytes in
            var counters: [UInt64: IOByteCounters] = [:]
            var offset = 0
            while offset < length {
                guard length - offset >= 4 else { return nil }
                let size = Int(bytes.loadUnaligned(fromByteOffset: offset, as: UInt16.self))
                guard size >= 4, size <= length - offset else { return nil }
                defer { offset += size }
                guard bytes[offset + 2] == UInt8(RTM_VERSION), bytes[offset + 3] == UInt8(RTM_IFINFO2),
                      size >= MemoryLayout<if_msghdr2>.size else { continue }
                let header = bytes.loadUnaligned(fromByteOffset: offset, as: if_msghdr2.self)
                guard header.ifm_flags & IFF_UP != 0 else { continue }
                var name = [CChar](repeating: 0, count: Int(IFNAMSIZ))
                guard if_indextoname(UInt32(header.ifm_index), &name) != nil else { continue }
                // enN interfaces cover Ethernet and Wi-Fi, excluding loopback,
                // VPN tunnels and peer-to-peer wireless interfaces.
                let interface = name.prefix { $0 != 0 }
                guard interface.starts(with: [101, 110]), interface.count > 2,
                      interface.dropFirst(2).allSatisfy({ (48...57).contains($0) }) else { continue }
                counters[UInt64(header.ifm_index)] = IOByteCounters(incoming: header.ifm_data.ifi_ibytes,
                                                                   outgoing: header.ifm_data.ifi_obytes)
            }
            return counters
        }
    }
}
