import CoreLocation
import SwiftUI
import TrackerCore

/// Plays a trip on the map: a dot moves along its path in the trip's own time, sped up (the web's trip replay).
/// Only the replay bar observes it: it changes every frame, and the screen must not redraw that often. The dot
/// moves through `MapProxy`, outside SwiftUI.
@MainActor
final class TripReplayPlayer: NSObject, ObservableObject {
    @Published private(set) var replay: TripReplay?
    /// The timeline item being replayed.
    @Published private(set) var entryId: String?
    @Published private(set) var elapsed: TimeInterval = 0
    @Published private(set) var playing = false
    @Published var speed = TripReplay.defaultSpeed
    /// The camera follows the dot.
    @Published var follow = true {
        didSet { if follow { show() } }
    }
    var proxy: MapProxy?
    private var link: CADisplayLink?
    private var lastFrame: CFTimeInterval?

    func start(_ replay: TripReplay, entryId: String) {
        stop()
        self.replay = replay
        self.entryId = entryId
        elapsed = 0
        show()
        play()
    }

    func play() {
        guard let replay, !playing else { return }
        if elapsed >= replay.duration { elapsed = 0 }
        playing = true
        lastFrame = nil
        let link = CADisplayLink(target: self, selector: #selector(tick(_:)))
        link.add(to: .main, forMode: .common)
        self.link = link
    }

    func pause() {
        playing = false
        link?.invalidate()
        link = nil
        lastFrame = nil
    }

    func stop() {
        pause()
        replay = nil
        entryId = nil
        proxy?.setReplay(nil)
        proxy?.endReplay()
    }

    /// The slider: jump to a moment of the trip.
    func seek(_ seconds: TimeInterval) {
        guard let replay else { return }
        elapsed = min(max(seconds, 0), replay.duration)
        show()
    }

    @objc private func tick(_ link: CADisplayLink) {
        guard let replay else { return pause() }
        if let lastFrame {
            elapsed = replay.advance(elapsed, by: link.timestamp - lastFrame, speed: speed)
        }
        lastFrame = link.timestamp
        show()
        if elapsed >= replay.duration { pause() }
    }

    private func show() {
        guard let replay else { return }
        let position = replay.position(at: elapsed)
        let coordinate = CLLocationCoordinate2D(latitude: position.latitude, longitude: position.longitude)
        proxy?.setReplay(coordinate)
        if follow { proxy?.follow(coordinate) }
    }
}

/// The replay's controls in the trip card: play or pause, where it is, how fast, and whether the map follows.
struct TripReplayBar: View {
    @ObservedObject var player: TripReplayPlayer
    let entryId: String
    let calendar: Calendar

    var body: some View {
        if player.entryId == entryId, let replay = player.replay {
            VStack(spacing: 6) {
                HStack(spacing: 10) {
                    Button {
                        player.playing ? player.pause() : player.play()
                    } label: {
                        Image(systemName: player.playing ? "pause.fill" : "play.fill")
                            .font(.body.weight(.semibold))
                            .foregroundStyle(.white)
                            .frame(width: 40, height: 40)
                            .background(Circle().fill(Color.accentColor))
                            .contentTransition(.symbolEffect(.replace))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(player.playing ? "Pause" : "Play")
                    VStack(alignment: .leading, spacing: 0) {
                        Text(
                            Formatting.preferences.time(
                                replay.position(at: player.elapsed).time,
                                in: calendar.timeZone, seconds: true)
                        )
                        .font(.subheadline.weight(.semibold).monospacedDigit())
                        Text("\(TripReplay.clock(player.elapsed)) / \(TripReplay.clock(replay.duration))")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(Color(.secondaryLabel))
                    }
                    .lineLimit(1)
                    .fixedSize()
                    Spacer(minLength: 4)
                    Menu {
                        Picker("Speed", selection: $player.speed) {
                            ForEach(TripReplay.speeds, id: \.self) { Text("\($0)×").tag($0) }
                        }
                    } label: {
                        Text("\(player.speed)×").monospacedDigit().fixedSize()
                    }
                    .buttonStyle(.bordered)
                    .accessibilityLabel("Speed \(player.speed) times")
                    Toggle(isOn: $player.follow) {
                        Image(systemName: "scope")
                    }
                    .toggleStyle(.button)
                    .accessibilityLabel("Follow on Map")
                    Button {
                        player.stop()
                    } label: {
                        Image(systemName: "xmark")
                    }
                    .buttonStyle(.bordered)
                    .accessibilityLabel("Stop Replay")
                }
                .controlSize(.small)
                Slider(value: Binding(get: { player.elapsed }, set: { player.seek($0) }), in: 0...replay.duration)
                    .accessibilityLabel("Position in Trip")
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
        }
    }
}
