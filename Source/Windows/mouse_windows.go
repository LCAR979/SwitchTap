package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var hid = dll("hid")
var cfg = dll("cfgmgr32")

// Every pending operation is drained before its event or buffer can be freed.
func hidTransfer(h syscall.Handle, p []byte, write bool, timeout uint32) bool {
	event, _, _ := kernel.NewProc("CreateEventW").Call(0, 1, 0, 0)
	if event == 0 {
		return false
	}
	defer syscall.CloseHandle(syscall.Handle(event))
	o := &syscall.Overlapped{HEvent: syscall.Handle(event)}
	var pin runtime.Pinner
	pin.Pin(o)
	pin.Pin(&p[0])
	defer pin.Unpin()
	var n uint32
	var err error
	if write {
		err = syscall.WriteFile(h, p, &n, o)
	} else {
		err = syscall.ReadFile(h, p, &n, o)
	}
	if err != nil && err != syscall.ERROR_IO_PENDING {
		return false
	}
	state, e := syscall.WaitForSingleObject(o.HEvent, timeout)
	if e != nil || state != 0 {
		syscall.CancelIoEx(h, o)
	}
	ok, _, _ := kernel.NewProc("GetOverlappedResult").Call(uintptr(h), uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&n)), 1)
	return ok != 0 && int(n) == len(p)
}

type winHID struct {
	legacyMouse bool
	path        string
	short, long syscall.Handle
	slot        byte
}

func (h *winHID) close() {
	if h.short != 0 {
		syscall.CloseHandle(h.short)
	}
	if h.long != 0 {
		syscall.CloseHandle(h.long)
	}
}

func collectionPaths() ([]string, error) {
	var guid syscall.GUID
	hid.NewProc("HidD_GetHidGuid").Call(uintptr(unsafe.Pointer(&guid)))
	var n uint32
	rc, _, _ := cfg.NewProc("CM_Get_Device_Interface_List_SizeW").Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&guid)), 0, 0)
	if rc != 0 || n < 2 || n > 1<<22 {
		return nil, fmt.Errorf("cannot enumerate HID devices")
	}
	buf := make([]uint16, n)
	rc, _, _ = cfg.NewProc("CM_Get_Device_Interface_ListW").Call(uintptr(unsafe.Pointer(&guid)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), 0)
	if rc != 0 {
		return nil, fmt.Errorf("cannot read HID device list")
	}
	var paths []string
	for len(buf) > 1 && buf[0] != 0 {
		i := 0
		for i < len(buf) && buf[i] != 0 {
			i++
		}
		if i == len(buf) {
			return nil, fmt.Errorf("incomplete HID interface path")
		}
		paths = append(paths, syscall.UTF16ToString(buf[:i]))
		buf = buf[i+1:]
	}
	return paths, nil
}

// Check the transport as well as VID/PID. Bluetooth HID uses the HID service
// UUID (classic 1124 or BLE 1812); reject unknown transports.
func candidatePath(path string, bt bool, product uint16) bool {
	p := strings.ToLower(path)
	if !strings.HasPrefix(p, `\\?\hid#`) {
		return false
	}
	if !bt {
		return strings.HasPrefix(p, `\\?\hid#vid_046d&pid_c52b&`) || strings.HasPrefix(p, `\\?\hid#vid_046d&pid_c532&`)
	}
	return (strings.Contains(p, "{00001812-") || strings.Contains(p, "{00001124-")) &&
		(strings.Contains(p, "vid&0002046d") || strings.Contains(p, "vid&02046d") || strings.Contains(p, "vid&01046d") || strings.Contains(p, "vid_046d")) &&
		(strings.Contains(p, fmt.Sprintf("pid&%04x", product)) || strings.Contains(p, fmt.Sprintf("pid_%04x", product)))
}

// Never combine short and long reports across devices or transports.
func needsShortReports(paths []string, bt bool, product uint16) (bool, error) {
	classic, ble := false, false
	count := 0
	for _, path := range paths {
		if !candidatePath(path, bt, product) {
			continue
		}
		p := strings.ToLower(path)
		if bt {
			if strings.Contains(p, "{00001124-") {
				classic = true
			} else {
				ble = true
			}
			if strings.Contains(p, "&col01#") {
				count++
			}
		} else if strings.Contains(p, "&mi_02&col01#") {
			count++
		}
	}
	if classic && ble || (classic || !bt) && count != 1 || ble && count > 1 {
		return false, fmt.Errorf("expected one unambiguous Logitech device")
	}
	return classic || !bt, nil
}

