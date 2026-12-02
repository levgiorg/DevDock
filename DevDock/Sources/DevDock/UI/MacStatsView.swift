import SwiftUI

struct MacStatsView: View {
    let back: () -> Void
    @State private var history: [MacStats] = []

    var body: some View {
        MacStatsDashboard(history: history, back: back)
            .task {
                let sampler = MacStatsSampler()
                history.removeAll()
                while !Task.isCancelled {
                    let sample = await sampler.sample()
                    guard !Task.isCancelled else { return }
                    if history.count == 60 { history.removeFirst() }
                    history.append(sample)
                    do { try await Task.sleep(for: .seconds(2)) } catch { return }
                }
            }
    }
}

struct MacStatsDashboard: View {
    let history: [MacStats]
    let back: () -> Void

    private var current: MacStats? { history.last }

    var body: some View {
        VStack(spacing: 0) {
            PageHeader(title: "Mac Stats", back: back).padding(.horizontal, Theme.inset).padding(.vertical, 12)
            SectionDivider()
            VStack(spacing: 8) {
                HStack(spacing: 8) {
                    card("CPU", icon: "cpu") {
                        reading(current?.cpu.map(Format.percent) ?? "—")
                        caption("All cores")
                        trend { $0.cpu } ceiling: { _ in 100 }
                    }
                    card("Memory", icon: "memorychip") {
                        reading(current?.memory.map { compact($0.used) } ?? "—")
                        caption(current?.memory.map { "of \(compact($0.total)) used" } ?? "Mac memory used")
                        meter(current?.memory?.fraction, color: Theme.portColor(at: 1))
                    }
                }
                HStack(spacing: 8) {
                    card("Disk", icon: "internaldrive") {
                        reading(current?.storage.map { ByteCountFormatter.string(fromByteCount: Int64(clamping: $0.available), countStyle: .decimal) } ?? "—")
                        caption("Available on home volume")
                        rate("Read", value: current?.disk?.incoming)
                        rate("Write", value: current?.disk?.outgoing)
                        trend { $0.disk?.combined } ceiling: { max($0, 1_000) }
                        caption("Internal drives")
                    }
                    card("Network", icon: "network") {
                        reading(current?.network.map { rateText($0.combined) } ?? "—")
                        caption("Combined throughput")
                        rate("Received", value: current?.network?.incoming)
                        rate("Sent", value: current?.network?.outgoing)
                        trend { $0.network?.combined } ceiling: { max($0, 1_000) }
                        caption("Wi-Fi and Ethernet")
                    }
                }
                card("Energy", icon: "bolt") {
                    let energy = current?.energy
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        reading(energy?.batteryPercent.map { "\($0)%" } ?? "—")
                        caption(energy?.source?.rawValue ?? "Battery status unavailable")
                        Spacer(minLength: 0)
                    }
                    if let minutes = energy?.minutesRemaining {
                        let time = Format.duration(Double(minutes) * 60)
                        caption(energy?.source == .charging ? "About \(time) to full" : "About \(time) remaining")
                    }
                    HStack(spacing: 8) {
                        caption("Thermal: \(energy?.thermalLabel ?? "—")")
                        Spacer(minLength: 4)
                        caption(energy.map { "Low Power Mode: \($0.lowPower ? "On" : "Off")" } ?? "Low Power Mode: —")
                    }
                }
            }
            .padding(12)
            SectionDivider()
            Text("Live every 2s · Up to 2 min of history")
                .font(Theme.caption)
                .foregroundStyle(Theme.text3)
                .padding(12)
        }
    }

    private func card<Content: View>(_ title: String, icon: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Label(title, systemImage: icon)
                .font(Theme.bodyMedium)
                .foregroundStyle(Theme.text1)
                .padding(.bottom, 2)
                .accessibilityAddTraits(.isHeader)
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(10)
        .background(Theme.text1.opacity(0.055), in: RoundedRectangle(cornerRadius: 9))
    }

    private func reading(_ value: String) -> some View {
        Text(value).font(.system(size: 24, weight: .medium, design: .monospaced)).foregroundStyle(Theme.text1)
            .lineLimit(1).minimumScaleFactor(0.65)
            .accessibilityLabel(value == "—" ? "Unavailable or waiting for a sample" : value)
    }

    private func caption(_ value: String) -> some View {
        Text(value).font(Theme.caption).foregroundStyle(Theme.text2).lineLimit(1)
    }

    private func rate(_ title: String, value: Double?) -> some View {
        HStack(spacing: 4) {
            caption(title)
            Spacer(minLength: 0)
            Text(value.map(rateText) ?? "—").font(Theme.monoCaption)
                .foregroundStyle(Theme.text1).lineLimit(1).minimumScaleFactor(0.75)
        }
        .accessibilityElement(children: .combine)
    }

    private func trend(_ value: (MacStats) -> Double?, ceiling: (Double) -> Double) -> some View {
        let recent = Array(history.reversed().map(value).prefix { $0 != nil }.compactMap { $0 }.reversed())
        return Sparkline(values: recent, color: Theme.portColor(at: 0), domain: 0...ceiling(recent.max() ?? 0))
            .frame(height: 18)
            .accessibilityHidden(true)
    }

    private func meter(_ fraction: Double?, color: Color) -> some View {
        GeometryReader { geometry in
            Capsule().fill(Theme.memoryTrack)
            if let fraction {
                Capsule().fill(color).frame(width: geometry.size.width * fraction)
            }
        }
        .frame(height: 5)
        .padding(.vertical, 6.5)
        .accessibilityHidden(true)
    }

    private func compact(_ value: UInt64) -> String {
        let parts = Format.total(value)
        return "\(parts.number) \(parts.unit)"
    }

    private func rateText(_ value: Double) -> String {
        if value < 1_000 { return String(format: "%.0f B/s", value) }
        if value < 1_000_000 { return String(format: "%.1f KB/s", value / 1_000) }
        if value < 1_000_000_000 { return String(format: "%.1f MB/s", value / 1_000_000) }
        return String(format: "%.1f GB/s", value / 1_000_000_000)
    }
}
