import SwiftUI
import TrackerCore

/// Loads Immich images through GeoPulse with the session (the server fetches them from Immich), keeps
/// them in memory, and shares one download between everyone waiting for the same image.
@MainActor
final class PhotoLoader {
    static let shared = PhotoLoader()

    private let cache: NSCache<NSString, UIImage> = {
        let cache = NSCache<NSString, UIImage>()
        cache.totalCostLimit = 120 * 1024 * 1024
        return cache
    }()
    private var running: [String: Task<UIImage?, Never>] = [:]
    /// Bumped on sign-out or account change: a download for the old account is not kept.
    private var generation = 0

    func cachedThumbnail(_ path: String) -> UIImage? { cache.object(forKey: path as NSString) }

    func thumbnail(_ path: String) async -> UIImage? { await image(path) }

    func image(_ path: String) async -> UIImage? {
        if let cached = cache.object(forKey: path as NSString) { return cached }
        if let task = running[path] { return await task.value }
        let started = generation
        let task = Task<UIImage?, Never> {
            guard let client = AccountModel.shared.client,
                let data = try? await client.photoData(path: path),
                let image = UIImage(data: data)
            else { return nil }
            return await image.byPreparingForDisplay() ?? image
        }
        running[path] = task
        let image = await task.value
        running[path] = nil
        if let image, generation == started {
            cache.setObject(
                image, forKey: path as NSString,
                cost: Int(image.size.width * image.size.height * image.scale * image.scale * 4))
        }
        return generation == started ? image : nil
    }

    func clear() {
        generation += 1
        for task in running.values { task.cancel() }
        running = [:]
        cache.removeAllObjects()
    }
}

/// A square, aspect-filled thumbnail that loads itself.
struct PhotoThumbnail: View {
    let photo: ImmichPhoto
    var size: CGFloat = 76
    @State private var image: UIImage?

    var body: some View {
        ZStack {
            Color(.tertiarySystemFill)
            if let image {
                Image(uiImage: image).resizable().scaledToFill()
            } else {
                Image(systemName: "photo").foregroundStyle(Color(.tertiaryLabel))
            }
        }
        .frame(width: size, height: size)
        .clipShape(RoundedRectangle(cornerRadius: 10))
        .contentShape(RoundedRectangle(cornerRadius: 10))
        .task(id: photo.id) {
            guard let path = photo.thumbnailUrl else { return }
            image = PhotoLoader.shared.cachedThumbnail(path)
            if image == nil { image = await PhotoLoader.shared.thumbnail(path) }
        }
    }
}

/// "Photos · 3" and a row of thumbnails, in a stay's or trip's card.
struct PhotoStrip: View {
    let photos: [ImmichPhoto]
    var onOpen: (Int) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(photos.count == 1 ? "1 Photo" : "\(photos.count) Photos")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color(.secondaryLabel))
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(spacing: 8) {
                    ForEach(Array(photos.enumerated()), id: \.element.id) { index, photo in
                        Button {
                            onOpen(index)
                        } label: {
                            PhotoThumbnail(photo: photo)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Photo \(index + 1) of \(photos.count)")
                    }
                }
            }
            .scrollClipDisabled()
        }
    }
}

/// What the full-screen viewer shows: some photos, starting at one.
struct PhotoViewerItem: Identifiable {
    let id = UUID()
    let photos: [ImmichPhoto]
    let start: Int
}

/// Full-screen photos, like Photos: swipe between them, pinch or double-tap to zoom, tap to hide the bars,
/// swipe down to close. Share sends the original.
struct PhotoViewer: View {
    let item: PhotoViewerItem
    let calendar: Calendar
    @Environment(\.dismiss) private var dismiss
    @State private var index = 0
    @State private var chrome = true
    @State private var dragOffset: CGFloat = 0
    @State private var zoomed = false
    @State private var sharing: URL?
    @State private var shareError: String?
    @State private var preparingShare = false

