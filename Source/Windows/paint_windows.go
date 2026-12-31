package main

import (
	"math"
	"syscall"
	"unsafe"
)

// NMCUSTOMDRAW on Win64. Retain native button activation, accessibility,
// keyboard navigation and checkbox state while drawing the compact panel.
type customDraw struct {
	control, id uintptr
	code        int32
	_           uint32
	stage       uint32
	dc          uintptr
	area        rect
	spec        uintptr
	state       uint32
}

func (p *panel) px(dip int32) int32 { return (dip*p.dpi + 48) / 96 }

func (p *panel) clearFonts() {
	for _, font := range []uintptr{p.heading, p.icons, p.smallIcons} {
		if font != 0 {
			gdi.NewProc("DeleteObject").Call(font)
		}
	}
}

func (p *panel) setFonts(hwnd uintptr) {
	// Let Windows paint its native controls when a contrast theme is active.
	var contrast struct {
		Size, Flags uint32
		Scheme      uintptr
	}
	contrast.Size = uint32(unsafe.Sizeof(contrast))
	user.NewProc("SystemParametersInfoW").Call(0x42, uintptr(contrast.Size), uintptr(unsafe.Pointer(&contrast)), 0)
	p.highContrast = contrast.Flags&1 != 0
	p.dpi = 96
	dpi := user.NewProc("GetDpiForWindow")
	if dpi.Find() == nil {
		if n, _, _ := dpi.Call(hwnd); n != 0 {
			p.dpi = int32(n)
		}
	}
	makeFont := func(face string, size, weight int32) uintptr {
		font, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-p.px(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(utf(face))))
		return font
	}
	p.heading = makeFont("Segoe UI", 16, 600)
	// Windows 10 uses the same glyph IDs in Segoe MDL2 Assets.
	face := "Segoe Fluent Icons"
	p.icons = makeFont(face, 18, 400)
	dc, _, _ := user.NewProc("GetDC").Call(hwnd)
	var actual [32]uint16
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, p.icons)
	gdi.NewProc("GetTextFaceW").Call(dc, 32, uintptr(unsafe.Pointer(&actual[0])))
	gdi.NewProc("SelectObject").Call(dc, old)
	user.NewProc("ReleaseDC").Call(hwnd, dc)
	if syscall.UTF16ToString(actual[:]) != face {
		gdi.NewProc("DeleteObject").Call(p.icons)
		face = "Segoe MDL2 Assets"
		p.icons = makeFont(face, 18, 400)
	}
	p.smallIcons = makeFont(face, 12, 400)
}

func (d *customDraw) icon(font uintptr, symbol rune, x, width int32, color uintptr) {
	old, _, _ := gdi.NewProc("SelectObject").Call(d.dc, font)
	d.text(string(symbol), rect{x, d.area.top, x + width, d.area.bottom}, color, 1)
	gdi.NewProc("SelectObject").Call(d.dc, old)
}

