import SwiftUI
import AppKit


struct Problem: LocalizedError {
    var errorDescription: String?
    init(_ message:String) { errorDescription = message }
}

func runTool(_ url:URL, _ args:[String], failure: String, timeout seconds: Double = 6) throws -> String {
    let p = Process(), pipe = Pipe()
    p.executableURL = url
    p.arguments = args
    p.standardOutput = pipe
    p.standardInput = FileHandle.nullDevice
    p.standardError = FileHandle.nullDevice
    do { try p.run() } catch { throw Problem(failure) }
    let timeout = DispatchWorkItem { if p.isRunning { p.terminate() } }
    DispatchQueue.global().asyncAfter(deadline:.now()+seconds,execute:timeout)
    let data = pipe.fileHandleForReading.readDataToEndOfFile()
    p.waitUntilExit()
    timeout.cancel()
    guard p.terminationStatus == 0 else { throw Problem(failure) }
    return String(decoding:data,as:UTF8.self).trimmingCharacters(in:.whitespacesAndNewlines)
}

let inputReadFailure = "无法读取信号源。请检查视频线，并确认显示器已开启 DDC/CI。"

func ddc(_ args: [String]) throws -> String {
    let helper = Bundle.main.executableURL!.deletingLastPathComponent().appendingPathComponent("m1ddc")
    return try runTool(helper, args, failure: args.contains("set") ? "未能发送切换指令，请检查显示器画面。" : inputReadFailure)
}

func otherChannel(_ channel: Int) throws -> Int {
    guard [1,2].contains(channel) else { throw Problem("无法识别鼠标通道，请重新检测。") }
    return channel == 1 ? 2 : 1
}

struct KeyboardMove: Equatable {
    let device: KeyboardInfo
    let target: Int
}

func transfer(_ expected: Route, linked: Bool, keyboard: KeyboardMove? = nil,
              check: ([String]) throws -> Int = { try readInput($0) },
              host: () throws -> Int = mouseHost,
              io: ([String]) throws -> String = ddc,
              move: (Int) throws -> Void = switchMouse,
              inspectKeyboard: () throws -> KeyboardInfo = keyboardInfo,
              moveKeyboard: (KeyboardInfo, Int) throws -> Void = switchKeyboard,
              pause: () -> Void = { Thread.sleep(forTimeInterval:0.35) }) throws {
    let channel = linked ? try otherChannel(host()) : nil
    if let keyboard {
        guard (2...3).contains(keyboard.device.count),
              (1...keyboard.device.count).contains(keyboard.target),
              keyboard.device.current != keyboard.target,
              try inspectKeyboard() == keyboard.device else {
            throw Problem("键盘或通道已变化，请重新检测。")
        }
    }
    guard expected.target != expected.input, (1...254).contains(expected.target),
          try check(expected.command) == expected.input else { throw Problem("信号源已变化，请重新确认切换方向。") }
    _ = try io(expected.command + ["set","input",String(expected.target)])
    // Some monitors stop answering on the old port immediately after a successful write.
    var noReply = linked || keyboard != nil
    var previousMatched = false
    for attempt in 1...6 {
        pause()
        let input = try? readInput(expected.command,io:io)
        if input != nil { noReply = false }
        let matched = input == expected.target
        if (matched && previousMatched) || (noReply && attempt == 3) {
            var failed = [String]()
            if let channel {
                do {
                    guard try host() == 3 - channel else { throw Problem("鼠标通道已变化。") }
                    try move(channel)
                } catch { failed.append("鼠标通道 \(channel)") }
            }
            if let keyboard {
                do { try moveKeyboard(keyboard.device,keyboard.target) }
                catch { failed.append("键盘通道 \(keyboard.target)") }
            }
            if !failed.isEmpty {
                throw Problem("信号源指令已发送。请手动切换到" + failed.joined(separator:"、") + "。")
            }
            return
        }
        previousMatched = matched
    }
    if !linked && keyboard == nil { throw Problem("已发送指令，无法确认新信号源。请检查显示器画面。") }
    throw Problem("无法确认新信号源，未切换外设。请检查画面后手动切换。")
}

