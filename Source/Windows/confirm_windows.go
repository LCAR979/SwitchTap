package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	idOK        = 1
	idCancel    = 2
	idDisplay   = 3
	idMouse     = 10
	idKeyboard  = 11
	idReset     = 12
	idRoute     = 100
	idFirstPort = 200
)

var gdi = dll("gdi32")
var plus = dll("gdiplus")

type rect struct{ left, top, right, bottom int32 }

type panel struct {
	graphicsToken      uintptr
	state              *confirmation
	expanded, multiple bool
	highContrast       bool
	heading            uintptr
	icons, smallIcons  uintptr
	dpi                int32
}

// The executable runs one modal confirmation at a time. Reuse a single
// callback (Windows callbacks allocated by syscall cannot be released).
var activePanel *panel
var dialogProc = syscall.NewCallback(func(hwnd, msg, w, l uintptr) uintptr {
	return activePanel.handle(hwnd, msg, w, l)
})

func item(hwnd, id uintptr) uintptr {
	h, _, _ := user.NewProc("GetDlgItem").Call(hwnd, id)
	return h
}

func (p *panel) layout(hwnd uintptr) {
	// Map all rows from the same dialog units, including at non-default DPI.
	place := func(id uintptr, y, height int32, visible bool) {
		h := item(hwnd, id)
		if !visible {
			user.NewProc("ShowWindow").Call(h, 0)
			return
		}
		r := rect{12, y, 198, y + height}
		user.NewProc("MapDialogRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0x54)
	}
	y := int32(35)
	if p.multiple {
		place(idDisplay, y, 18, true)
		y += 22
	}
	for i := range p.state.targets {
		place(idFirstPort+uintptr(i), y, 17, p.expanded)
		if p.expanded {
			y += 17
		}
	}
	y += 3
	place(idMouse, y, 20, true)
	place(idKeyboard, y+22, 20, true)
	y += 44
	place(idReset, y, 20, p.state.channels)
	if p.state.channels {
		y += 24
	}
	place(idOK, y+4, 18, true)
	client, outer := rect{}, rect{}
	user.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client)))
	user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&outer)))
	want := rect{bottom: y + 34}
	user.NewProc("MapDialogRect").Call(hwnd, uintptr(unsafe.Pointer(&want)))
	height := outer.bottom - outer.top - client.bottom + want.bottom
	user.NewProc("SetWindowPos").Call(hwnd, 0, 0, 0, uintptr(outer.right-outer.left), uintptr(height), 0x16)
	user.NewProc("InvalidateRect").Call(hwnd, 0, 1)
}

func (p *panel) handle(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x110: // WM_INITDIALOG
		p.setFonts(hwnd)
		for i, id := range []uintptr{idMouse, idKeyboard} {
			if p.state.linked&(1<<i) != 0 {
				user.NewProc("CheckDlgButton").Call(hwnd, id, 1)
			}
		}
		p.layout(hwnd)
		user.NewProc("SetFocus").Call(item(hwnd, idOK))
		return 0
	case 0x02e0, 0x1a: // WM_DPICHANGED, WM_SETTINGCHANGE
		user.NewProc("PostMessageW").Call(hwnd, 0x8001, 0, 0)
		return 0
	case 0x8001: // The dialog manager has rescaled the native controls.
		p.clearFonts()
		p.setFonts(hwnd)
		p.layout(hwnd)
		return 1
	case 0x4e: // WM_NOTIFY
		if p.highContrast || p.graphicsToken == 0 {
			return 0
		}
		draw := *(**customDraw)(unsafe.Pointer(&l))
		if draw.code == -12 && draw.stage == 1 {
			p.draw(draw)
			user.NewProc("SetWindowLongPtrW").Call(hwnd, 0, 4) // DWLP_MSGRESULT = CDRF_SKIPDEFAULT
			return 1
		}
	case 0x136, 0x138: // WM_CTLCOLORDLG, WM_CTLCOLORSTATIC
		brush, _, _ := user.NewProc("GetSysColorBrush").Call(5)
		return brush
	case 0x111:
		id := w & 0xffff
		if w>>16 != 0 {
			return 0
		}
		switch {
		case id == idRoute && len(p.state.targets) > 1:
			p.expanded = !p.expanded
			p.layout(hwnd)
		case id >= idFirstPort && int(id-idFirstPort) < len(p.state.targets):
			p.state.target = p.state.targets[id-idFirstPort]
			p.state.channels = hasSavedChannel(p.state.base, p.state.target)
			user.NewProc("CheckDlgButton").Call(hwnd, idReset, 0)
			title := inputName(p.state.source) + " → " + inputName(p.state.target)
			user.NewProc("SetWindowTextW").Call(item(hwnd, idRoute), uintptr(unsafe.Pointer(utf(title))))
			p.expanded = false
			p.layout(hwnd)
			user.NewProc("SetFocus").Call(item(hwnd, idRoute))
		case id == idOK || id == idDisplay || id == idCancel:
			result := id
			for i, control := range []uintptr{idMouse, idKeyboard, idReset} {
				if checked, _, _ := user.NewProc("IsDlgButtonChecked").Call(hwnd, control); checked == 1 {
					result |= 1 << (8 + i)
				}
			}
			user.NewProc("EndDialog").Call(hwnd, result)
		default:
			return 0
		}
		return 1
	case 0x10:
		user.NewProc("EndDialog").Call(hwnd, idCancel)
		return 1
	}
	return 0
}