// Draw the rounded corners at device resolution. GDI RoundRect has no
// antialiasing, which is especially visible on the small switch thumbs.
func (d *customDraw) rounded(r rect, diam int32, color uintptr) {
	var graphics, path, brush uintptr
	if status, _, _ := plus.NewProc("GdipCreateFromHDC").Call(d.dc, uintptr(unsafe.Pointer(&graphics))); status != 0 {
		return
	}
	defer plus.NewProc("GdipDeleteGraphics").Call(graphics)
	plus.NewProc("GdipSetSmoothingMode").Call(graphics, 4)
	plus.NewProc("GdipSetPixelOffsetMode").Call(graphics, 4)
	argb := 0xff000000 | (color&0xff)<<16 | color&0xff00 | color>>16
	plus.NewProc("GdipCreateSolidFill").Call(argb, uintptr(unsafe.Pointer(&brush)))
	defer plus.NewProc("GdipDeleteBrush").Call(brush)
	plus.NewProc("GdipCreatePath").Call(0, uintptr(unsafe.Pointer(&path)))
	defer plus.NewProc("GdipDeletePath").Call(path)
	for i, corner := range [4][2]int32{{r.left, r.top}, {r.right - diam, r.top}, {r.right - diam, r.bottom - diam}, {r.left, r.bottom - diam}} {
		plus.NewProc("GdipAddPathArcI").Call(path, uintptr(corner[0]), uintptr(corner[1]), uintptr(diam), uintptr(diam), uintptr(math.Float32bits(float32(180+i*90))), uintptr(math.Float32bits(90)))
	}
	plus.NewProc("GdipClosePathFigure").Call(path)
	plus.NewProc("GdipFillPath").Call(graphics, brush, path)
}
func (d *customDraw) text(s string, r rect, color, flags uintptr) {
	gdi.NewProc("SetTextColor").Call(d.dc, color)
	user.NewProc("DrawTextW").Call(d.dc, uintptr(unsafe.Pointer(utf(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|0x8824)
}

func (p *panel) draw(d *customDraw) {
	dc, r := d.dc, d.area
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	bg, _, _ := user.NewProc("GetSysColorBrush").Call(5)
	user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), bg)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	var buf [256]uint16
	user.NewProc("GetWindowTextW").Call(d.control, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	caption := syscall.UTF16ToString(buf[:])
	const (
		ink       = 0x202020
		secondary = 0x595959
		accent    = 0xc46700 // COLORREF for #0067C4
		white     = 0xffffff
	)
	hot, pressed := d.state&0x40 != 0, d.state&1 != 0
	blue := uintptr(accent)
	if pressed {
		blue = 0x994f00
	} else if hot {
		blue = 0xd27619
	}
	font, _, _ := user.NewProc("SendMessageW").Call(d.control, 0x31, 0, 0)
	if d.id == idRoute && p.heading != 0 {
		font = p.heading
	}
	gdi.NewProc("SelectObject").Call(dc, font)
	px := p.px
	pad := px(12)
	h := r.bottom - r.top
	// Inset the focus indicator so it never crosses a rounded edge.
	focus := false
	if d.state&0x10 != 0 {
		flags, _, _ := user.NewProc("SendMessageW").Call(d.control, 0x129, 0, 0)
		focus = flags&1 == 0
	}
	if focus && d.id != idOK {
		d.rounded(r, px(8), ink)
		inset := px(2)
		d.rounded(rect{inset, inset, r.right - inset, r.bottom - inset}, px(6), white)
	}
	switch d.id {
	case idOK:
		d.rounded(r, px(8), blue)
		if focus {
			edge := px(3)
			d.rounded(rect{edge, edge, r.right - edge, r.bottom - edge}, px(5), white)
			edge += px(1)
			d.rounded(rect{edge, edge, r.right - edge, r.bottom - edge}, px(4), blue)
		}
		d.text(caption, r, white, 1)
	case idMouse, idKeyboard, idReset:
		if hot && !focus {
			d.rounded(r, px(8), 0xf7f7f7)
		}
		glyph := rune(0xe962) // Mouse
		if d.id == idKeyboard {
			glyph = 0xe765 // KeyboardClassic
		}
		if d.id == idReset {
			glyph = 0xe8ab // Switch
		}
		d.icon(p.icons, glyph, pad, px(20), secondary)
		r.left += px(44)
		r.right -= pad
		on, _, _ := user.NewProc("SendMessageW").Call(d.control, 0xf0, 0, 0)
		size := px(20)
		track := rect{r.right - 2*size, (h - size) / 2, r.right, (h-size)/2 + size}
		r.right = track.left - px(8)
		d.text(caption, r, ink, 0)
		x := track.left
		knobColor := uintptr(secondary)
		if on == 1 {
			d.rounded(track, size, blue)
			x += size
			knobColor = white
		} else {
			d.rounded(track, size, secondary)
			edge := px(1)
			d.rounded(rect{track.left + edge, track.top + edge, track.right - edge, track.bottom - edge}, size-2*edge, 0xfafafa)
		}
		inset := px(4)
		if hot {
			inset = px(3)
		}
		d.rounded(rect{x + inset, track.top + inset, x + size - inset, track.bottom - inset}, size-2*inset, knobColor)
	case idRoute, idDisplay:
		surface := uintptr(0xf8f7f6)
		if hot || p.expanded && d.id == idRoute {
			surface = 0xf3efeb
		}
		if pressed {
			surface = 0xeae6e2
		}
		if !focus {
			d.rounded(r, px(8), surface)
		}
		if d.id == idRoute {
			d.icon(p.icons, 0xe7f4, pad, px(20), accent) // TVMonitor
			r.left += px(44)
		} else {
			r.left += pad
		}
		if d.id == idDisplay || len(p.state.targets) > 1 {
			glyph := rune(0xe70d) // ChevronDown
			if d.id == idRoute && p.expanded {
				glyph = 0xe70e
			}
			d.icon(p.smallIcons, glyph, r.right-pad-px(16), px(16), secondary)
			r.right -= px(36)
		}
		d.text(caption, r, ink, 0)
	default:
		selected := d.id >= idFirstPort && int(d.id-idFirstPort) < len(p.state.targets) && p.state.targets[d.id-idFirstPort] == p.state.target
		if (selected || hot) && !focus {
			surface := uintptr(0xf7f7f7)
			if selected {
				surface = 0xfdf4eb
			}
			d.rounded(rect{0, px(1), r.right, r.bottom - px(1)}, px(8), surface)
		}
		if selected {
			d.icon(p.smallIcons, 0xe8fb, r.right-pad-px(16), px(16), accent)
		}
		r.left += px(44)
		r.right -= px(36)
		d.text(caption, r, ink, 0)
	}
}