final class State: ObservableObject {
    @Published private(set) var monitors = [Monitor]()
    @Published private(set) var selectedID = ""
    @Published private(set) var target = 0
    var screen: Monitor? { monitors.first { $0.id == selectedID } }
    var route: Route? { screen?.route(to:target) }
    var heading: String {
        if let route { return route.title }
        if let screen { return "当前 · " + inputName(screen.input) }
        if !monitors.isEmpty { return "选择显示器" }
        return busy ? "正在检测…" : "信号源未知"
    }
    private let defaults: UserDefaults
    private var pairs: [String:[Int]] { defaults.dictionary(forKey:"inputPairs") as? [String:[Int]] ?? [:] }

    func load(_ items: [Monitor]) {
        monitors = items
        let remembered = defaults.string(forKey:"selectedScreen") ?? ""
        selectScreen(items.count == 1 ? items[0].id : remembered, remember:false)
    }

    func selectScreen(_ id: String, remember: Bool = true) {
        selectedID = monitors.contains { $0.id == id } ? id : ""
        target = 0
        guard let screen else { return }
        if remember { defaults.set(screen.id,forKey:"selectedScreen") }
        if screen.targets.count == 1 { target = screen.targets[0] }
        else if let pair = pairs[id], pair.count == 2, pair.contains(screen.input),
                let saved = pair.first(where: { screen.targets.contains($0) }) {
            target = saved
        } else if screen.reported {
            // Matching connector type is a default, not evidence of a live signal.
            let peer = [17:18,18:17,15:16,16:15,3:4,4:3,1:2,2:1][screen.input]
            if let peer, screen.targets.contains(peer) { target = peer }
        }
    }

    func selectTarget(_ value: Int) {
        guard let screen, screen.targets.contains(value) else { return }
        target = value
        var saved = pairs
        saved[screen.id] = [screen.input,value]
        defaults.set(saved,forKey:"inputPairs")
    }
    @Published var keyboard: KeyboardInfo?
    @Published private var keyboardPorts: [String:Int]
    private func keyboardKey(_ device: KeyboardInfo, _ screen: Monitor, _ port: Int) -> String {
        "\(device.product):\(screen.id):\(port)"
    }
    var keyboardMove: KeyboardMove? {
        guard let keyboard, let screen, route != nil else { return nil }
        let channel = keyboard.count == 2 ? 3 - keyboard.current : keyboardPorts[keyboardKey(keyboard,screen,target)]
        guard let channel, channel != keyboard.current, (1...keyboard.count).contains(channel) else { return nil }
        return KeyboardMove(device:keyboard,target:channel)
    }
    func selectKeyboardChannel(_ channel: Int) {
        guard let keyboard, let screen, route != nil, channel != keyboard.current,
              (1...keyboard.count).contains(channel) else { return }
        keyboardPorts[keyboardKey(keyboard,screen,screen.input)] = keyboard.current
        keyboardPorts[keyboardKey(keyboard,screen,target)] = channel
        defaults.set(keyboardPorts,forKey:"keyboardPorts")
    }
    @Published var busy = false
    @Published var switching = false
    @Published var note = ""
    @Published var needsAccess = false
    @Published var deviceFailed = false
    private var refreshPending = false
    private let inspect: () throws -> [Monitor]
    var onSwitchComplete: (() -> Void)?
    private let probeMouse: () throws -> Int
    private let probeKeyboard: () throws -> KeyboardInfo
    private let change: (Route, Bool, KeyboardMove?) throws -> Void

    init(defaults: UserDefaults = .standard, inspect: @escaping () throws -> [Monitor] = { try discover() },
         probeMouse: @escaping () throws -> Int = mouseHost,
         probeKeyboard: @escaping () throws -> KeyboardInfo = keyboardInfo,
         change: @escaping (Route, Bool, KeyboardMove?) throws -> Void = { try transfer($0,linked:$1,keyboard:$2) }) {
        self.defaults = defaults
        self.keyboardPorts = defaults.dictionary(forKey:"keyboardPorts") as? [String:Int] ?? [:]
        self.inspect = inspect
        self.probeMouse = probeMouse
        self.probeKeyboard = probeKeyboard
        self.change = change
    }

