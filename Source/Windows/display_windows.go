package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func (m physicalMonitor) read() int {
	var current, max uint32
	ok, _, _ := dx.NewProc("GetVCPFeatureAndVCPFeatureReply").Call(m.Handle, 0x60, 0, uintptr(unsafe.Pointer(&current)), uintptr(unsafe.Pointer(&max)))
	if ok == 0 {
		return 0
	}
	return int(current)
}
func (m physicalMonitor) write(target int) bool {
	ok, _, _ := dx.NewProc("SetVCPFeature").Call(m.Handle, 0x60, uintptr(target))
	return ok != 0
}
func (m physicalMonitor) inputs() []int {
	var size uint32
	ok, _, _ := dx.NewProc("GetCapabilitiesStringLength").Call(m.Handle, uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size < 2 || size > 65536 {
		return nil
	}
	buf := make([]byte, size)
	ok, _, _ = dx.NewProc("CapabilitiesRequestAndCapabilitiesReply").Call(m.Handle, uintptr(unsafe.Pointer(&buf[0])), uintptr(size))
	if ok == 0 {
		return nil
	}
	return capabilityInputs(string(bytes.TrimRight(buf, "\x00")))
}

// A cloned logical display does not identify one physical monitor.
func displayInfo(h uintptr, count uint32) (string, string) {
	var info struct {
		Size  uint32
		Rects [8]int32
		Flags uint32
		Name  [32]uint16
	}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user.NewProc("GetMonitorInfoW").Call(h, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return "", ""
	}
	name := strings.TrimPrefix(syscall.UTF16ToString(info.Name[:]), `\\.\DISPLAY`)
	if count != 1 {
		return name, ""
	}
	var d displayDevice
	d.Size = uint32(unsafe.Sizeof(d))
	ok, _, _ = user.NewProc("EnumDisplayDevicesW").Call(uintptr(unsafe.Pointer(&info.Name[0])), 0, uintptr(unsafe.Pointer(&d)), 1)
	path := syscall.UTF16ToString(d.ID[:])
	dir, err := os.UserCacheDir()
	if ok == 0 || path == "" || err != nil {
		return name, ""
	}
	return name, filepath.Join(dir, "SwitchTap", "ports", fmt.Sprintf("%x", sha256.Sum256([]byte(path))))
}

func run(mode string) error {
	var logical []uintptr
	enum := syscall.NewCallback(func(h, dc, r, p uintptr) uintptr { logical = append(logical, h); return 1 })
	ok, _, _ := user.NewProc("EnumDisplayMonitors").Call(0, 0, enum, 0)
	if ok == 0 {
		return fmt.Errorf("无法列出显示器，请检查连接。")
	}
	var screens []screen
	var report []string
	for i, h := range logical {
		var count uint32
		ok, _, _ = dx.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR").Call(h, uintptr(unsafe.Pointer(&count)))
		if ok == 0 || count == 0 || count > 256 {
			continue
		}
		monitors := make([]physicalMonitor, count)
		ok, _, _ = dx.NewProc("GetPhysicalMonitorsFromHMONITOR").Call(h, uintptr(count), uintptr(unsafe.Pointer(&monitors[0])))
		if ok == 0 {
			continue
		}
		defer func() {
			dx.NewProc("DestroyPhysicalMonitors").Call(uintptr(count), uintptr(unsafe.Pointer(&monitors[0])))
		}()
		number, prefs := displayInfo(h, count)
		if number == "" {
			number = fmt.Sprint(i + 1)
		}
		for j, m := range monitors {
			id := number
			if count > 1 {
				id += fmt.Sprintf(".%d", j+1)
			}
			name := strings.TrimSpace("显示器 " + id + " · " + syscall.UTF16ToString(m.Description[:]))
			d := device{read: m.read, write: m.write, pause: func() { time.Sleep(250 * time.Millisecond) }}
			source := d.readSource()
			if !validInput(source) {
				report = append(report, name+" · 无法读取信号源")
				continue
			}
			d.inputs = m.inputs()
			p := planFor(source, d.inputs)
			screens = append(screens, screen{name, prefs, d, p})
			targets := "手动选择"
			if !p.manual {
				targets = strings.Join(inputNames(p.targets), "、")
			}
			report = append(report, name+"\n"+inputName(source)+" → "+targets)
		}
	}
	if len(screens) == 0 {
		return fmt.Errorf("%s", inputReadFailure)
	}
	if mode == "--probe" {
		fmt.Println(strings.Join(report, "\n"))
		return nil
	}
	if mode == "--check" {
		alert(strings.Join(report, "\n"), 64)
		return nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("无法定位用户设置目录。")
	}
	return selectScreen(screens, prompt, discoverDevices, filepath.Join(dir, "SwitchTap", "links"))
}
