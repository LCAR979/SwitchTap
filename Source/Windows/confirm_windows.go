package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	idOK       = 1
	idCancel   = 2
	idChange   = 3
	idMouse    = 10
	idKeyboard = 11
)

var dialogProc = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case 0x110: // WM_INITDIALOG
		return 1
	case 0x111: // WM_COMMAND
		id := wparam & 0xffff
		if id != idOK && id != idCancel && id != idChange {
			return 0
		}
		result := id
		if id == idOK {
			for i, control := range []uintptr{idMouse, idKeyboard} {
				checked, _, _ := user.NewProc("IsDlgButtonChecked").Call(hwnd, control)
				if checked == 1 {
					result |= 1 << (8 + i)
				}
			}
		}
		user.NewProc("EndDialog").Call(hwnd, result)
		return 1
	case 0x10: // WM_CLOSE
		user.NewProc("EndDialog").Call(hwnd, idCancel)
		return 1
	}
	return 0
})

// Native dialog units scale with the selected Windows UI font. Each
// DLGITEMTEMPLATE starts on a DWORD boundary, including variable-length labels.
func confirmDialog(title, detail string, buttons []string) (int, links, error) {
	const (
		button   = 0x80
		label    = 0x82
		tab      = 0x10000
		checkbox = tab | 3
	)
	const style = 0x80c808c0 // popup, caption, system menu, centered, DS_SETFONT, modal frame
	height := uint16(108)
	if detail != "" {
		height += 24
	}
	buf := []uint16{style & 0xffff, style >> 16, 0, 0, 0, 0, 0, 222, height, 0, 0}
	text := func(s string) { buf = append(buf, syscall.StringToUTF16(s)...) }
	text("SwitchTap")
	buf = append(buf, 10)
	text("Segoe UI")
	add := func(class, id, x, y, w, h uint16, flags uint32, caption string) {
		if len(buf)%2 != 0 {
			buf = append(buf, 0)
		}
		buf[4]++
		flags |= 0x50000000 // WS_CHILD | WS_VISIBLE
		buf = append(buf, uint16(flags), uint16(flags>>16), 0, 0, x, y, w, h, id, 0xffff, class)
		text(caption)
		buf = append(buf, 0)
	}
	y := uint16(10)
	add(label, 100, 12, y, 198, 15, 0x80, title)
	y += 19
	if detail != "" {
		add(label, 101, 12, y, 198, 23, 0x4080, detail)
		y += 24
	}
	add(button, idMouse, 12, y, 194, 15, checkbox, "同时切换鼠标")
	add(button, idKeyboard, 12, y+20, 194, 15, checkbox, "同时切换键盘")
	if len(buttons) > 1 {
		add(button, idChange, 12, y+47, 46, 20, tab, buttons[1])
	}
	add(button, idOK, 72, y+47, 78, 20, tab|1, buttons[0])
	add(button, idCancel, 156, y+47, 54, 20, tab, "取消")
	module, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	result, _, _ := user.NewProc("DialogBoxIndirectParamW").Call(module, uintptr(unsafe.Pointer(&buf[0])), 0, dialogProc, 0)
	switch result & 0xff {
	case idOK:
		return 0, links(result>>8) & (mouse | keyboard), nil
	case idChange:
		return 1, 0, nil
	case idCancel:
		return -1, 0, nil
	default:
		return -1, 0, fmt.Errorf("无法打开切换窗口，未切换。")
	}
}
