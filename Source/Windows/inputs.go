package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func validInput(code int) bool { return code > 0 && code < 255 }

func inputName(code int) string {
	names := [...]string{"", "VGA 1", "VGA 2", "DVI 1", "DVI 2", "复合视频 1", "复合视频 2", "S-Video 1", "S-Video 2", "调谐器 1", "调谐器 2", "调谐器 3", "分量视频 1", "分量视频 2", "分量视频 3", "DP 1", "DP 2", "HDMI 1", "HDMI 2"}
	if code > 0 && code < len(names) {
		return names[code]
	}
	return fmt.Sprintf("输入 0x%02X", code)
}

var vcpStart = regexp.MustCompile(`(?i)\bvcp\s*\(`)

// Only a top-level feature 60 in the VCP section describes input sources.
// In particular, 60 inside a color preset or another value list is data.
func capabilityInputs(caps string) []int {
	matches := vcpStart.FindAllStringIndex(caps, 2)
	if len(matches) != 1 {
		return nil
	}
	body := caps[matches[0][1]:]
	var codes []int
	for {
		body = strings.TrimSpace(body)
		if len(body) == 0 {
			return nil
		}
		if body[0] == ')' {
			return codes
		}
		end := strings.IndexAny(body, "() \t\n\r")
		if end <= 0 {
			return nil
		}
		feature := body[:end]
		body = strings.TrimSpace(body[end:])
		if !strings.HasPrefix(body, "(") {
			continue
		}
		values, rest, ok := strings.Cut(body[1:], ")")
		if !ok || strings.Contains(values, "(") {
			return nil
		}
		body = rest
		if feature != "60" {
			continue
		}
		if len(codes) > 0 {
			return nil
		}
		for _, raw := range strings.Fields(values) {
			n, err := strconv.ParseUint(raw, 16, 8)
			if err != nil || len(raw) > 2 || !validInput(int(n)) {
				return nil
			}
			if !slices.Contains(codes, int(n)) {
				codes = append(codes, int(n))
			}
		}
	}
}

type plan struct {
	source  int
	targets []int
	manual  bool
}

func planFor(source int, inputs []int) plan {
	p := plan{source: source}
	if !validInput(source) {
		return p
	}
	if !slices.Contains(inputs, source) || len(inputs) < 2 {
		p.manual = true
		inputs = []int{17, 18, 15, 16, 3, 4, 1, 2}
	}
	for _, v := range inputs {
		if validInput(v) && v != source && !slices.Contains(p.targets, v) {
			p.targets = append(p.targets, v)
		}
	}
	return p
}

type pair [2]int

func (p plan) preferred(last pair) int {
	if !p.manual && len(p.targets) == 1 {
		return p.targets[0]
	}
	for i, v := range last {
		if v == p.source && slices.Contains(p.targets, last[1-i]) {
			return last[1-i]
		}
	}
	// A matching connector is a suggestion, not a signal status.
	if !p.manual {
		for _, ports := range []pair{{17, 18}, {15, 16}, {3, 4}, {1, 2}} {
			for i, v := range ports {
				if v == p.source && slices.Contains(p.targets, ports[1-i]) {
					return ports[1-i]
				}
			}
		}
	}
	return 0
}

func readPair(file string) pair {
	if file != "" {
		data, err := os.ReadFile(file)
		if err == nil && len(data) == 2 {
			return pair{int(data[0]), int(data[1])}
		}
	}
	return pair{}
}

func savePair(file string, value pair) error {
	return savePreference(file, []byte{byte(value[0]), byte(value[1])})
}

func savePreference(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "ports-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), file)
}

type screen struct {
	name, prefs string
	device
	plan
}

func inputNames(codes []int) []string {
	var labels []string
	for _, v := range codes {
		labels = append(labels, inputName(v))
	}
	return labels
}

func selectScreen(screens []screen, prompt askUser, discover func(links) ([]peripheral, func(), error)) error {
	var names []string
	for _, s := range screens {
		names = append(names, s.name+" · "+inputName(s.source))
	}
	// Remember only an unambiguous device key, never an enumeration index.
	selected, lastFile := -1, ""
	if len(screens) > 1 {
		for _, s := range screens {
			if s.prefs != "" {
				lastFile = filepath.Join(filepath.Dir(s.prefs), "last-screen")
				break
			}
		}
		if lastFile != "" {
			if key, err := os.ReadFile(lastFile); err == nil {
				for i, s := range screens {
					if s.prefs != "" && filepath.Base(s.prefs) == string(key) {
						if selected >= 0 {
							selected = -1
							break
						}
						selected = i
					}
				}
			}
		}
	}
	change := false
	for {
		index := 0
		var err error
		if selected >= 0 && !change {
			index = selected
		} else if len(screens) > 1 {
			index, _, err = prompt("选择显示器", "", []string{"继续"}, names, false)
			if err != nil || index < 0 {
				return err
			}
		}
		s := screens[index]
		target := s.preferred(readPair(s.prefs))
		if target == 0 || (change && len(s.targets) > 1) {
			detail := s.name + " · 当前为 " + inputName(s.source)
			if s.manual {
				detail += "\n未获取完整接口列表，请按显示器上的标识选择。"
			}
			selected, _, err := prompt("选择目标信号源", detail, []string{"继续"}, inputNames(s.targets), false)
			if err != nil || selected < 0 {
				return err
			}
			target = s.targets[selected]
		}
		actions := []string{"切换信号源", "更改"}

		detail := ""
		if len(screens) > 1 {
			detail = s.name
		}
		if change {
			detail = strings.TrimSpace(detail + "\n可重新选择已勾选的三通道设备的通道。")
		}
		choice, linked, err := prompt(inputName(s.source)+" → "+inputName(target), detail, actions, nil, true)
		if err != nil || choice < 0 {
			return err
		}
		if choice == 1 {
			change = true
			continue
		}
		if linked != 0 {
			found, closeAll, err := discover(linked)
			if err != nil {
				return err
			}
			defer closeAll()
			if err := s.prepare(found, linked, s.prefs, target, prompt, change); err != nil {
				if err == cancelled {
					return nil
				}
				return err
			}
		}
		if err := s.switchInput(s.source, target); err != nil {
			return err
		}
		if lastFile != "" {
			var key string
			if s.prefs != "" {
				key = filepath.Base(s.prefs)
			}
			if err := savePreference(lastFile, []byte(key)); err != nil {
				return fmt.Errorf("信号源已切换，但未能保存显示器选择。")
			}
		}
		if s.prefs != "" && len(s.targets) > 1 {
			if err := savePair(s.prefs, pair{s.source, target}); err != nil {
				return fmt.Errorf("信号源已切换，但未能保存选择。")
			}
		}
		return nil
	}
}
