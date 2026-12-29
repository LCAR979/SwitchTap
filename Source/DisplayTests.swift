import Foundation

func testDisplayGuard() throws {
    for input in [17,18] {
        let route = Route(command:["display","sample"],input:input,target:35-input)
        for channel in [1,2] {
            for mode in ["screen","linked","changed","missing","invalid","write","unstable","mouse"] {
                var writes = 0, moves = 0, reads = 0
                do {
                    try transfer(route, linked:mode != "screen", check:{ _ in
                        if mode == "missing" {throw Problem("missing")}
                        return mode == "changed" ? 35-input : input
                    },host:{
                        precondition(mode != "screen")
                        return mode == "invalid" ? 0 : channel
                    },io:{ args in
                        if args.last == "input" {
                            reads += 1
                            return String(mode == "unstable" && reads % 2 == 0 ? input : 35-input)
                        }
                        precondition(args == route.command + ["set","input",String(35-input)])
                        writes += 1
                        if mode == "write" {throw Problem("failed")}
                        return ""
                    },move:{ target in
                        precondition(target == 3-channel && reads >= 2 && writes == 1)
                        moves += 1
                        if mode == "mouse" {throw Problem("failed")}
                    },pause:{})
                    precondition(["screen","linked"].contains(mode))
                } catch { precondition(!["screen","linked"].contains(mode)) }
                precondition(writes == (["changed","missing","invalid"].contains(mode) ? 0 : 1))
                precondition(moves == (["linked","mouse"].contains(mode) ? 1 : 0))
            }
        }
    }
    for bad in ["","0","255","-1","17\n18"] {
        do { _ = try readInput(["sample"],io:{ _ in bad }); fatalError("bad source") }
        catch { precondition((error.localizedDescription == inputReadFailure)) }
    }
    print("Route, mouse and failure checks passed")
}

func testPanel() {
    let initial = Monitor(id:"sample",name:"Demo",input:17,ports:[17,18])
    var count = 0
    let state = State(inspect:{[initial]},change:{ source,linked,keys in
        precondition(source.input == initial.input && source.target == 18 && !linked && keys == nil)
        count += 1
    })
    func finish() {
        let end = Date().addingTimeInterval(2)
        while state.busy && Date() < end {
            RunLoop.main.run(until:Date().addingTimeInterval(0.01))
        }
        precondition(!state.busy)
    }
    state.run(false,switching:true)
    precondition(!state.busy)
    state.run(false)
    finish()
    precondition(state.route?.title == "HDMI 1 → HDMI 2")
    state.run(false,switching:true)
    state.run(false,switching:true)
    finish()
    precondition(count == 1 && state.route?.title == "HDMI 2 → HDMI 1")
    let offline = State(inspect:{throw Problem("offline")})
    offline.run(false)
    while offline.busy { RunLoop.main.run(until:Date().addingTimeInterval(0.01)) }
    precondition(offline.route == nil && offline.note == "offline")
    print("Panel refresh and double click checks passed")
}

func testDetection() throws {
    let a = "11111111-1111-1111-1111-111111111111"
    let b = "22222222-2222-2222-2222-222222222222"
    let rows = "[1] Demo (\(a))\n[2] Demo (\(b))"
    let caps = "(prot(monitor)model(60(01 02))vcp(10 14(01 60) 60(0f 11 11) D6(01)))"
    precondition(inputPorts(caps) == [15,17])
    for bad in ["vcp(60(11 12))vcp(60(11 0F))","60(11 12)", "vcp(60(11 12)", "vcp(60(11 xx))", "vcp(10 14(60(11 12)))"] {
        precondition(inputPorts(bad).isEmpty)
    }
    let monitors = try discover { args in
        if args.contains("list") { return rows }
        if args.last == "capabilities" { return args.contains(a) ? caps : "vcp(60(0F 10 12))" }
        precondition(args.last == "input")
        return args.contains(a) ? "17" : "16"
    }
    precondition(monitors.count == 2 && monitors[0].name != monitors[1].name)
    let pref = UserDefaults(suiteName:"SwitchTapTests."+UUID().uuidString)!
    defer { pref.removeObject(forKey:"selectedScreen"); pref.removeObject(forKey:"inputPairs") }
    let state = State(defaults:pref)
    state.load(monitors)
    precondition(state.route == nil)
    state.selectScreen(a)
    precondition(state.route?.title == "HDMI 1 → DP 1")
    state.selectScreen(b)
    precondition(state.route?.target == 15)
    state.selectTarget(17)
    precondition(state.route?.target == 15)
    state.selectTarget(18)
    state.load(monitors)
    precondition(state.route?.title == "DP 2 → HDMI 2")
    state.load([Monitor(id:b,name:"Demo",input:16,ports:[15,16,17])])
    precondition(state.route?.target == 15)
    state.load([Monitor(id:"four",name:"Demo",input:17,ports:[15,16,17,18])])
    precondition(state.route?.target == 18)
    state.selectTarget(15)
    state.load([Monitor(id:"four",name:"Demo",input:15,ports:[15,16,17,18])])
    precondition(state.route?.target == 17)
    state.load([Monitor(id:"other",name:"Demo",input:17,ports:[15,16,17])])
    precondition(state.route == nil)
    state.load([Monitor(id:a,name:"No list",input:18,ports:[])])
    precondition(state.route == nil)
    state.selectTarget(17)
    precondition(state.route?.target == 17)
    state.load([Monitor(id:a,name:"No list",input:17,ports:[])])
    precondition(state.route?.target == 18)
    do {
        _ = try discover { args in
            precondition(args.contains("list"))
            return "[1] Demo (\(a))\n[2] Demo (\(a))"
        }
        fatalError("ambiguous identity")
    } catch {}
    var writes = 0
    let dp = monitors[0].route(to:15)!
    try transfer(dp,linked:false,check:{ cmd in
        precondition(cmd == monitors[0].command)
        return 17
    },io:{ args in
        if args == monitors[0].command + ["set","input","15"] { writes += 1 }
        return "15"
    },pause:{})
    precondition(writes == 1)
    print("Display selection, capability parsing and fallback checks passed")
}

