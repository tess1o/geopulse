@preconcurrency import AVFoundation
import SwiftUI
import TrackerCore
import UIKit

/// Scan QR Code: reads the web UI's "Connect iPhone" code with the camera.
struct ScanCodeView: View {
    let found: (ConnectLink) -> Void

    private enum Camera { case asking, ready, denied, missing }
    @State private var camera: Camera = .asking
    @State private var wrongCode = false
    @State private var done = false

    var body: some View {
        Group {
            switch camera {
            case .asking: Color.black
            case .ready:
                CodeScanner(read: read)
                    .overlay(alignment: .bottom) {
                        Text(
                            wrongCode
                                ? "This QR code isn't from GeoPulse's Connect iPhone."
                                : "In GeoPulse on your computer: Location Sources → Connect iPhone"
                        )
                        .font(.callout)
                        .multilineTextAlignment(.center)
                        .padding(12)
                        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
                        .padding()
                    }
            case .denied:
                ContentUnavailableView {
                    Label("No Camera Access", systemImage: "camera")
                } description: {
                    Text("Allow the camera for GeoPulse, or scan the code with the Camera app.")
                } actions: {
                    Button("Open Settings") {
                        if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
                    }
                }
            case .missing:
                ContentUnavailableView("No Camera", systemImage: "camera", description: Text("This device has no camera to scan with."))
            }
        }
        .ignoresSafeArea(edges: camera == .ready ? [.horizontal, .bottom] : [])
        .navigationTitle("Scan QR Code")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            guard AVCaptureDevice.default(for: .video) != nil else {
                camera = .missing
                return
            }
            camera = await AVCaptureDevice.requestAccess(for: .video) ? .ready : .denied
        }
    }

    private func read(_ text: String) {
        guard !done else { return }
        guard let link = ConnectLink(text: text) else {
            wrongCode = true
            return
        }
        done = true
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        found(link)
    }
}

/// The camera picture; reports the text of every QR code in it.
private struct CodeScanner: UIViewRepresentable {
    let read: (String) -> Void

    func makeUIView(context: Context) -> PreviewView {
        let view = PreviewView()
        view.start(read: read)
        return view
    }

    func updateUIView(_ view: PreviewView, context: Context) {}

    static func dismantleUIView(_ view: PreviewView, coordinator: ()) { view.stop() }

    final class PreviewView: UIView, AVCaptureMetadataOutputObjectsDelegate {
        private let session = AVCaptureSession()
        /// Starting and stopping the camera blocks.
        private let queue = DispatchQueue(label: "geopulse.scanner")
        private var read: ((String) -> Void)?

        override static var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }

        func start(read: @escaping (String) -> Void) {
            self.read = read
            guard let device = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: device),
                session.canAddInput(input)
            else { return }
            let output = AVCaptureMetadataOutput()
            session.addInput(input)
            guard session.canAddOutput(output) else { return }
            session.addOutput(output)
            output.setMetadataObjectsDelegate(self, queue: .main)
            output.metadataObjectTypes = [.qr]
            if let preview = layer as? AVCaptureVideoPreviewLayer {
                preview.session = session
                preview.videoGravity = .resizeAspectFill
            }
            queue.async { [session] in session.startRunning() }
        }

        func stop() {
            read = nil
            queue.async { [session] in session.stopRunning() }
        }

        nonisolated func metadataOutput(
            _ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection
        ) {
            let text = objects.lazy.compactMap { ($0 as? AVMetadataMachineReadableCodeObject)?.stringValue }.first
            guard let text else { return }
            MainActor.assumeIsolated { read?(text) }
        }
    }
}