func hidCollection(h syscall.Handle, bt, shortReports bool, product uint16) int {
	var a struct {
		Size                     uint32
		Vendor, Product, Version uint16
	}
	a.Size = uint32(unsafe.Sizeof(a))
	ok, _, _ := hid.NewProc("HidD_GetAttributes").Call(uintptr(h), uintptr(unsafe.Pointer(&a)))
	if ok == 0 || a.Vendor != 0x046d {
		return 0
	}
	if bt && a.Product != product || !bt && a.Product != 0xc52b && a.Product != 0xc532 {
		return 0
	}
	var pp uintptr
	ok, _, _ = hid.NewProc("HidD_GetPreparsedData").Call(uintptr(h), uintptr(unsafe.Pointer(&pp)))
	if ok == 0 {
		return 0
	}
	defer hid.NewProc("HidD_FreePreparsedData").Call(pp)
	var caps [32]uint16
	rc, _, _ := hid.NewProc("HidP_GetCaps").Call(pp, uintptr(unsafe.Pointer(&caps[0])))
	if rc != 0x110000 || caps[2] != caps[3] {
		return 0
	}
	return collectionSize(shortReports, caps[1], caps[0], caps[2])
}

func collectionSize(shortReports bool, page, usage, n uint16) int {
	if !shortReports && page == 0xff43 && usage == 0x202 && n == 20 {
		return 20
	}
	if shortReports && page == 0xff00 && ((usage == 1 && n == 7) || (usage == 2 && n == 20)) {
		return int(n)
	}
	return 0
}

func openControl(paths []string, bt bool, product uint16) (*winHID, error) {
	shortReports, err := needsShortReports(paths, bt, product)
	if err != nil {
		return nil, err
	}
	h := new(winHID)
	keep := false
	defer func() {
		if !keep {
			h.close()
		}
	}()
	for _, path := range paths {
		if !candidatePath(path, bt, product) {
			continue
		}
		f, e := syscall.CreateFile(utf(path), syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
		if e != nil {
			continue
		}
		switch hidCollection(f, bt, shortReports, product) {
		case 7:
			if h.short == 0 {
				h.short = f
				continue
			}
		case 20:
			if h.long == 0 {
				h.path = path
				h.long = f
				continue
			}
		default:
			syscall.CloseHandle(f)
			continue
		}
		syscall.CloseHandle(f)
		return nil, fmt.Errorf("ambiguous HID++ controls")
	}
	if h.long == 0 || (shortReports && h.short == 0) {
		return nil, fmt.Errorf("no accessible Logitech HID++ collections")
	}
	keep = true
	return h, nil
}

func (h *winHID) send(slot, feature, fn byte, params ...byte) bool {
	f, n, report := h.short, 7, byte(0x10)
	if f == 0 {
		f, n, report = h.long, 20, 0x11
	}
	r := make([]byte, n)
	r[0], r[1], r[2], r[3] = report, slot, feature, fn
	copy(r[4:], params)
	return hidTransfer(f, r, true, 400)
}

func (h *winHID) query(slot, feature, fn byte, params ...byte) []byte {
	// Only retry read-only requests. Never repeat a channel change or
	// retry an explicit HID++ error. Empty receiver slots are common.
	attempts := 2
	if slot == 0xff && feature == 0x83 {
		attempts = 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			// HID++ 2.0 echoes the software ID. Keep a delayed response
			// from this retry out of the following feature lookup.
			fn = fn&0xf0 | 0x0c
		}
		if !h.send(slot, feature, fn, params...) {
			return nil
		}
		stop := time.Now().Add(650 * time.Millisecond)
		for time.Now().Before(stop) {
			for _, ch := range []struct {
				f syscall.Handle
				n int
			}{{h.long, 20}, {h.short, 7}} {
				if ch.f == 0 {
					continue
				}
				r := make([]byte, ch.n)
				if !hidTransfer(ch.f, r, false, 40) {
					continue
				}
				matched, rejected := matchHIDReply(r, slot, feature, fn, params)
				if rejected {
					return nil
				}
				if matched {
					return r
				}
			}
		}
	}
	return nil
}

