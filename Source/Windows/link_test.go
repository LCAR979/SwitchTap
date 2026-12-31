package main

import "testing"

func TestSwitch(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		start, target, mouse int
		reads                []int
		written, moved       int
		success              bool
	}{
		{"DP to HDMI", 15, 17, 0, []int{15, 17, 17}, 17, 0, true},
		{"same", 15, 15, 0, []int{15}, 0, 0, false},
		{"invalid target", 15, 255, 0, []int{15}, 0, 0, false},
		{"forward", 17, 18, 2, []int{17, 18, 18, 18}, 18, 1, true},
		{"reverse", 18, 17, 1, []int{18, 17, 17, 17}, 17, 2, true},
		{"independent", 17, 18, 1, []int{17, 18, 18, 18}, 18, 2, true},
		{"display only", 17, 18, 0, []int{17, 18, 18, 18}, 18, 0, true},
		{"unsupported", 0, 17, 0, nil, 0, 0, false},
		{"stale direction", 17, 18, 2, []int{18}, 0, 0, false},
		{"read recovers", 18, 17, 1, []int{0, 18, 17, 17}, 17, 2, true},
		{"last retry succeeds", 18, 17, 1, []int{0, 0, 18, 17, 17}, 17, 2, true},
		{"slow monitor", 18, 17, 1, []int{0, 255, 0, 0, 18, 17, 17}, 17, 2, true},
		{"retry limit", 18, 17, 1, []int{0, 0, 0, 0, 0, 18, 17, 17}, 0, 0, false},
		{"changed during retry", 18, 17, 1, []int{0, 17, 18, 17, 17}, 0, 0, false},
		{"read failed", 18, 17, 1, []int{0}, 0, 0, false},
		{"offline", 18, 17, 1, []int{18}, 17, 2, true},
		{"offline display only", 18, 17, 0, []int{18}, 17, 0, false},
		{"offline after confirmation", 18, 17, 1, []int{18, 17, 17}, 17, 2, true},
		{"unstable", 18, 17, 1, []int{18, 17, 0, 17}, 17, 0, false},
		{"transient", 18, 17, 2, []int{18, 0, 17, 17, 17}, 17, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := tc.reads
			written, moved := 0, 0
			d := device{
				read: func() int {
					if len(reads) == 0 {
						return 0
					}
					v := reads[0]
					reads = reads[1:]
					return v
				},
				write: func(v int) bool {
					if written != 0 {
						t.Fatal("second write")
					}
					written = v
					return true
				},
				pause: func() {},
			}
			if tc.mouse != 0 {
				d.devices = []peripheral{{kind: mouse, count: 2, current: tc.mouse, target: 3 - tc.mouse, check: func() bool { return true }, send: func(v int) bool { moved = v; return true }}}
			}
			err := d.switchInput(tc.start, tc.target)
			if (err == nil) != tc.success || written != tc.written || moved != tc.moved {
				t.Fatalf("write=%d move=%d err=%v", written, moved, err)
			}
		})
	}
}

func TestMouseRechecked(t *testing.T) {
	read := 17
	ch := 1
	d := device{
		read:    func() int { return read },
		write:   func(v int) bool { read = v; ch = 2; return true },
		pause:   func() {},
		devices: []peripheral{{kind: mouse, count: 2, current: 1, target: 2, check: func() bool { return ch == 1 }, send: func(int) bool { t.Fatal("channel changed during switch"); return false }}},
	}
	if d.switchInput(17, 18) == nil {
		t.Fatal("expected warning")
	}
}