func testLinkedDevices() throws {
    let route = Route(command:["display","sample"],input:17,target:18)
    let info = KeyboardInfo(product:42,current:1,count:3)
    let keys = KeyboardMove(device:info,target:3)
    for mouse in [false,true] {
        for keyboard in [false,true] {
            for failure in ["none","before","mouse","keyboard","both","unstable","offline"] {
                var events = [String]()
                let blocked = failure == "before" && keyboard
                let mouseError = mouse && ["mouse","both"].contains(failure)
                let keyError = keyboard && ["keyboard","both"].contains(failure)
                var message = ""
                do {
                    try transfer(route,linked:mouse,keyboard:keyboard ? keys : nil,
                        check:{ _ in 17 }, host:{ precondition(mouse); return 2 },
                        io:{ command in
                            if command.last == "input" && failure == "offline" { throw Problem("offline") }
                            if command.last == "input" { return failure == "unstable" ? "17" : "18" }
                            events.append("screen")
                            return ""
                        },move:{ value in
                            precondition(mouse && value == 1)
                            events.append("mouse")
                            if mouseError { throw Problem("failed") }
                        },inspectKeyboard:{
                            precondition(keyboard)
                            return blocked ? KeyboardInfo(product:42,current:2,count:3) : info
                        },moveKeyboard:{ from,to in
                            precondition(keyboard && from == info && to == 3)
                            events.append("keyboard")
                            if keyError { throw Problem("failed") }
                        },pause:{})
                } catch { message = error.localizedDescription }
                let stable = failure != "unstable" && (failure != "offline" || mouse || keyboard)
                var expected = blocked ? [] : ["screen"]
                if !blocked && stable {
                    if mouse { expected.append("mouse") }
                    if keyboard { expected.append("keyboard") }
                }
                precondition(events == expected)
                precondition(message.isEmpty == (!blocked && stable && !mouseError && !keyError))
                if mouseError { precondition(message.contains("鼠标")) }
                if keyError { precondition(message.contains("键盘")) }
            }
        }
    }
    let pref = UserDefaults(suiteName:"SwitchTapTests."+UUID().uuidString)!
    defer { pref.removeObject(forKey:"keyboardPorts"); pref.removeObject(forKey:"inputPairs") }
    let state = State(defaults:pref)
    let screen = Monitor(id:"sample",name:"Demo",input:17,ports:[17,18,15])
    state.load([screen])
    state.keyboard = info
    precondition(state.keyboardMove == nil)
    state.selectKeyboardChannel(1)
    precondition(state.keyboardMove == nil)
    state.selectKeyboardChannel(3)
    precondition(state.keyboardMove == keys)
    state.selectTarget(15)
    precondition(state.keyboardMove == nil)
    state.selectTarget(18)
    precondition(state.keyboardMove == keys)
    state.keyboard = KeyboardInfo(product:42,current:3,count:3)
    state.load([Monitor(id:"sample",name:"Demo",input:18,ports:screen.ports)])
    precondition(state.keyboardMove?.target == 1)
    state.keyboard = KeyboardInfo(product:77,current:2,count:2)
    precondition(state.keyboardMove?.target == 1)
    print("Four peripheral combinations, failure isolation and keyboard channel mapping passed")
}

func testSwitchOptions() {
    let pref = UserDefaults(suiteName:"SwitchTapTests."+UUID().uuidString)!
    defer {
        for key in ["guardedMouse","guardedKeyboard","keyboardPorts"] { pref.removeObject(forKey:key) }
    }
    let screen = Monitor(id:"sample",name:"Demo",input:17,ports:[17,18])
    var mouseReads = 0, keyReads = 0, calls = 0
    let state = State(defaults:pref, inspect:{[screen]},probeMouse:{
        mouseReads += 1
        throw MouseIssue.permission
    },probeKeyboard:{
        keyReads += 1
        return KeyboardInfo(product:11,current:2,count:3)
    },change:{ _,mouse,keys in
        precondition(!mouse && keys?.target == 3)
        calls += 1
    })
    func finish() {
        let end = Date().addingTimeInterval(3)
        while state.busy && Date() < end { RunLoop.main.run(until:Date().addingTimeInterval(0.01)) }
        precondition(!state.busy)
    }
    pref.set(true,forKey:"guardedMouse")
    pref.set(true,forKey:"guardedKeyboard")
    state.refresh()
    finish()
    precondition(state.deviceFailed && state.needsAccess && mouseReads == 1 && keyReads == 1)
    state.selectKeyboardChannel(3)
    state.run(true,keys:true,switching:true)
    precondition(!state.busy && calls == 0)
    pref.set(false,forKey:"guardedMouse")
    state.refresh()
    finish()
    precondition(!state.deviceFailed && !state.needsAccess && mouseReads == 1 && keyReads == 2)
    state.run(false,keys:true,switching:true)
    finish()
    precondition(calls == 1)
    state.run(false,keys:false)
    finish()
    precondition(state.keyboard == nil && mouseReads == 1 && keyReads == 2)
    print("Independent probe, permission recovery and channel persistence passed")
}
