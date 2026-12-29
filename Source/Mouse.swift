import Foundation
import IOKit.hid

private struct DeviceError: LocalizedError {
    let errorDescription: String?
    init(_ message: String) { errorDescription = message }
}

enum MouseIssue: LocalizedError {
    case missing, multiple, permission, unsupported
    var errorDescription: String? {
        switch self {
        case .missing: return "未检测到 M585/M590，请检查蓝牙连接。"
        case .multiple: return "检测到多只 M585/M590，请只保留一只连接。"
        case .permission: return "请在“输入监控”中允许“SwitchTap”，然后重新打开应用。"
        case .unsupported: return "已连接 M585/M590，但罗技控制接口不可用。请重新连接鼠标。"
        }
    }
}

func validateMouse(count: Int, available: Bool, authorized: Bool) throws {
    guard count > 0 else { throw MouseIssue.missing }
    guard count == 1 else { throw MouseIssue.multiple }
    guard available else { throw authorized ? MouseIssue.unsupported : MouseIssue.permission }
}

func mouseAccessStatus() -> String {
    switch IOHIDCheckAccess(kIOHIDRequestTypeListenEvent) {
    case kIOHIDAccessTypeGranted: return "granted"
    case kIOHIDAccessTypeDenied: return "denied"
    default: return "unknown"
    }
}

private func inputAllowed() -> Bool {
    IOHIDCheckAccess(kIOHIDRequestTypeListenEvent) == kIOHIDAccessTypeGranted
}

func requestMouseAccess() -> Bool {
    if IOHIDCheckAccess(kIOHIDRequestTypeListenEvent) == kIOHIDAccessTypeUnknown {
        _ = IOHIDRequestAccess(kIOHIDRequestTypeListenEvent)
        return true
    }
    return false
}

struct KeyboardInfo: Equatable {
    let product: Int
    let current: Int
    let count: Int
    // Only meaningful for this connection. Never persist or display this value.
    fileprivate var connection: UInt64 = 0

    init(product: Int, current: Int, count: Int) {
        self.product = product
        self.current = current
        self.count = count
    }
}

private enum Peripheral: String {
    case mouse = "鼠标", keyboard = "键盘"
}

private final class DeviceLink {
    let kind: Peripheral
    let classic: Bool
    let device: IOHIDDevice
    private var answer: [UInt8]?
    private var expected: [UInt8] = []
    private lazy var buffer = UnsafeMutablePointer<UInt8>.allocate(capacity: 64)
    private let loop = CFRunLoopGetCurrent()!
    private let mode = "HIDQuery" as CFString

    init(_ device: IOHIDDevice, kind: Peripheral) throws {
        self.kind = kind
        classic = !IOHIDDeviceConformsTo(device, 0xff43, 0x0202)
        guard IOHIDDeviceOpen(device, 0) == 0 else {
            if !inputAllowed() { throw MouseIssue.permission }
            throw DeviceError("无法打开\(kind.rawValue)控制接口，请重新连接再试。")
        }
        self.device = device
        IOHIDDeviceRegisterInputReportCallback(device, buffer, 64, { context, result, _, _, id, bytes, count in
            guard result == 0, let context,
                  (id == 0x11 && count == 20) || (id == 0x10 && count == 7) else { return }
            let link = Unmanaged<DeviceLink>.fromOpaque(context).takeUnretainedValue()
            guard !link.expected.isEmpty else { return }
            let report = Array(UnsafeBufferPointer(start: bytes, count: count))
            guard report[0] == id, link.classic || id == 0x11,
                  report.dropFirst().starts(with: link.expected.dropFirst()) else { return }
            link.answer = report
        }, Unmanaged.passUnretained(self).toOpaque())
        IOHIDDeviceScheduleWithRunLoop(device, loop, mode)
    }

    deinit {
        IOHIDDeviceUnscheduleFromRunLoop(device, loop, mode)
        IOHIDDeviceRegisterInputReportCallback(device, buffer, 64, nil, nil)
        IOHIDDeviceClose(device, 0)
        buffer.deallocate()
    }

    private struct Candidate {
        let product: Int
        let connection: UInt64
        let device: IOHIDDevice?
    }

