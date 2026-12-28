import SwiftUI
import TrackerCore

/// A panel over the map that snaps to three heights, like Maps. Drag the header to resize; the content
/// scrolls on its own. Unlike a system sheet it keeps the tab bar visible.
struct BottomPanel<Header: View, Content: View>: View {
    @Binding var detent: PanelDetent
    let availableHeight: CGFloat
    @ViewBuilder var header: Header
    @ViewBuilder var content: Content
    @GestureState private var drag: CGFloat = 0

    var body: some View {
        let minimum = PanelDetent.height(.collapsed, in: availableHeight)
        let maximum = PanelDetent.height(.full, in: availableHeight)
        let height = min(maximum, max(minimum, PanelDetent.height(detent, in: availableHeight) - drag))

        VStack(spacing: 0) {
            VStack(spacing: 10) {
                Capsule()
                    .fill(Color.secondary.opacity(0.45))
                    .frame(width: 36, height: 5)
                    .padding(.top, 8)
                header
                    .padding(.horizontal)
                    .padding(.bottom, 8)
            }
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
            .gesture(
                DragGesture()
                    .updating($drag) { value, state, _ in state = value.translation.height }
                    .onEnded { value in
                        let target = PanelDetent.height(detent, in: availableHeight) - value.predictedEndTranslation.height
                        detent =
                            PanelDetent.allCases.min {
                                abs(PanelDetent.height($0, in: availableHeight) - target)
                                    < abs(PanelDetent.height($1, in: availableHeight) - target)
                            } ?? detent
                    }
            )
            .onTapGesture {
                detent = detent == .collapsed ? .half : (detent == .half ? .full : .half)
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel("Timeline panel")
            .accessibilityValue(detent == .collapsed ? "Collapsed" : detent == .half ? "Half height" : "Full height")
            .accessibilityAdjustableAction { direction in
                switch direction {
                case .increment: detent = detent == .collapsed ? .half : .full
                case .decrement: detent = detent == .full ? .half : .collapsed
                @unknown default: break
                }
            }

            Divider()
            content
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(height: height, alignment: .top)
        // The background continues under the tab bar, so no map shows between the panel and the tab bar.
        .background {
            UnevenRoundedRectangle(topLeadingRadius: 16, topTrailingRadius: 16)
                .fill(.regularMaterial)
                .ignoresSafeArea(edges: .bottom)
        }
        .shadow(color: .black.opacity(0.15), radius: 8, y: -2)
        .animation(.spring(response: 0.35, dampingFraction: 0.85), value: detent)
    }
}