    var body: some View {
        ZStack {
            Color.black
                .opacity(1 - min(0.6, abs(dragOffset) / 400))
                .ignoresSafeArea()
            TabView(selection: $index) {
                ForEach(Array(item.photos.enumerated()), id: \.element.id) { offset, photo in
                    ZoomablePhoto(photo: photo, zoomed: $zoomed, onTap: { withAnimation(.easeInOut(duration: 0.2)) { chrome.toggle() } })
                        .tag(offset)
                        .ignoresSafeArea()
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
            .ignoresSafeArea()
            .offset(y: dragOffset)
            .simultaneousGesture(
                DragGesture(minimumDistance: 20)
                    .onChanged { value in
                        guard !zoomed, abs(value.translation.height) > abs(value.translation.width) else { return }
                        dragOffset = value.translation.height
                    }
                    .onEnded { value in
                        guard !zoomed else { return }
                        if abs(value.translation.height) > 120 || abs(value.predictedEndTranslation.height) > 300 {
                            dismiss()
                        } else {
                            withAnimation(.spring(response: 0.3)) { dragOffset = 0 }
                        }
                    }
            )
            if chrome && dragOffset == 0 { bars }
        }
        .statusBarHidden(!chrome)
        .onAppear { index = min(max(0, item.start), item.photos.count - 1) }
        .shareSheet($sharing)
        .alert("Couldn't share the photo", isPresented: Binding(get: { shareError != nil }, set: { if !$0 { shareError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(shareError ?? "")
        }
    }

    private var photo: ImmichPhoto? { item.photos.indices.contains(index) ? item.photos[index] : nil }

    private var bars: some View {
        VStack {
            HStack(alignment: .center) {
                CircleIconButton(icon: "xmark", label: "Close") { dismiss() }
                Spacer()
                VStack(spacing: 2) {
                    if let photo {
                        Text(Formatting.dayAndTime(photo.takenAt, in: calendar)).font(.subheadline.weight(.semibold))
                    }
                    if item.photos.count > 1 {
                        Text("\(index + 1) of \(item.photos.count)").font(.caption).monospacedDigit()
                    }
                }
                .foregroundStyle(.white)
                .shadow(color: .black.opacity(0.6), radius: 3)
                Spacer()
                if preparingShare {
                    ProgressView().tint(.white).frame(width: 44, height: 44)
                } else {
                    CircleIconButton(icon: "square.and.arrow.up", label: "Share") { share() }
                        .disabled(photo?.downloadUrl == nil)
                }
            }
            .padding(.horizontal)
            Spacer()
        }
        .transition(.opacity)
    }

    /// Downloads the original into a temporary file for the share sheet.
    private func share() {
        guard let photo, let path = photo.downloadUrl ?? photo.previewUrl else { return }
        preparingShare = true
        Task {
            defer { preparingShare = false }
            do {
                guard let client = AccountModel.shared.client else { throw APIError.signedOut }
                let data = try await client.photoData(path: path)
                let name = photo.originalFileName.map { ($0 as NSString).lastPathComponent } ?? "photo-\(photo.id).jpg"
                let url = FileManager.default.temporaryDirectory.appendingPathComponent(name)
                try data.write(to: url, options: .atomic)
                sharing = url
            } catch {
                shareError = error.localizedDescription
            }
        }
    }
}

/// A round button on a photo: readable over any picture.
private struct CircleIconButton: View {
    let icon: String
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(.white)
                .frame(width: 40, height: 40)
                .background(.ultraThinMaterial.opacity(0.9), in: Circle())
                .environment(\.colorScheme, .dark)
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// One photo: the thumbnail at once, then the preview; pinch and double-tap zoom.
private struct ZoomablePhoto: View {
    let photo: ImmichPhoto
    @Binding var zoomed: Bool
    var onTap: () -> Void
    @State private var image: UIImage?
    @State private var failed = false

    var body: some View {
        ZStack {
            ZoomableImageView(image: image, zoomed: $zoomed, onTap: onTap)
            if image == nil && !failed { ProgressView().tint(.white) }
            if failed && image == nil {
                Label("Couldn't load the photo", systemImage: "exclamationmark.triangle").foregroundStyle(.white)
            }
        }
        .task(id: photo.id) {
            if let path = photo.thumbnailUrl { image = PhotoLoader.shared.cachedThumbnail(path) }
            if let path = photo.previewUrl, let preview = await PhotoLoader.shared.image(path) {
                image = preview
            } else if image == nil, let path = photo.thumbnailUrl {
                image = await PhotoLoader.shared.thumbnail(path)
            }
            failed = image == nil
        }
    }
}

/// A `UIScrollView` zoom: pinch, double-tap to zoom in and out, single tap for the bars.
private struct ZoomableImageView: UIViewRepresentable {
    let image: UIImage?
    @Binding var zoomed: Bool
    var onTap: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> UIScrollView {
        let scroll = UIScrollView()
        scroll.delegate = context.coordinator
        scroll.minimumZoomScale = 1
        scroll.maximumZoomScale = 4
        scroll.showsHorizontalScrollIndicator = false
        scroll.showsVerticalScrollIndicator = false
        scroll.contentInsetAdjustmentBehavior = .never
        scroll.backgroundColor = .clear
        let imageView = UIImageView()
        imageView.contentMode = .scaleAspectFit
        imageView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        scroll.addSubview(imageView)
        context.coordinator.imageView = imageView
        let double = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.doubleTapped(_:)))
        double.numberOfTapsRequired = 2
        scroll.addGestureRecognizer(double)
        let single = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped))
        single.require(toFail: double)
        scroll.addGestureRecognizer(single)
        return scroll
    }

    func updateUIView(_ scroll: UIScrollView, context: Context) {
        context.coordinator.parent = self
        if context.coordinator.imageView?.image !== image { context.coordinator.imageView?.image = image }
        if scroll.zoomScale == 1 { context.coordinator.imageView?.frame = scroll.bounds }
    }

    final class Coordinator: NSObject, UIScrollViewDelegate {
        var parent: ZoomableImageView
        weak var imageView: UIImageView?

        init(_ parent: ZoomableImageView) { self.parent = parent }

        func viewForZooming(in scrollView: UIScrollView) -> UIView? { imageView }

        func scrollViewDidZoom(_ scrollView: UIScrollView) {
            let zoomed = scrollView.zoomScale > 1.01
            if parent.zoomed != zoomed { parent.zoomed = zoomed }
        }

        @objc func tapped() { parent.onTap() }

        @objc func doubleTapped(_ gesture: UITapGestureRecognizer) {
            guard let scroll = gesture.view as? UIScrollView else { return }
            if scroll.zoomScale > 1.01 {
                scroll.setZoomScale(1, animated: true)
            } else {
                let point = gesture.location(in: imageView)
                let size = CGSize(width: scroll.bounds.width / 2.5, height: scroll.bounds.height / 2.5)
                scroll.zoom(
                    to: CGRect(
                        x: point.x - size.width / 2, y: point.y - size.height / 2,
                        width: size.width, height: size.height), animated: true)
            }
        }
    }
}