func confirmDialog(title, detail string, buttons []string, state *confirmation) (int, links, error) {
	const style = 0x80c808c0
	buf := []uint16{style & 0xffff, style >> 16, 0, 0, 0, 0, 0, 210, 121, 0, 0}
	text := func(s string) { buf = append(buf, syscall.StringToUTF16(s)...) }
	text("SwitchTap")
	buf = append(buf, 10)
	text("Segoe UI")
	const tab = 0x10000
	add := func(id int, flags uint32, caption string) {
		if len(buf)%2 != 0 {
			buf = append(buf, 0)
		}
		buf[4]++
		flags |= 0x40000000
		if id == idRoute {
			flags |= 0x10000000
		}
		buf = append(buf, uint16(flags), uint16(flags>>16), 0, 0, 12, 9, 186, 24, uint16(id), 0xffff, 0x80)
		text(caption)
		buf = append(buf, 0)
	}
	if len(state.targets) > 1 {
		add(idRoute, tab, title)
	} else {
		add(idRoute, 0x8000000, title)
	}
	if detail != "" {
		add(idDisplay, tab, detail)
	}
	for i, code := range state.targets {
		add(idFirstPort+i, tab, inputName(code))
	}
	add(idMouse, tab|3, "同时切换鼠标")
	add(idKeyboard, tab|3, "同时切换键盘")
	add(idReset, tab|3, "本次重新选择外设通道")
	add(idOK, tab|1, buttons[0])
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := &panel{state: state, multiple: detail != ""}
	activePanel = p
	startup := struct {
		Version            uint32
		Callback           uintptr
		Background, Codecs int32
	}{Version: 1}
	if ok, _, _ := plus.NewProc("GdiplusStartup").Call(uintptr(unsafe.Pointer(&p.graphicsToken)), uintptr(unsafe.Pointer(&startup)), 0); ok == 0 {
		defer plus.NewProc("GdiplusShutdown").Call(p.graphicsToken)
	} else {
		p.graphicsToken = 0
	}
	defer func() {
		activePanel = nil
		p.clearFonts()
	}()
	module, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	result, _, _ := user.NewProc("DialogBoxIndirectParamW").Call(module, uintptr(unsafe.Pointer(&buf[0])), 0, dialogProc, 0)
	linked := links(result>>8) & (mouse | keyboard)
	switch result & 0xff {
	case idOK:
		state.reset = result&(1<<10) != 0
		return 0, linked, nil
	case idDisplay:
		return 1, linked, nil
	case idCancel:
		return -1, 0, nil
	default:
		return -1, 0, fmt.Errorf("无法打开切换窗口，未切换。")
	}
}
