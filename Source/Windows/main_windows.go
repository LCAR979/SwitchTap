package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

func dll(name string) *syscall.LazyDLL {
	var path [260]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&path[0])), 260)
	if n == 0 || n >= 260 {
		panic("No system directory")
	}
	return syscall.NewLazyDLL(syscall.UTF16ToString(path[:]) + "\\" + name + ".dll")
}

var user = dll("user32")
var dx = dll("dxva2")
var kernel = dll("kernel32")

func utf(s string) *uint16 { v, _ := syscall.UTF16PtrFromString(s); return v }
func alert(msg string, flags uintptr) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Keep the dialog native at the monitor's current DPI.
	context := user.NewProc("SetThreadDpiAwarenessContext")
	if context.Find() == nil {
		if previous, _, _ := context.Call(^uintptr(3)); previous != 0 {
			defer context.Call(previous)
		}
	}
	title := utf("SwitchTap")
	text := utf(msg)
	dialog := dll("comctl32").NewProc("TaskDialog")
	if dialog.Find() == nil {
		head := utf("信号源")
		hr, _, _ := dialog.Call(0, 0, uintptr(unsafe.Pointer(title)), uintptr(unsafe.Pointer(head)), uintptr(unsafe.Pointer(text)), 1, 0, 0)
		if hr == 0 {
			return
		}
	}
	user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), flags|0x10000)
}

type displayDevice struct {
	Size        uint32
	Name        [32]uint16
	Description [128]uint16
	Flags       uint32
	ID, Key     [128]uint16
}
type physicalMonitor struct {
	Handle      uintptr
	Description [128]uint16
}

// TASKDIALOGCONFIG and TASKDIALOG_BUTTON use one-byte packing in commctrl.h.
// Keep the x64 pointer fields pinned for the entire modal call.
func prompt(title, detail string, buttons, options []string, state *confirmation) (int, links, error) {
	if state != nil {
		return confirmDialog(title, detail, buttons, state)
	}
	dialog := dll("comctl32").NewProc("TaskDialogIndirect")
	if dialog.Find() != nil || unsafe.Sizeof(uintptr(0)) != 8 {
		return -1, 0, fmt.Errorf("无法加载切换窗口，请检查应用是否完整。")
	}
	var pins runtime.Pinner
	defer pins.Unpin()
	pointer := func(dst []byte, p unsafe.Pointer) {
		pins.Pin(p)
		binary.LittleEndian.PutUint64(dst, uint64(uintptr(p)))
	}
	pack := func(labels []string, base uint32) unsafe.Pointer {
		buf := make([]byte, 12*len(labels))
		for i, label := range labels {
			binary.LittleEndian.PutUint32(buf[i*12:], base+uint32(i))
			pointer(buf[i*12+4:], unsafe.Pointer(utf(label)))
		}
		return unsafe.Pointer(&buf[0])
	}
	const actionID = 100
	const radioID = 1000
	var cfg [160]byte
	binary.LittleEndian.PutUint32(cfg[:], uint32(len(cfg)))
	binary.LittleEndian.PutUint32(cfg[24:], 8) // TDCBF_CANCEL_BUTTON
	pointer(cfg[28:], unsafe.Pointer(utf("SwitchTap")))
	pointer(cfg[44:], unsafe.Pointer(utf(title)))
	if detail != "" {
		pointer(cfg[52:], unsafe.Pointer(utf(detail)))
	}
	binary.LittleEndian.PutUint32(cfg[60:], uint32(len(buttons)))
	pointer(cfg[64:], pack(buttons, actionID))
	binary.LittleEndian.PutUint32(cfg[72:], actionID)

	if len(options) > 0 {
		binary.LittleEndian.PutUint32(cfg[20:], 0x4000) // TDF_NO_DEFAULT_RADIO_BUTTON
		binary.LittleEndian.PutUint32(cfg[76:], uint32(len(options)))
		pointer(cfg[80:], pack(options, radioID))
	}
	var choice, radio int32
	hr, _, _ := dialog.Call(uintptr(unsafe.Pointer(&cfg)), uintptr(unsafe.Pointer(&choice)), uintptr(unsafe.Pointer(&radio)), 0)
	if hr != 0 {
		return -1, 0, fmt.Errorf("无法打开切换窗口，未切换。")
	}
	if choice < actionID || int(choice)-actionID >= len(buttons) {
		return -1, 0, nil
	}
	if len(options) > 0 {
		if radio < radioID || int(radio)-radioID >= len(options) {
			return -1, 0, fmt.Errorf("未选择项目，未切换。")
		}
		return int(radio) - radioID, 0, nil
	}
	return int(choice) - actionID, 0, nil
}

func main() {
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	if len(os.Args) > 2 {
		alert("启动参数无效。", 48)
		return
	}
	lock, _, err := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(utf(`Local\SwitchTap.Display`))))
	if lock == 0 || err == syscall.ERROR_ALREADY_EXISTS {
		return
	}
	defer syscall.CloseHandle(syscall.Handle(lock))
	switch mode {
	case "--about":
		alert("SwitchTap · LCAR979\nhttps://github.com/LCAR979/SwitchTap", 64)
		return
	case "--mouse-status", "--keyboard-status":
		kind := mouse
		if mode == "--keyboard-status" {
			kind = keyboard
		}
		items, closeAll, e := discoverDevices(kind)
		if e == nil {
			closeAll()
			if len(items) == 1 {
				fmt.Printf("host=%d\n", items[0].current)
				return
			}
			e = fmt.Errorf("无法唯一确认%s。", kind)
		}
		fmt.Println(e)
		os.Exit(1)
	case "", "--check", "--probe":
		if e := run(mode); e != nil {
			if mode == "--probe" {
				fmt.Println(e)
				os.Exit(1)
			}
			alert(e.Error(), 48)
		}
	default:
		alert("启动参数无效，请直接打开 SwitchTap。", 48)
	}
}
