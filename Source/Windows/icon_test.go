package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"testing"
)

// Windows derives the mask from the alpha channel of each embedded PNG.
// Check every scale, including sizes used by high-DPI desktops.
func TestWindowsIconTransparency(t *testing.T) {
	b, err := os.ReadFile("SwitchTap.ico")
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	if len(b) < 6 || le.Uint16(b[2:]) != 1 {
		t.Fatal("invalid ICO header")
	}
	count := int(le.Uint16(b[4:]))
	if count == 0 || len(b) < 6+count*16 {
		t.Fatal("invalid icon directory")
	}
	for i := 0; i < count; i++ {
		entry := b[6+16*i:]
		offset := int(le.Uint32(entry[12:]))
		end := offset + int(le.Uint32(entry[8:]))
		if end > len(b) {
			t.Fatal("truncated icon")
		}
		img, err := png.Decode(bytes.NewReader(b[offset:end]))
		if err != nil {
			t.Fatal(err)
		}
		width := img.Bounds().Dx()
		for _, x := range []int{0, width - 1} {
			for _, y := range []int{0, width - 1} {
				if _, _, _, alpha := img.At(x, y).RGBA(); alpha != 0 {
					t.Fatalf("%dpx corner (%d,%d) is not transparent", width, x, y)
				}
			}
		}
		if _, _, _, alpha := img.At(width/2, width/2).RGBA(); alpha != 0xffff {
			t.Fatalf("%dpx center is not opaque", width)
		}
	}
}
