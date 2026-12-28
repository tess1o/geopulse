import MapKit
import SwiftUI
import TrackerCore

/// The points stored on this phone for one day, straight from the local queue (works offline): Tracking's
/// "Points on this phone". The server's points are on the Timeline and in GPS Points.
struct TodayMapView: View {
    @EnvironmentObject private var tracker: TrackerController
    @State private var day = Calendar.current.startOfDay(for: Date())
    @State private var points: [StoredPoint] = []
    @State private var position: MapCameraPosition = .automatic

    var body: some View {
        NavigationStack {
            Map(position: $position) {
                MapPolyline(coordinates: points.map(\.coordinate))
                    .stroke(.blue, lineWidth: 3)
                ForEach(heartbeats, id: \.id) { point in
                    Annotation("", coordinate: point.coordinate) {
                        Circle().fill(.orange).frame(width: 8, height: 8)
                    }
                }
                if let last = points.last {
                    Annotation("Last", coordinate: last.coordinate) {
                        Circle().fill(.red).frame(width: 12, height: 12)
                    }
                }
            }
            .overlay(alignment: .bottom) {
                Text(
                    "\(points.count) points · \(points.filter { $0.trigger == .heartbeat }.count) heartbeats · "
                        + "\(points.filter { $0.uploadedAt == nil }.count) not uploaded"
                )
                .font(.footnote)
                .padding(8)
                .background(.regularMaterial, in: Capsule())
                .padding(.bottom, 8)
            }
            .navigationTitle(day.formatted(date: .abbreviated, time: .omitted))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Previous day", systemImage: "chevron.left") { shift(-1) }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Next day", systemImage: "chevron.right") { shift(1) }
                        .disabled(day >= Calendar.current.startOfDay(for: Date()))
                }
            }
            .onAppear(perform: reload)
        }
    }

    /// At most 500 heartbeat markers, to keep the map light.
    private var heartbeats: [StoredPoint] {
        Array(points.filter { $0.trigger == .heartbeat }.suffix(500))
    }

    private func shift(_ days: Int) {
        day = Calendar.current.date(byAdding: .day, value: days, to: day) ?? day
        reload()
    }

    private func reload() {
        let end = Calendar.current.date(byAdding: .day, value: 1, to: day) ?? day
        points = tracker.store.points(from: day, to: end)
        position = .automatic
    }
}

extension StoredPoint {
    var coordinate: CLLocationCoordinate2D {
        CLLocationCoordinate2D(latitude: fix.latitude, longitude: fix.longitude)
    }
}