    func refresh() {
        if busy { refreshPending = true; return }
        run(defaults.bool(forKey:"guardedMouse"),keys:defaults.bool(forKey:"guardedKeyboard"))
    }

    func run(_ linked: Bool, keys: Bool = false, switching requested: Bool = false) {
        let keyMove = keys ? keyboardMove : nil
        guard !busy, !requested || (route != nil && !deviceFailed && (!keys || keyMove != nil)) else { return }
        let expected = requested ? route : nil
        busy = true
        switching = requested
        note = ""
        needsAccess = false
        deviceFailed = false
        let previous = monitors
        if !requested { keyboard = nil; load([]) }
        DispatchQueue.global(qos:.userInitiated).async {
            let operation = Result<Void,Error> {
                if let expected { try self.change(expected,linked,keyMove) }
            }
            let current = Result { () throws -> [Monitor] in
                if let expected, case .success = operation {
                    return previous.map { item in
                        guard item.command == expected.command else { return item }
                        return Monitor(id:item.id,name:item.name,input:expected.target,ports:item.ports)
                    }
                }
                return try self.inspect()
            }
            let mouse = Result<Void,Error> {
                if linked && !requested { _ = try otherChannel(self.probeMouse()) }
            }
            let keyboardProbe = Result<KeyboardInfo?,Error> {
                keys && !requested ? try self.probeKeyboard() : nil
            }
            DispatchQueue.main.async {
                self.busy = false
                self.switching = false
                self.load((try? current.get()) ?? [])
                self.keyboard = try? keyboardProbe.get()
                if case .failure(let error) = operation {
                    self.note = error.localizedDescription
                    self.needsAccess = (error as? MouseIssue) == .permission
                    self.deviceFailed = keys || error is MouseIssue
                } else if case .failure(let error) = current {
                    self.note = requested ? "已发送切换指令，暂时无法读取信号源。" : error.localizedDescription
                } else if !requested {
                    var errors = [Error]()
                    if case .failure(let error) = mouse { errors.append(error) }
                    if case .failure(let error) = keyboardProbe { errors.append(error) }
                    self.deviceFailed = !errors.isEmpty
                    self.needsAccess = errors.contains { ($0 as? MouseIssue) == .permission }
                    self.note = errors.map(\.localizedDescription).reduce(into:[String]()) {
                        if !$0.contains($1) { $0.append($1) }
                    }.joined(separator:"\n")
                }
                if requested && self.note.isEmpty && !self.refreshPending { self.onSwitchComplete?() }
                if self.refreshPending {
                    self.refreshPending = false
                    if !requested || self.note.isEmpty { self.refresh() }
                }
            }
        }
    }
}

