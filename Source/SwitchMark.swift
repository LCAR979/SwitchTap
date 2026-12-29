import AppKit

// Two opposing tips share a single S stroke at menu bar size.
enum SwitchMark {
    static func image() -> NSImage {
        let image = NSImage(size: NSSize(width: 16, height: 16), flipped: false) { _ in
            NSColor.black.set()
            let path = NSBezierPath()
            path.move(to: NSPoint(x: 11, y: 13))
            path.line(to: NSPoint(x: 5, y: 13))
            path.curve(to: NSPoint(x: 4.5, y: 8.5),
                       controlPoint1: NSPoint(x: 1.5, y: 13), controlPoint2: NSPoint(x: 1.5, y: 9))
            path.line(to: NSPoint(x: 11.5, y: 7.5))
            path.curve(to: NSPoint(x: 11, y: 3),
                       controlPoint1: NSPoint(x: 14.5, y: 7), controlPoint2: NSPoint(x: 14.5, y: 3))
            path.line(to: NSPoint(x: 5, y: 3))
            path.lineWidth = 2
            path.stroke()
            let tip = NSBezierPath()
            tip.move(to: NSPoint(x: 10, y: 10.6))
            tip.line(to: NSPoint(x: 10, y: 15.4))
            tip.curve(to: NSPoint(x: 10.8, y: 15.8), controlPoint1: NSPoint(x: 10, y: 16),
                      controlPoint2: NSPoint(x: 10.4, y: 16))
            tip.line(to: NSPoint(x: 15.3, y: 13.5))
            tip.curve(to: NSPoint(x: 15.3, y: 12.5), controlPoint1: NSPoint(x: 16, y: 13.2),
                      controlPoint2: NSPoint(x: 16, y: 12.8))
            tip.line(to: NSPoint(x: 10.8, y: 10.2))
            tip.curve(to: NSPoint(x: 10, y: 10.6), controlPoint1: NSPoint(x: 10.4, y: 10),
                      controlPoint2: NSPoint(x: 10, y: 10))
            tip.close()
            tip.fill()
            tip.transform(using: AffineTransform(m11: -1, m12: 0, m21: 0, m22: -1, tX: 16, tY: 16))
            tip.fill()
            return true
        }
        image.isTemplate = true
        image.accessibilityDescription = "SwitchTap"
        return image
    }
}
