package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestCapabilities(t *testing.T) {
	for _, tc := range []struct {
		caps string
		want []int
	}{
		{"(prot(monitor)model(60(01 03))vcp(10 14(05 06) 60(0F 11 12 11) 62)mswhql(1))", []int{15, 17, 18}},
		{"VCP ( 60 (0f 10) 12 )", []int{15, 16}},
		{"(vcp(14(60 0f 11) 62))", nil},
		{"(vcp(60(11 xx 12)))", nil},
		{"(vcp(60(11 12)", nil},
		{"(vcp(60(11 12) 60(0f 10)))", nil},
		{"(vcp(60(11 00 FF)))", nil},
		{"(cmds(60(11 12)))", nil},
	} {
		if got := capabilityInputs(tc.caps); !slices.Equal(got, tc.want) {
			t.Errorf("%s got %v", tc.caps, got)
		}
	}
}
func TestSelection(t *testing.T) {
	ports := []int{15, 16, 17, 18}
	for _, tc := range []struct{ source, want int }{{17, 18}, {18, 17}, {15, 16}, {16, 15}} {
		if planFor(tc.source, ports).preferred(pair{}) != tc.want {
			t.Fatal(tc)
		}
	}
	if planFor(17, ports).preferred(pair{17, 15}) != 15 || planFor(17, []int{15, 16, 17}).preferred(pair{}) != 0 {
		t.Fatal("wrong recommendation")
	}
	if p := planFor(17, []int{15, 17}); p.manual || !slices.Equal(p.targets, []int{15}) {
		t.Fatal(p)
	}
	for _, list := range [][]int{nil, {15, 16}, {17}} {
		p := planFor(17, list)
		if !p.manual || len(p.targets) < 2 || slices.Contains(p.targets, 17) || p.preferred(pair{}) != 0 {
			t.Fatal(p)
		}
	}
	if p := planFor(255, nil); len(p.targets) != 0 {
		t.Fatal(p)
	}
	if p := planFor(15, []int{15, 17, 18}); p.preferred(pair{17, 18}) != 0 || p.preferred(pair{18, 15}) != 18 {
		t.Fatal(p)
	}
}
func TestRememberPair(t *testing.T) {
	file := filepath.Join(t.TempDir(), "prefs", "ports")
	if err := savePair(file, pair{17, 15}); err != nil {
		t.Fatal(err)
	}
	p := readPair(file)
	if planFor(15, nil).preferred(p) != 17 || planFor(17, nil).preferred(p) != 15 || planFor(17, []int{17, 18, 16}).preferred(p) != 18 {
		t.Fatal(p)
	}
}

func TestChoosePhysicalDisplayAndCorrectRememberedRoute(t *testing.T) {
	first := screen{name: "first", plan: planFor(15, []int{15, 16})}
	source := 17
	writes := 0
	second := screen{name: "second", prefs: filepath.Join(t.TempDir(), "second"), plan: planFor(source, nil), device: device{
		read:  func() int { return source },
		write: func(v int) bool { writes++; source = v; return true },
		pause: func() {},
	}}
	if err := savePair(second.prefs, pair{17, 18}); err != nil {
		t.Fatal(err)
	}
	// Select the second display, change the remembered target, then choose DP 1.
	steps := []struct{ options, choice int }{{2, 1}, {0, 1}, {2, 1}, {0, 0}}
	prompt := func(_, _ string, buttons, options []string, state *confirmation) (int, links, error) {
		if len(steps) == 0 || len(options) != steps[0].options {
			t.Fatalf("unexpected choice %v", options)
		}
		choice := steps[0].choice
		if state != nil && choice == 0 && writes == 0 {
			state.target = state.targets[1]
		}
		steps = steps[1:]
		return choice, 0, nil
	}
	if err := selectScreen([]screen{first, second}, prompt, nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 0 || writes != 1 || source != 15 || readPair(second.prefs) != (pair{17, 15}) {
		t.Fatal("wrong monitor or target")
	}
	// Enumeration order changed. The only remaining prompt is confirmation.
	second.plan = planFor(source, nil)
	steps = append(steps, struct{ options, choice int }{0, 0})
	if err := selectScreen([]screen{second, first}, prompt, nil, ""); err != nil || writes != 2 || source != 17 {
		t.Fatal("saved monitor or reverse route lost")
	}
}

func TestCancelAndUnsupportedPort(t *testing.T) {
	d := device{inputs: []int{17, 15}, read: func() int { return 17 }, write: func(int) bool { t.Fatal("unexpected write"); return false }}
	if d.switchInput(17, 18) == nil {
		t.Fatal("absent target was allowed")
	}
	prompt := func(_, _ string, buttons, options []string, state *confirmation) (int, links, error) {
		if len(options) > 0 || state == nil {
			t.Fatal("unexpected setup")
		}
		return -1, 0, nil
	}
	if err := selectScreen([]screen{{plan: planFor(17, d.inputs), device: d}}, prompt, nil, ""); err != nil {
		t.Fatal(err)
	}
}