struct Controls: View {
    @ObservedObject var state: State
    @SwiftUI.State private var choosing = false
    var resize: (CGFloat) -> Void = { _ in }
    @AppStorage("guardedKeyboard") var keysLinked = false
    @AppStorage("guardedMouse") var linked = false
    @ViewBuilder private var header: some View {
        HStack {
            Image(nsImage: SwitchMark.image()).foregroundStyle(.blue)
            if let screen = state.screen, screen.targets.count > 1, state.route != nil {
                Button { choosing.toggle() } label: {
                    HStack(spacing:5) {
                        Text(state.heading).font(.headline).lineLimit(1).minimumScaleFactor(0.8)
                        Image(systemName:choosing ? "chevron.up" : "chevron.down")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }.buttonStyle(.plain).help("更改目标信号源")
            } else {
                Text(state.heading).font(.headline).lineLimit(1).minimumScaleFactor(0.8)
            }
            Spacer()
            HStack(spacing: 2) {
                Button { AboutWindow.shared.present() } label: {
                    Image(systemName: "info.circle")
                        .frame(width: 22, height: 22).contentShape(Rectangle())
                }.help("关于 SwitchTap").accessibilityLabel("关于 SwitchTap")
                Button { NSApp.terminate(nil) } label: {
                    Image(systemName: "power")
                        .frame(width: 22, height: 22).contentShape(Rectangle())
                }.help("退出 SwitchTap").accessibilityLabel("退出 SwitchTap")
            }
            .font(.system(size: 14, weight: .regular))
            .foregroundStyle(.secondary)
            .buttonStyle(.plain)
            .padding(.trailing, -3)
        }
    }

    @ViewBuilder private var sourceSelection: some View {
        if state.monitors.count > 1 {
            Picker("显示器", selection:Binding(get:{ state.selectedID },set:{ state.selectScreen($0) })) {
                Text("请选择").tag("").disabled(true)
                ForEach(state.monitors) { monitor in
                    Text(monitor.name).tag(monitor.id)
                }
            }
        }
        if let screen = state.screen, screen.targets.count > 1, choosing || state.route == nil {
            VStack(alignment:.leading,spacing:6) {
                if !screen.reported {
                    Text("未获取完整的接口列表，请按机身标注选择。")
                        .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
                }
                ForEach(screen.targets,id:\.self) { code in
                    let selected = code == state.target
                    Button {
                        state.selectTarget(code)
                        choosing = false
                    } label: {
                        HStack {
                            Text(inputName(code))
                                .foregroundStyle(selected || state.target == 0 ? Color.primary : Color.secondary)
                            Spacer()
                            if selected { Image(systemName:"checkmark").foregroundStyle(Color.accentColor) }
                        }.frame(minHeight:22).contentShape(Rectangle())
                    }.buttonStyle(.plain).accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
        }
    }

    @ViewBuilder private var deviceSelection: some View {
        Toggle(isOn:$linked) {
            Text("同时切换鼠标").frame(maxWidth:.infinity,alignment:.leading)
        }.toggleStyle(.switch)
        Toggle(isOn:$keysLinked) {
            Text("同时切换键盘").frame(maxWidth:.infinity,alignment:.leading)
        }.toggleStyle(.switch)
        if keysLinked, let keyboard = state.keyboard, keyboard.count > 2, state.route != nil {
            Picker("键盘切到",selection:Binding(get:{ state.keyboardMove?.target ?? 0 },
                                           set:{ state.selectKeyboardChannel($0) })) {
                Text("选择通道").tag(0).disabled(true)
                ForEach((1...keyboard.count).filter { $0 != keyboard.current },id:\.self) { channel in
                    Text("通道 \(channel)").tag(channel)
                }
            }
        }
    }

    @ViewBuilder private var feedback: some View {
        if !state.note.isEmpty {
            Text(state.note).font(.callout).fixedSize(horizontal:false,vertical:true)
            if state.deviceFailed || state.route == nil {
                HStack {
                    Button("重新检测") { state.run(linked,keys:keysLinked) }.buttonStyle(.link)
                    if state.needsAccess {
                        Spacer()
                        Button("打开输入监控") {
                            if !requestMouseAccess(), let url=URL(string:"x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent") {
                                NSWorkspace.shared.open(url)
                            }
                        }
                    }
                }
            }
        }
    }

    var body: some View {
        VStack(alignment:.leading,spacing:16) {
            header
            sourceSelection
            deviceSelection
            feedback
            Button { state.run(linked,keys:keysLinked,switching:true) } label: {
                Text(state.switching ? "正在切换…" : "切换信号源").frame(maxWidth:.infinity)
            }.controlSize(.large).buttonStyle(.borderedProminent)
                .disabled(state.route == nil || state.deviceFailed || (keysLinked && state.keyboardMove == nil))
        }.padding(20).frame(width:332).disabled(state.busy)
        .fixedSize(horizontal: false, vertical: true)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 20))
        .onGeometryChange(for: CGFloat.self) { ceil($0.size.height) } action: { resize($0) }
        .onChange(of:state.selectedID) { _,_ in choosing = false }
        .onChange(of:linked) { _,value in state.run(value,keys:keysLinked) }
        .onChange(of:keysLinked) { _,value in state.run(linked,keys:value) }
    }
}

final class SwitchPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override func cancelOperation(_ sender: Any?) { close() }
}

