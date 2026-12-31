package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentPeripherals(t *testing.T) {
	for _, selected := range []links{0, mouse, keyboard, mouse | keyboard} {
		source := 17
		moved := links(0)
		s := screen{device: device{read: func() int { return source }, write: func(v int) bool { source = v; return true }, pause: func() {}}, plan: planFor(17, []int{17, 18})}
		ask := func(string, string, []string, []string, *confirmation) (int, links, error) { return 0, selected, nil }
		find := func(want links) ([]peripheral, func(), error) {
			if want == 0 || want != selected {
				t.Fatal("unexpected discovery")
			}
			var found []peripheral
			for _, k := range []links{mouse, keyboard} {
				if want&k != 0 {
					found = append(found, peripheral{kind: k, current: 1, count: 2, check: func() bool { return true }, send: func(v int) bool {
						if v != 2 {
							t.Fatal(v)
						}
						moved |= k
						return true
					}})
				}
			}
			return found, func() {}, nil
		}
		if err := selectScreen([]screen{s}, ask, find, ""); err != nil || source != 18 || moved != selected {
			t.Fatal(err, source, moved, selected)
		}
	}
}
func TestPartialAndBlocked(t *testing.T) {
	for _, before := range []bool{true, false} {
		source := 17
		moved := false
		d := device{read: func() int { return source }, write: func(v int) bool { source = v; return true }, pause: func() {}, devices: []peripheral{
			{kind: mouse, count: 2, current: 1, target: 2, check: func() bool { return !before && source == 17 }, send: func(int) bool { t.Fatal("stale"); return false }},
			{kind: keyboard, count: 2, current: 1, target: 2, check: func() bool { return true }, send: func(int) bool { moved = true; return true }},
		}}
		err := d.switchInput(17, 18)
		if err == nil || !strings.Contains(err.Error(), "鼠标") || before != (source == 17) || before == moved {
			t.Fatal(err, source, moved)
		}
	}
}
func TestThreeChannels(t *testing.T) {
	base := filepath.Join(t.TempDir(), "display")
	p := peripheral{kind: keyboard, key: "a", count: 3, current: 2}
	asked := 0
	ask := func(_, _ string, buttons, options []string, _ *confirmation) (int, links, error) {
		asked++
		if len(options) != 2 {
			t.Fatal("no guessing")
		}
		return 1, 0, nil
	}
	if err := p.configure(base, 18, ask, false); err != nil || p.target != 3 {
		t.Fatal(err, p.target)
	}
	if err := p.remember(); err != nil {
		t.Fatal(err)
	}
	if err := p.configure(base, 18, ask, false); err != nil || p.target != 3 || asked != 1 {
		t.Fatal(err, asked)
	}
	if err := p.configure(base, 18, ask, true); err != nil || asked != 2 {
		t.Fatal("change did not prompt")
	}
	for _, file := range []string{base + "2", ""} {
		if err := p.configure(file, 18, ask, false); err != nil {
			t.Fatal(err)
		}
	}
	p.key = "b"
	if err := p.configure(base, 18, ask, false); err != nil || asked != 5 {
		t.Fatal(err, asked)
	}
}

func TestMatchHIDReply(t *testing.T) {
	for _, n := range []int{7, 20} {
		r := make([]byte, n)
		r[0], r[1], r[2], r[3] = 0x10, 2, 1, 13
		if n == 20 {
			r[0] = 0x11
		}
		if ok, _ := matchHIDReply(r, 2, 1, 13, nil); !ok {
			t.Fatal("reply rejected")
		}
		if ok, _ := matchHIDReply(r, 1, 1, 13, nil); ok {
			t.Fatal("foreign slot")
		}
		r[2], r[3], r[4] = 0xff, 1, 13
		if ok, bad := matchHIDReply(r, 2, 1, 13, nil); ok || !bad {
			t.Fatal("error packet")
		}
	}
	r := make([]byte, 20)
	copy(r, []byte{0x11, 0xff, 0x83, 0xb5, 0x22})
	for _, slot := range []byte{0x21, 0x22} {
		ok, _ := matchHIDReply(r, 0xff, 0x83, 0xb5, []byte{slot})
		if ok != (slot == 0x22) {
			t.Fatal("pairing mismatch")
		}
	}
}
func TestMissingOrAmbiguous(t *testing.T) {
	for _, found := range [][]peripheral{nil, {{kind: keyboard}, {kind: keyboard}}, {{kind: mouse}}} {
		var d device
		if err := d.prepare(found, keyboard, "", 17, nil, false); err == nil {
			t.Fatal("missing or ambiguous keyboard")
		}
	}
}