    private static func candidates(_ kind: Peripheral) throws -> [Candidate] {
        var found = [Candidate]()
        var iterator: io_iterator_t = 0
        guard IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("IOHIDDevice"), &iterator) == 0 else {
            throw DeviceError("无法查询蓝牙\(kind.rawValue)。")
        }
        defer { IOObjectRelease(iterator) }
        while true {
            let service = IOIteratorNext(iterator)
            guard service != 0 else { break }
            defer { IOObjectRelease(service) }
            func property(_ key: String) -> Any? {
                IORegistryEntryCreateCFProperty(service, key as CFString, nil, 0)?.takeRetainedValue()
            }
            guard property(kIOHIDVendorIDKey) as? Int == 0x046d,
                  let product = property(kIOHIDProductIDKey) as? Int,
                  (property(kIOHIDTransportKey) as? String)?.hasPrefix("Bluetooth") == true else { continue }
            var connection: UInt64 = 0
            if kind == .mouse {
                guard product == 0xb01b else { continue }
            } else {
                // A composite mouse can expose keyboard usages too. Verify the firmware below.
                let pairs = property(kIOHIDDeviceUsagePairsKey) as? [[String: Int]]
                guard product != 0xb01b, (1...65535).contains(product),
                      pairs?.contains(where: { $0[kIOHIDDeviceUsagePageKey] == 1 &&
                                               $0[kIOHIDDeviceUsageKey] == 6 }) == true else { continue }
                guard IORegistryEntryGetRegistryEntryID(service, &connection) == 0, connection != 0 else {
                    throw DeviceError("键盘连接已变化，请重新检测。")
                }
            }
            let device = IOHIDDeviceCreate(kCFAllocatorDefault, service)
            let control = device.flatMap { device -> IOHIDDevice? in
                let long = IOHIDDeviceConformsTo(device, 0xff43, 0x0202)
                let classic = kind == .keyboard && IOHIDDeviceConformsTo(device, 0xff00, 1)
                    && IOHIDDeviceConformsTo(device, 0xff00, 2)
                return long || classic ? device : nil
            }
            found.append(Candidate(product: product, connection: connection, device: control))
        }
        return found
    }

    static func mouse() throws -> DeviceLink {
        let matches = try candidates(.mouse)
        let device = matches.first?.device
        try validateMouse(count: matches.count, available: device != nil, authorized: inputAllowed())
        guard let device else { throw MouseIssue.unsupported }
        return try DeviceLink(device, kind: .mouse)
    }

    static func keyboard() throws -> (link: DeviceLink, info: KeyboardInfo, index: UInt8) {
        var keyboard: (DeviceLink, Candidate)?
        for candidate in try candidates(.keyboard) {
            guard let device = candidate.device else {
                if !inputAllowed() { throw MouseIssue.permission }
                throw DeviceError("无法识别罗技键盘控制接口，请重新连接。")
            }
            let link = try DeviceLink(device, kind: .keyboard)
            let nameIndex = try link.feature([0, 5])
            guard try link.query(nameIndex, [], function: 2)[4] == 0 else { continue }
            guard keyboard == nil else { throw DeviceError("检测到多把罗技键盘，请只连接一把再试。") }
            keyboard = (link, candidate)
        }
        guard let (link, candidate) = keyboard else { throw DeviceError("未检测到罗技蓝牙键盘，请检查连接。") }
        let state = try link.channel()
        var info = KeyboardInfo(product: candidate.product, current: state.current, count: state.count)
        info.connection = candidate.connection
        return (link, info, state.index)
    }

    private func send(_ index: UInt8, _ function: UInt8, _ parameters: [UInt8]) throws {
        expected = [classic ? 0x10 : 0x11, 0xff, index, (function << 4) | UInt8.random(in: 1...15)]
        answer = nil
        let report = expected + parameters + [UInt8](repeating: 0, count: (classic ? 3 : 16) - parameters.count)
        guard IOHIDDeviceSetReport(device, kIOHIDReportTypeOutput, CFIndex(expected[0]), report, report.count) == 0 else {
            throw DeviceError("无法发送\(kind.rawValue)指令。")
        }
    }

    private func query(_ index: UInt8, _ parameters: [UInt8], function: UInt8 = 0) throws -> [UInt8] {
        try send(index, function, parameters)
        let end = ProcessInfo.processInfo.systemUptime + 0.75
        while answer == nil && ProcessInfo.processInfo.systemUptime < end {
            CFRunLoopRunInMode(CFRunLoopMode(mode), 0.03, true)
        }
        guard let answer else { throw DeviceError(kind == .mouse ? "鼠标没有响应，请移动鼠标后重试。" : "键盘没有响应，请唤醒键盘后重试。") }
        return answer
    }

    private func feature(_ id: [UInt8]) throws -> UInt8 {
        let index = try query(0, id)[4]
        guard (1..<128).contains(index) else { throw DeviceError("\(kind.rawValue)未提供所需的控制功能。") }
        return index
    }

    func channel() throws -> (index: UInt8, current: Int, count: Int) {
        let index = try feature([0x18, 0x14])
        let info = try query(index, [])
        let count = Int(info[4])
        guard (count == 2 || (kind == .keyboard && count == 3)), info[5] < count else {
            throw DeviceError("\(kind.rawValue)通道信息异常。")
        }
        return (index, Int(info[5]) + 1, count)
    }

    func change(index: UInt8, to host: Int) throws {
        // The device disconnects on success. A write is not proof of reconnection.
        try send(index, 1, [UInt8(host - 1)])
    }
}

func mouseHost() throws -> Int { try DeviceLink.mouse().channel().current }

func switchMouse(to host: Int) throws {
    guard (1...2).contains(host) else { throw DeviceError("鼠标仅支持通道 1 或 2。") }
    let mouse = try DeviceLink.mouse()
    let state = try mouse.channel()
    guard host != state.current else { return }
    try mouse.change(index: state.index, to: host)
}

func keyboardInfo() throws -> KeyboardInfo { try DeviceLink.keyboard().info }

func switchKeyboard(from expected: KeyboardInfo, to host: Int) throws {
    guard host > 0, host <= expected.count, host != expected.current else {
        throw DeviceError("请选择其他可用的键盘通道。")
    }
    let keyboard = try DeviceLink.keyboard()
    guard keyboard.info == expected else { throw DeviceError("键盘或通道已变化，请重新检测。") }
    try keyboard.link.change(index: keyboard.index, to: host)
}