final class App: NSObject, NSApplicationDelegate, NSWindowDelegate {
    let item = NSStatusBar.system.statusItem(withLength: 18)
    var panel: SwitchPanel?
    let model = State()

    func applicationDidFinishLaunching(_ notification: Notification) {
        model.onSwitchComplete = { [weak self] in self?.panel?.close() }
        item.button?.image = SwitchMark.image()
        item.button?.toolTip = "SwitchTap"
        item.button?.target = self
        item.button?.action = #selector(toggle)
        item.button?.sendAction(on: [.leftMouseUp, .rightMouseUp])
        if let bar = item.button?.window, bar.frame.height == 0 {
            NotificationCenter.default.addObserver(self, selector: #selector(barReady(_:)),
                name: NSWindow.didResizeNotification, object: bar)
        } else {
            show()
        }
    }

    @objc private func barReady(_ event: Notification) {
        guard let bar = event.object as? NSWindow, bar.frame.height > 0 else { return }
        NotificationCenter.default.removeObserver(self, name: NSWindow.didResizeNotification, object: bar)
        DispatchQueue.main.async { self.show() }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        show()
        return true
    }

    func windowDidResignKey(_ notification: Notification) {
        if notification.object as? NSWindow === panel { panel?.close() }
    }

    func windowWillClose(_ notification: Notification) {
        guard notification.object as? NSWindow === panel else { return }
        panel = nil
    }

    @objc func toggle() {
        if let panel { panel.close() } else { show() }
    }

    func show() {
        guard panel == nil, let button = item.button else { return }
        model.refresh()
        let window = SwitchPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel],
                                 backing: .buffered, defer: false)
        let host = NSHostingView(rootView: Controls(state: model) { [weak window] height in
            DispatchQueue.main.async { [weak window] in
                guard let window, window.isVisible, height > 0, window.frame.height != height else { return }
                var frame = window.frame
                frame.origin.y = frame.maxY - height
                frame.size.height = height
                window.setFrame(frame, display: true)
                window.invalidateShadow()
            }
        })
        guard let frame = statusFrame(button, size: host.fittingSize) else { return }
        host.sizingOptions = []
        window.isReleasedWhenClosed = false
        window.isFloatingPanel = true
        window.level = .popUpMenu
        window.backgroundColor = .clear
        window.isOpaque = false
        window.hasShadow = true
        window.hidesOnDeactivate = false
        window.collectionBehavior = [.transient, .moveToActiveSpace, .fullScreenAuxiliary]
        window.contentView = host
        window.delegate = self
        window.setFrame(frame, display: true)
        panel = window
        window.makeKeyAndOrderFront(nil)
    }
}

#if SWITCH_TEST
try testDisplayGuard()
testPanel()
try testDetection()
try testLinkedDevices()
testSwitchOptions()

#else
if CommandLine.arguments.contains("--check-keyboard") {
    do {
        let keyboard = try keyboardInfo()
        print("Keyboard channel \(keyboard.current) of \(keyboard.count)")
    } catch { print(error.localizedDescription); exit(1) }
} else if CommandLine.arguments.contains("--check-mouse") {
    do { print("Mouse",try mouseHost()) }
    catch {print(error.localizedDescription);exit(1)}
} else if CommandLine.arguments.contains("--check") {
    do {
        for monitor in try discover() {
            let targets = monitor.reported ? monitor.targets.map(inputName).joined(separator:", ") : "需手动选择"
            print("\(inputName(monitor.input)) → \(targets)")
        }
    } catch { print(error.localizedDescription); exit(1) }
} else {
    let app = NSApplication.shared
    let delegate = App()
    app.delegate = delegate
    app.run()
}
#endif