func (h *winHID) feature(id uint16) byte {
	r := h.query(h.slot, 0, 0x0d, byte(id>>8), byte(id))
	if r == nil || r[4] >= 0x80 {
		return 0
	}
	return r[4]
}

// The HID++ device type is authoritative: some mice also expose keyboard collections.
func (h *winHID) kind() links {
	name := h.feature(0x0005)
	if name == 0 {
		// The original M585/M590 driver used the receiver's exact WPID.
		if h.legacyMouse {
			r := h.query(0xff, 0x83, 0xb5, 0x20+h.slot-1)
			if len(r) == 20 && binary.BigEndian.Uint16(r[7:9]) == 0x406b {
				return mouse
			}
		}
		return 0
	}
	r := h.query(h.slot, name, 0x2d)
	if r == nil {
		return 0
	}
	switch r[4] {
	case 0:
		return keyboard
	case 3:
		return mouse
	}
	return 0
}

func (h *winHID) channels() (byte, int, int) {
	feature := h.feature(0x1814)
	if feature == 0 {
		return 0, 0, 0
	}
	r := h.query(h.slot, feature, 0x0d)
	if r == nil || r[4] < 2 || r[4] > 3 || r[5] >= r[4] {
		return 0, 0, 0
	}
	return feature, int(r[4]), int(r[5]) + 1
}

func (h *winHID) identity() string {
	// Unit ID is returned by DEVICE_FW_VERSION.getDeviceInfo at bytes 1–4.
	// A receiver slot alone can be reassigned to a different device.
	if feature := h.feature(0x0003); feature != 0 {
		if r := h.query(h.slot, feature, 0x0d); len(r) >= 9 {
			if unit := binary.BigEndian.Uint32(r[5:9]); unit != 0 && unit != 0xffffffff {
				return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%08x", h.path, unit))))
			}
		}
	}
	if h.slot == 0xff {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(h.path)))
	}
	return ""
}

func (h *winHID) inspect(want links) (peripheral, bool) {
	kind := h.kind()
	if want&kind == 0 {
		return peripheral{}, false
	}
	feature, count, current := h.channels()
	if feature == 0 {
		return peripheral{}, false
	}
	key := ""
	if count == 3 {
		key = h.identity()
	}
	return peripheral{kind: kind, key: key, current: current, count: count, check: func() bool {
		if h.kind() != kind || key != "" && h.identity() != key {
			return false
		}
		f, n, ch := h.channels()
		return f == feature && n == count && ch == current
	}, send: func(target int) bool { return h.send(h.slot, feature, 0x1d, byte(target-1)) }}, true
}

func discoverDevices(want links) ([]peripheral, func(), error) {
	paths, err := collectionPaths()
	if err != nil {
		return nil, nil, fmt.Errorf("无法枚举输入设备，请检查连接。")
	}
	var opened []*winHID
	closeAll := func() {
		for _, h := range opened {
			h.close()
		}
	}
	var found []peripheral
	if receiver, e := openControl(paths, false, 0); e == nil {
		opened = append(opened, receiver)
		for slot := byte(1); slot <= 6; slot++ {
			r := receiver.query(0xff, 0x83, 0xb5, 0x20+slot-1)
			if len(r) != 20 || binary.BigEndian.Uint16(r[7:9]) == 0 {
				continue
			}
			h := *receiver
			h.slot = slot
			h.legacyMouse = binary.BigEndian.Uint16(r[7:9]) == 0x406b
			if p, ok := h.inspect(want); ok {
				found = append(found, p)
			}
		}
	}
	seen := map[uint16]bool{}
	for _, path := range paths {
		low := strings.ToLower(path)
		i := strings.Index(low, "pid&")
		if i < 0 {
			i = strings.Index(low, "pid_")
		}
		if i < 0 || len(low) < i+8 {
			continue
		}
		id, e := strconv.ParseUint(low[i+4:i+8], 16, 16)
		product := uint16(id)
		if e != nil || product == 0 || seen[product] || !candidatePath(path, true, product) {
			continue
		}
		seen[product] = true
		h, e := openControl(paths, true, product)
		if e != nil {
			continue
		}
		opened = append(opened, h)
		h.slot = 0xff
		if p, ok := h.inspect(want); ok {
			found = append(found, p)
		}
	}
	return found, closeAll, nil
}
