package main

import (
	"fmt"
	"slices"
	"strings"
)

const inputReadFailure = "无法读取信号源。请检查视频线，并确认显示器已开启 DDC/CI。"

type device struct {
	inputs  []int
	read    func() int
	write   func(int) bool
	pause   func()
	devices []peripheral
}

// Retry failed reads only before writing. After a write, missing replies
// are part of the switch confirmation protocol.
func (d device) readSource() int {
	source := d.read()
	for retry := 0; !validInput(source) && retry < 4; retry++ {
		d.pause()
		source = d.read()
	}
	return source
}

func (d device) switchInput(source, target int) error {
	if !validInput(source) {
		return fmt.Errorf("%s", inputReadFailure)
	}
	if !validInput(target) || target == source || !slices.Contains(planFor(source, d.inputs).targets, target) {
		return fmt.Errorf("目标信号源无效，未切换。")
	}
	for _, p := range d.devices {
		if p.target < 1 || p.target > p.count || p.target == p.current || !p.check() {
			return fmt.Errorf("%s连接或通道已变化，未切换。", p.kind)
		}
	}
	current := d.readSource()
	if !validInput(current) {
		return fmt.Errorf("%s", inputReadFailure)
	}
	if current != source {
		return fmt.Errorf("信号源已变化，未切换。请重新打开 SwitchTap。")
	}
	if err := d.applyInput(source, target); err != nil {
		return err
	}
	var failed, unsaved []string
	for _, p := range d.devices {
		if !p.check() || !p.send(p.target) {
			failed = append(failed, p.kind.String())
		} else if p.remember() != nil {
			unsaved = append(unsaved, p.kind.String())
		}
	}
	var notes []string
	if len(failed) > 0 {
		notes = append(notes, strings.Join(failed, "、")+"未确认切换，请手动检查通道。")
	}
	if len(unsaved) > 0 {
		notes = append(notes, "未能保存"+strings.Join(unsaved, "、")+"通道。")
	}
	if len(notes) > 0 {
		return fmt.Errorf("已发送切换到 %s 的指令。%s", inputName(target), strings.Join(notes, ""))
	}
	return nil
}

// A failed API call can still reach the monitor. Only retry an absolute
// selection while every reply still identifies the original input.
func (d device) applyInput(source, target int) error {
	accepted := d.write(target)
	retryAfter := 2
	if accepted {
		retryAfter = 6
	}
	unchanged := true
	silent := accepted && len(d.devices) > 0
	stable := 0
	for attempt := 1; attempt <= 20; attempt++ {
		d.pause()
		input := d.read()
		if validInput(input) && input != source && input != target {
			return fmt.Errorf("显示器已切到其他接口，已停止联动。")
		}
		unchanged = unchanged && input == source
		silent = silent && input == 0
		if input == target {
			stable++
		} else {
			stable = 0
		}
		// Some displays stop answering on the old port immediately.
		if stable == 2 || (silent && attempt == 3) {
			return nil
		}
		if unchanged && attempt == retryAfter {
			accepted = d.write(target)
			silent = accepted && len(d.devices) > 0
			attempt = 0
			unchanged = false // Never issue a third write.
		}
	}
	return fmt.Errorf("未确认 %s 已稳定，请检查显示器。未发送外设切换指令。", inputName(target))
}
