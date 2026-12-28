import MapLibre
import SwiftUI
import TrackerCore

/// The images of the map's pins and badges (stays, clusters, notes, photos, favorites, people, weather), drawn
/// once per look and registered with the style by the coordinator.
extension GeoPulseMapView.Coordinator {
    /// A disc with the initials and a white ring, the name in a pill under it; empty space above keeps the disc
    /// in the image's middle.
    static func personImage(_ person: MapContent.Person, traits: UITraitCollection) -> UIImage {
        let disc: CGFloat = person.selected ? 46 : 38
        let ring: CGFloat = person.selected ? 4 : 3
        let initialsAttributes: [NSAttributedString.Key: Any] = [
            .font: UIFont.systemFont(ofSize: person.selected ? 17 : 14, weight: .bold), .foregroundColor: UIColor.white
        ]
        let labelAttributes: [NSAttributedString.Key: Any] = [
            .font: UIFont.systemFont(ofSize: 12, weight: .semibold), .foregroundColor: UIColor.label.resolvedColor(with: traits)
        ]
        let shown = person.name.count > 22 ? String(person.name.prefix(21)) + "…" : person.name
        let label = shown as NSString
        let labelSize = label.size(withAttributes: labelAttributes)
        let pill = CGSize(width: labelSize.width + 14, height: 20)
        let gap: CGFloat = 3
        let width = max(disc + 4, pill.width + 2)
        let height = (pill.height + gap) * 2 + disc
        return UIGraphicsImageRenderer(size: CGSize(width: width, height: height)).image { context in
            if person.stale { context.cgContext.setAlpha(0.6) }
            let discRect = CGRect(x: (width - disc) / 2, y: pill.height + gap, width: disc, height: disc)
            let circle = UIBezierPath(ovalIn: discRect.insetBy(dx: ring / 2, dy: ring / 2))
            UIColor(hex: person.color).setFill()
            circle.fill()
            (person.selected ? UIColor.systemOrange : UIColor.white).setStroke()
            circle.lineWidth = ring
            circle.stroke()
            let initials = person.initials as NSString
            let size = initials.size(withAttributes: initialsAttributes)
            initials.draw(
                at: CGPoint(x: discRect.midX - size.width / 2, y: discRect.midY - size.height / 2),
                withAttributes: initialsAttributes)
            let pillRect = CGRect(x: (width - pill.width) / 2, y: discRect.maxY + gap, width: pill.width, height: pill.height)
            let shape = UIBezierPath(roundedRect: pillRect, cornerRadius: pill.height / 2)
            UIColor.systemBackground.resolvedColor(with: traits).withAlphaComponent(0.92).setFill()
            shape.fill()
            UIColor.separator.resolvedColor(with: traits).setStroke()
            shape.lineWidth = 0.5
            shape.stroke()
            label.draw(
                at: CGPoint(x: pillRect.midX - labelSize.width / 2, y: pillRect.midY - labelSize.height / 2),
                withAttributes: labelAttributes)
        }
    }
    /// A teal disc with the number of visits, unlike a stay's blue number, so it reads as "zoom in".
    static func clusterImage(count: Int) -> UIImage {
        let text = (count > 999 ? "999+" : "\(count)") as NSString
        let attributes: [NSAttributedString.Key: Any] = [
            .font: UIFont.systemFont(ofSize: 14, weight: .bold),
            .foregroundColor: UIColor.white
        ]
        let textSize = text.size(withAttributes: attributes)
        let side = max(34, textSize.width + 18)
        return UIGraphicsImageRenderer(size: CGSize(width: side, height: 34)).image { context in
            let rect = CGRect(x: 1.5, y: 1.5, width: side - 3, height: 31)
            let shape = UIBezierPath(roundedRect: rect, cornerRadius: rect.height / 2)
            context.cgContext.saveGState()
            shape.addClip()
            let colors =
                [
                    UIColor(red: 0.06, green: 0.46, blue: 0.43, alpha: 1).cgColor,
                    UIColor(red: 0.05, green: 0.65, blue: 0.64, alpha: 1).cgColor
                ] as CFArray
            if let gradient = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: colors, locations: [0, 1]) {
                context.cgContext.drawLinearGradient(
                    gradient, start: rect.origin,
                    end: CGPoint(x: rect.maxX, y: rect.maxY), options: [])
            }
            context.cgContext.restoreGState()
            UIColor.white.setStroke()
            shape.lineWidth = 2.5
            shape.stroke()
            text.draw(at: CGPoint(x: (side - textSize.width) / 2, y: (34 - textSize.height) / 2), withAttributes: attributes)
        }
    }
    /// A violet disc with a note symbol, and the number of notes when several share it.
    static func noteImage(count: Int) -> UIImage {
        let size: CGFloat = 30
        let canvas = CGSize(width: size + 12, height: size + 8)
        return UIGraphicsImageRenderer(size: canvas).image { _ in
            let disc = CGRect(x: 6, y: 6, width: size - 2, height: size - 2)
            let circle = UIBezierPath(ovalIn: disc)
            UIColor(red: 0.49, green: 0.23, blue: 0.93, alpha: 1).setFill()
            circle.fill()
            UIColor.white.setStroke()
            circle.lineWidth = 2
            circle.stroke()
            let symbol = UIImage(
                systemName: "note.text",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .bold))?
                .withTintColor(.white, renderingMode: .alwaysOriginal)
            symbol?.draw(at: CGPoint(x: disc.midX - (symbol?.size.width ?? 0) / 2, y: disc.midY - (symbol?.size.height ?? 0) / 2))
            guard count > 1 else { return }
            let text = (count > 99 ? "99+" : "\(count)") as NSString
            let attributes: [NSAttributedString.Key: Any] = [
                .font: UIFont.systemFont(ofSize: 11, weight: .bold),
                .foregroundColor: UIColor.white
            ]
            let textSize = text.size(withAttributes: attributes)
            let width = max(17, textSize.width + 8)
            let badge = CGRect(x: canvas.width - width, y: 0, width: width, height: 17)
            UIColor(white: 0.12, alpha: 0.9).setFill()
            UIBezierPath(roundedRect: badge, cornerRadius: 8.5).fill()
            text.draw(at: CGPoint(x: badge.midX - textSize.width / 2, y: badge.midY - textSize.height / 2), withAttributes: attributes)
        }
    }
    /// A rounded thumbnail on a short stem that points at the place, with the number of photos when
    /// several share the pin. The canvas is symmetric so the stem's tip is its bottom center.
    static func photoPinImage(_ thumbnail: UIImage?, count: Int) -> UIImage {
        let side: CGFloat = 46
        let margin: CGFloat = 10
        let stem: CGFloat = 7
        let canvas = CGSize(width: side + margin * 2, height: side + margin + stem)
        return UIGraphicsImageRenderer(size: canvas).image { context in
            let frame = CGRect(x: margin, y: margin, width: side, height: side)
            let cg = context.cgContext
            cg.setShadow(offset: CGSize(width: 0, height: 1), blur: 3, color: UIColor.black.withAlphaComponent(0.35).cgColor)
            let outline = UIBezierPath(roundedRect: frame, cornerRadius: 10)
            outline.move(to: CGPoint(x: frame.midX - 6, y: frame.maxY))
            outline.addLine(to: CGPoint(x: frame.midX, y: frame.maxY + stem))
            outline.addLine(to: CGPoint(x: frame.midX + 6, y: frame.maxY))
            UIColor.white.setFill()
            outline.fill()
            cg.setShadow(offset: .zero, blur: 0, color: nil)
            let inner = frame.insetBy(dx: 2.5, dy: 2.5)
            cg.saveGState()
            UIBezierPath(roundedRect: inner, cornerRadius: 8).addClip()
            if let thumbnail {
                // Aspect fill.
                let scale = max(inner.width / thumbnail.size.width, inner.height / thumbnail.size.height)
                let size = CGSize(width: thumbnail.size.width * scale, height: thumbnail.size.height * scale)
                thumbnail.draw(
                    in: CGRect(
                        x: inner.midX - size.width / 2, y: inner.midY - size.height / 2,
                        width: size.width, height: size.height))
            } else {
                UIColor.systemGray4.setFill()
                UIRectFill(inner)
                let symbol = UIImage(systemName: "photo", withConfiguration: UIImage.SymbolConfiguration(pointSize: 16))?
                    .withTintColor(.systemGray, renderingMode: .alwaysOriginal)
                symbol?.draw(
                    at: CGPoint(
                        x: inner.midX - (symbol?.size.width ?? 0) / 2,
                        y: inner.midY - (symbol?.size.height ?? 0) / 2))
            }
            cg.restoreGState()
            if count > 1 {
                let text = (count > 99 ? "99+" : "\(count)") as NSString
                let attributes: [NSAttributedString.Key: Any] = [
                    .font: UIFont.systemFont(ofSize: 12, weight: .bold),
                    .foregroundColor: UIColor.white
                ]
                let size = text.size(withAttributes: attributes)
                let width = max(20, size.width + 10)
                let badge = CGRect(x: frame.maxX - width + 8, y: frame.minY - 8, width: width, height: 20)
                let shape = UIBezierPath(roundedRect: badge, cornerRadius: 10)
                // Dark, not blue: a blue badge with a number reads as a stay number.
                UIColor(white: 0.12, alpha: 0.9).setFill()
                shape.fill()
                UIColor.white.setStroke()
                shape.lineWidth = 1.5
                shape.stroke()
                text.draw(at: CGPoint(x: badge.midX - size.width / 2, y: badge.midY - size.height / 2), withAttributes: attributes)
            }
        }
    }
    /// A weather chip: the condition's symbol and the temperature.
    static func weatherImage(symbol: String, text: String, dark: Bool) -> UIImage {
        let font = UIFont.systemFont(ofSize: 12, weight: .semibold)
        let color = dark ? UIColor.white : UIColor.black
        let attributes: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color]
        let textSize = (text as NSString).size(withAttributes: attributes)
        let icon = UIImage(systemName: symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 12, weight: .semibold))?
            .withRenderingMode(.alwaysOriginal)
            .applyingSymbolConfiguration(UIImage.SymbolConfiguration(paletteColors: [color, .systemYellow, color]))
        let width = 8 + (icon?.size.width ?? 0) + 4 + textSize.width + 8
        return UIGraphicsImageRenderer(size: CGSize(width: width, height: 22)).image { _ in
            let pill = UIBezierPath(roundedRect: CGRect(x: 0.5, y: 0.5, width: width - 1, height: 21), cornerRadius: 10.5)
            (dark ? UIColor(white: 0.16, alpha: 0.92) : UIColor(white: 1, alpha: 0.94)).setFill()
            pill.fill()
            UIColor.separator.setStroke()
            pill.lineWidth = 0.5
            pill.stroke()
            icon?.draw(at: CGPoint(x: 8, y: (22 - (icon?.size.height ?? 0)) / 2))
            (text as NSString).draw(
                at: CGPoint(x: 8 + (icon?.size.width ?? 0) + 4, y: (22 - textSize.height) / 2),
                withAttributes: attributes)
        }
    }
    /// A red Maps-style pin: a disc on a short needle.
    static func droppedPinImage() -> UIImage {
        UIGraphicsImageRenderer(size: CGSize(width: 30, height: 42)).image { context in
            let cg = context.cgContext
            UIColor.black.withAlphaComponent(0.25).setFill()
            UIBezierPath(ovalIn: CGRect(x: 11, y: 37, width: 8, height: 4)).fill()
            UIColor(white: 0.35, alpha: 1).setFill()
            cg.fill(CGRect(x: 14, y: 22, width: 2, height: 17))
            let disc = UIBezierPath(ovalIn: CGRect(x: 3, y: 1, width: 24, height: 24))
            UIColor.systemRed.setFill()
            disc.fill()
            UIColor.white.setStroke()
            disc.lineWidth = 2.5
            disc.stroke()
            UIColor.white.withAlphaComponent(0.6).setFill()
            UIBezierPath(ovalIn: CGRect(x: 10, y: 7, width: 7, height: 7)).fill()
        }
    }
    /// A favorite: a white star on a red disc.
    static func favoriteImage(selected: Bool) -> UIImage {
        let size: CGFloat = selected ? 30 : 24
        return UIGraphicsImageRenderer(size: CGSize(width: size, height: size)).image { _ in
            drawFavoriteDisc(in: CGRect(x: 1, y: 1, width: size - 2, height: size - 2), selected: selected)
        }
    }
    /// A favorite zoomed in: the star and the name in a pill.
    static func favoriteLabelImage(name: String, selected: Bool, traits: UITraitCollection) -> UIImage {
        let disc: CGFloat = selected ? 30 : 24
        let font = UIFont.systemFont(ofSize: 13, weight: .semibold)
        let shown = name.count > 28 ? String(name.prefix(27)) + "…" : name
        let attributes: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: UIColor.label.resolvedColor(with: traits)]
        let text = shown as NSString
        let textSize = text.size(withAttributes: attributes)
        let pillHeight: CGFloat = 22
        let width = disc + 6 + textSize.width + 10
        return UIGraphicsImageRenderer(size: CGSize(width: width, height: disc)).image { _ in
            let pill = CGRect(x: disc / 2, y: (disc - pillHeight) / 2, width: width - disc / 2 - 1, height: pillHeight)
            let shape = UIBezierPath(roundedRect: pill, cornerRadius: pillHeight / 2)
            UIColor.systemBackground.resolvedColor(with: traits).withAlphaComponent(0.92).setFill()
            shape.fill()
            UIColor.separator.resolvedColor(with: traits).setStroke()
            shape.lineWidth = 0.5
            shape.stroke()
            text.draw(at: CGPoint(x: disc + 4, y: (disc - textSize.height) / 2), withAttributes: attributes)
            drawFavoriteDisc(in: CGRect(x: 1, y: 1, width: disc - 2, height: disc - 2), selected: selected)
        }
    }
    fileprivate static func drawFavoriteDisc(in rect: CGRect, selected: Bool) {
        let circle = UIBezierPath(ovalIn: rect)
        (selected ? UIColor.systemOrange : favoriteColor).setFill()
        circle.fill()
        UIColor.white.setStroke()
        circle.lineWidth = 2
        circle.stroke()
        let star = UIImage(
            systemName: "star.fill",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: rect.width * 0.42, weight: .bold))?
            .withTintColor(.white, renderingMode: .alwaysOriginal)
        star?.draw(at: CGPoint(x: rect.midX - (star?.size.width ?? 0) / 2, y: rect.midY - (star?.size.height ?? 0) / 2))
    }
    /// A place visited several times: two stacked circles with a pin, and a badge with the visit count.
    static func placeImage(visits: Int, selected: Bool) -> UIImage {
        let size: CGFloat = selected ? 40 : 34
        let canvas = CGSize(width: size + 12, height: size + 10)
        return UIGraphicsImageRenderer(size: canvas).image { _ in
            let fill = selected ? UIColor.systemOrange : UIColor.systemBlue
            let back = CGRect(x: 6, y: 2, width: size - 4, height: size - 4)
            let front = CGRect(x: 2, y: 8, width: size - 4, height: size - 4)
            fill.withAlphaComponent(0.55).setFill()
            UIBezierPath(ovalIn: back).fill()
            let circle = UIBezierPath(ovalIn: front)
            fill.setFill()
            circle.fill()
            UIColor.white.setStroke()
            circle.lineWidth = selected ? 3.5 : 2.5
            circle.stroke()
            let symbol = UIImage(
                systemName: "mappin",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: size * 0.42, weight: .bold))?
                .withTintColor(.white, renderingMode: .alwaysOriginal)
            if let symbol {
                symbol.draw(at: CGPoint(x: front.midX - symbol.size.width / 2, y: front.midY - symbol.size.height / 2))
            }
            let text = (visits > 99 ? "99+" : "\(visits)") as NSString
            let attributes: [NSAttributedString.Key: Any] = [
                .font: UIFont.systemFont(ofSize: 11, weight: .heavy),
                .foregroundColor: fill
            ]
            let textSize = text.size(withAttributes: attributes)
            let badge = CGRect(
                x: canvas.width - max(18, textSize.width + 8) - 1, y: 1,
                width: max(18, textSize.width + 8), height: 18)
            UIColor.white.setFill()
            UIBezierPath(roundedRect: badge, cornerRadius: 9).fill()
            text.draw(
                at: CGPoint(x: badge.midX - textSize.width / 2, y: badge.midY - textSize.height / 2),
                withAttributes: attributes)
        }
    }
    /// A capsule with the stay numbers, like the list's badge.
    /// A stay: its number in a capsule, or (several days) a pin in a disc; in its day color when given.
    static func markerImage(label: String?, selected: Bool, color: UIColor = .systemBlue) -> UIImage {
        let font = UIFont.systemFont(ofSize: selected ? 15 : 13, weight: .bold)
        let attributes: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: UIColor.white]
        let text = (label ?? "") as NSString
        let textSize = text.size(withAttributes: attributes)
        let height: CGFloat = selected ? 34 : 28
        let width = label == nil ? height : max(height, textSize.width + 16)
        return UIGraphicsImageRenderer(size: CGSize(width: width, height: height)).image { _ in
            let rect = CGRect(x: 1.5, y: 1.5, width: width - 3, height: height - 3)
            let shape = UIBezierPath(roundedRect: rect, cornerRadius: rect.height / 2)
            (selected ? UIColor.systemOrange : color).setFill()
            UIColor.white.setStroke()
            shape.lineWidth = 2.5
            shape.fill()
            shape.stroke()
            if label != nil {
                text.draw(
                    at: CGPoint(x: (width - textSize.width) / 2, y: (height - textSize.height) / 2),
                    withAttributes: attributes)
            } else if let pin = UIImage(
                systemName: "mappin",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: height * 0.42, weight: .bold))?
                .withTintColor(.white, renderingMode: .alwaysOriginal)
            {
                pin.draw(at: CGPoint(x: (width - pin.size.width) / 2, y: (height - pin.size.height) / 2))
            }
        }
    }
}
