package main

import (
	"path/filepath"
	"testing"
)

func TestLinkPreferencesAcrossLaunches(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings", "links")
	s := screen{plan: planFor(17, []int{17, 18}), device: device{read: func() int { return 18 }, write: func(int) bool { t.Fatal("unexpected switch"); return false }}}
	for _, step := range []struct {
		initial, selected links
		action            int
	}{
		{0, mouse, 0}, {mouse, keyboard, -1}, {mouse, mouse | keyboard, 0}, {mouse | keyboard, keyboard, 0}, {keyboard, 0, 0}, {0, 0, -1},
	} {
		ask := func(_, _ string, _, _ []string, state *confirmation) (int, links, error) {
			if state == nil || state.linked != step.initial {
				t.Fatalf("unexpected initial preferences %+v", state)
			}
			return step.action, step.selected, nil
		}
		find := func(links) ([]peripheral, func(), error) { return nil, func() {}, nil }
		// Even an unavailable peripheral must not discard an explicit choice.
		err := selectScreen([]screen{s}, ask, find, file)
		if (err == nil) != (step.action < 0) {
			t.Fatal(err)
		}
	}
}

func TestWriteRecovery(t *testing.T) {
	for _, tc := range []struct {
		name     string
		accepted bool
		reads    []int
		writes   int
		ok       bool
	}{
		{"rejected then retry", false, []int{17, 17, 17, 18, 18}, 2, true},
		{"accepted but ignored", true, []int{17, 17, 17, 17, 17, 17, 17, 18, 18}, 2, true},
		{"unstable then original", true, []int{17, 18, 17, 17, 17, 17, 17, 17}, 1, false},
		{"lost response then original", false, []int{17, 0, 17, 17, 17}, 1, false},
		{"late acknowledgement", false, []int{17, 18, 18}, 1, true},
		{"unknown outcome", false, []int{17}, 1, false},
		{"different port", true, []int{17, 15, 17, 17, 17, 17, 17, 17}, 1, false},
		{"limit", false, []int{17, 17, 17, 17, 17, 17, 17, 17}, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes, moves := 0, 0
			d := device{read: func() int {
				if len(tc.reads) == 0 {
					return 0
				}
				v := tc.reads[0]
				tc.reads = tc.reads[1:]
				return v
			},
				write: func(target int) bool { writes++; return tc.accepted }, pause: func() {},
				devices: []peripheral{{kind: mouse, count: 2, current: 1, target: 2, check: func() bool { return true }, send: func(int) bool { moves++; return true }}}}
			err := d.switchInput(17, 18)
			if (err == nil) != tc.ok || writes != tc.writes || moves > 1 || (moves == 1) != tc.ok {
				t.Fatal(err, writes, moves)
			}
		})
	}
}

func TestReselectRouteAndRememberLinks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "links")
	base := filepath.Join(dir, "screen")
	source := 17
	s := screen{prefs: base, plan: planFor(source, []int{17, 18, 15}), device: device{
		read:  func() int { return source },
		write: func(target int) bool { source = target; return true },
		pause: func() {},
	}}
	if err := (peripheral{file: base + "-2-test-0f", target: 2}).remember(); err != nil {
		t.Fatal(err)
	}
	step := 0
	ask := func(_, _ string, buttons, options []string, state *confirmation) (int, links, error) {
		step++
		switch step {
		case 1:
			if len(buttons) != 1 || state.channels || state.target != 18 || len(state.targets) != 2 {
				t.Fatal("unexpected route controls")
			}
			state.target = state.targets[1]
			if !hasSavedChannel(base, state.target) {
				t.Fatal("missing channel")
			}
			state.reset = true
			return 0, keyboard, nil
		case 2:
			if len(options) != 2 || state != nil {
				t.Fatal("expected channels")
			}
			return 1, 0, nil
		case 3:
			if state.linked != keyboard || state.reset {
				t.Fatal("wrong defaults on reopen")
			}
			return -1, 0, nil
		default:
			t.Fatal("unexpected prompt")
		}
		return -1, 0, nil
	}
	moved := 0
	find := func(want links) ([]peripheral, func(), error) {
		if want != keyboard {
			t.Fatal(want)
		}
		return []peripheral{{kind: keyboard, key: "test", current: 1, count: 3, check: func() bool { return true }, send: func(v int) bool { moved = v; return true }}}, func() {}, nil
	}
	if err := selectScreen([]screen{s}, ask, find, file); err != nil || source != 15 || moved != 3 {
		t.Fatal(err, source, moved)
	}
	s.plan = planFor(source, []int{17, 18, 15})
	if err := selectScreen([]screen{s}, ask, find, file); err != nil || step != 3 {
		t.Fatal(err, step)
	}
}
