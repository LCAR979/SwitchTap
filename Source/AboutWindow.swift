import AppKit
import SwiftUI

final class AboutWindow: NSWindow {
    static let shared = AboutWindow()

    func present() {
        NSApp.activate(ignoringOtherApps: true)
        makeKeyAndOrderFront(nil)
    }

    private init() {
        let view = NSHostingView(rootView: AboutView())
        super.init(contentRect: NSRect(origin: .zero, size: view.fittingSize),
                   styleMask: [.titled, .closable, .fullSizeContentView],
                   backing: .buffered, defer: false)
        title = "关于 SwitchTap"
        titleVisibility = .hidden
        titlebarAppearsTransparent = true
        isMovableByWindowBackground = true
        isReleasedWhenClosed = false
        contentView = view
        center()
    }

    override func cancelOperation(_ sender: Any?) { close() }
}

struct AboutView: View {
    private static let website = URL(string: "https://github.com/LCAR979/SwitchTap")!
    @Environment(\.colorScheme) private var scheme
    @SwiftUI.State private var hovered = false

    var body: some View {
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
        let tint = scheme == .dark ? Color(red: 0.55, green: 0.8, blue: 1) : Color(red: 0.08, green: 0.3, blue: 0.73)
        VStack(spacing: 0) {
            Image(nsImage: NSApplication.shared.applicationIconImage)
                .resizable().frame(width: 96, height: 96).accessibilityHidden(true)
            Text("SwitchTap").font(.system(size: 24, weight: .bold, design: .rounded))
                .padding(.top, 6)
            HStack(spacing: 10) {
                Text("LCAR979")
                if let version {
                    Divider().frame(height: 12)
                    Text("v\(version)")
                }
            }
            .font(.system(size: 13)).foregroundStyle(.primary.opacity(0.72)).padding(.top, 6)
            Link(destination: Self.website) {
                HStack(spacing: 8) {
                    Image(systemName: "globe")
                    Text("GitHub · SwitchTap").fontWeight(.medium)
                    Image(systemName: "arrow.up.right").font(.system(size: 11, weight: .semibold))
                }
                .foregroundStyle(tint)
                .padding(.horizontal, 16).frame(height: 36)
                .background(tint.opacity(hovered ? 0.17 : 0.09), in: Capsule())
                .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .onHover { hovered = $0 }
            .help(Self.website.absoluteString)
            .padding(.top, 22)
        }
        .padding(.top, 12).padding(.bottom, 28).frame(width: 324)
        .background {
            Color(nsColor: .windowBackgroundColor).ignoresSafeArea()
            LinearGradient(colors: [.blue.opacity(0.16), .blue.opacity(0)],
                           startPoint: .top, endPoint: .center).ignoresSafeArea()
        }
    }
}
