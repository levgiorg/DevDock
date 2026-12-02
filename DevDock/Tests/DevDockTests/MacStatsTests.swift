import Foundation
import Testing
@testable import DevDock

struct MacStatsTests {
    @Test func ratesUseElapsedTimeAndIgnoreNewOrResetCounters() {
        var sampler = IORateSampler()
        let start = ContinuousClock.now
        #expect(sampler.sample([1: .init(incoming: 100, outgoing: 200), 2: .init(incoming: 800, outgoing: 900)], at: start) == nil)

        let rates = sampler.sample([
            1: .init(incoming: 300, outgoing: 500),
            2: .init(incoming: 500, outgoing: 1_000),
            3: .init(incoming: 100_000, outgoing: 100_000),
        ], at: start.advanced(by: .milliseconds(2500)))

        #expect(rates == MacStats.Rates(incoming: 80, outgoing: 120))
        #expect(sampler.sample([1: .init(incoming: 500, outgoing: 900)], at: start.advanced(by: .seconds(20))) == nil)
        #expect(sampler.sample(nil, at: start.advanced(by: .seconds(22))) == nil)
        #expect(sampler.sample([1: .init(incoming: 600, outgoing: 1000)], at: start.advanced(by: .seconds(24))) == nil)
    }

    @Test func inactiveInterfacesAndMissingMeasurementsAreDistinct() {
        var sampler = IORateSampler()
        let start = ContinuousClock.now
        #expect(sampler.sample([:], at: start) == nil)
        #expect(sampler.sample([:], at: start.advanced(by: .seconds(2))) == MacStats.Rates(incoming: 0, outgoing: 0))
        #expect(sampler.sample(nil, at: start.advanced(by: .seconds(4))) == nil)
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["DEVDOCK_STATS_EVIDENCE"] != nil))
    func liveMacStats() async throws {
        let sampler = MacStatsSampler()
        let first = await sampler.sample()
        #expect(first.cpu == nil && first.disk == nil && first.network == nil)
        try await Task.sleep(for: .seconds(2))
        let stats = await sampler.sample()
        let cpu = try #require(stats.cpu)
        let memory = try #require(stats.memory)
        let storage = try #require(stats.storage)
        let network = try #require(stats.network)
        #expect((0...100).contains(cpu))
        #expect((0...1).contains(memory.fraction))
        #expect(storage.total > 0 && storage.available <= storage.total)
        #expect(network.incoming >= 0 && network.outgoing >= 0)
        print("Mac Stats live: CPU & RAM available; disk I/O \(stats.disk != nil); battery \(stats.energy.batteryPercent != nil); power source \(stats.energy.source?.rawValue ?? "unavailable")")
        if let folder = ProcessInfo.processInfo.environment["DEVDOCK_STATS_EVIDENCE"] {
            try await LayoutTests.renderStats([first, stats], in: folder, named: "mac-stats-live")
        }
    }
}
