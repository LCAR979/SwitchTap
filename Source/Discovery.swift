import AppKit

func inputName(_ code: Int) -> String {
    switch code {
    case 1,2: return "VGA \(code)"
    case 3,4: return "DVI \(code-2)"
    case 5,6: return "复合视频 \(code-4)"
    case 7,8: return "S-Video \(code-6)"
    case 9...11: return "调谐器 \(code-8)"
    case 12...14: return "分量视频 \(code-11)"
    case 15,16: return "DP \(code-14)"
    case 17,18: return "HDMI \(code-16)"
    default: return String(format:"输入 0x%02X",code)
    }
}

// Only accept a complete 60(...) feature directly inside the VCP section.
// A code elsewhere (e.g. a colour preset) is not an input.
func inputPorts(_ capabilities: String) -> [Int] {
    let text = capabilities.lowercased()
    let pattern = #"\bvcp\s*\("#
    guard let prefix = text.range(of:pattern, options:.regularExpression),
          text.range(of:pattern,options:.regularExpression,range:prefix.upperBound..<text.endIndex) == nil else { return [] }
    var gap = false
    var depth = 0, token = "", values = "", reading = false
    var result = [Int]()
    for ch in text[prefix.upperBound...] {
        if ch == "(" {
            if depth == 0 {
                reading = token == "60"
                token = ""
            } else if reading { return [] }
            depth += 1
        } else if ch == ")" {
            if depth == 0 { return result }
            depth -= 1
            if reading {
                guard result.isEmpty else { return [] }
                for field in values.split(whereSeparator: { $0.isWhitespace }) {
                    guard field.count <= 2, field.allSatisfy({ $0.isHexDigit }),
                          let code = Int(field,radix:16), (1...254).contains(code) else { return [] }
                    if !result.contains(code) { result.append(code) }
                }
                reading = false
            }
        } else if reading { values.append(ch) }
        else if depth == 0 {
            if ch.isWhitespace { gap = true }
            else {
                if gap { token = ""; gap = false }
                token.append(ch)
            }
        }
    }
    return []
}

struct Monitor: Identifiable {
    let id: String
    let name: String
    let input: Int
    let ports: [Int]
    var command: [String] { ["--read-wait","100","display",id] }
    var reported: Bool { ports.contains(input) && ports.count > 1 }
    var targets: [Int] {
        (reported ? ports : [17,18,15,16,3,4,1,2]).filter { $0 != input }
    }
    func route(to target: Int) -> Route? {
        guard targets.contains(target) else { return nil }
        return Route(command:command,input:input,target:target)
    }
}

struct Route: Equatable {
    let command: [String]
    let input: Int
    let target: Int
    var title: String { "\(inputName(input)) → \(inputName(target))" }
}

func readInput(_ command: [String], io: ([String]) throws -> String = ddc) throws -> Int {
    let reply = try io(command + ["get","input"])
    guard let input = Int(reply), (1...254).contains(input) else { throw Problem(inputReadFailure) }
    return input
}

func discover(io: ([String]) throws -> String = ddc) throws -> [Monitor] {
    let list = try io(["display","list","detailed"])
    var screens = [(String,String)]()
    for block in list.components(separatedBy:"\n[") {
        let lines = block.split(separator:"\n")
        guard let line = lines.first, let nameStart = line.firstIndex(of:"]"),
              let end = line.lastIndex(of:"("), nameStart < end, line.last == ")" else { continue }
        if let row = lines.first(where:{ $0.hasPrefix(" - Display ID:") }),
           let number = row.split(separator:" ").last.flatMap({ UInt32($0) }),
           CGDisplayIsBuiltin(number) != 0 { continue }
        let id = String(line[line.index(after:end)...].dropLast())
        guard UUID(uuidString:id) != nil else { continue }
        let name = line[line.index(after:nameStart)..<end].trimmingCharacters(in:.whitespaces)
        screens.append((id,name.isEmpty ? "外接显示器" : name))
    }
    var found = [Monitor]()
    for (index,item) in screens.enumerated() {
        let (id,name) = item
        guard screens.filter({ $0.0.lowercased() == id.lowercased() }).count == 1 else { continue }
        let cmd = ["--read-wait","100","display",id]
        guard let current = try? readInput(cmd,io:io) else { continue }
        let ports = inputPorts((try? io(["display",id,"capabilities"])) ?? "")
        let label = screens.filter({ $0.1 == name }).count > 1 ? "\(name) · \(index+1)" : name
        found.append(Monitor(id:id,name:label,input:current,ports:ports))
    }
    guard !found.isEmpty else { throw Problem(inputReadFailure) }
    return found
}
