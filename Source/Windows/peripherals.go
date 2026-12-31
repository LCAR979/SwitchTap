package main

import (
	"errors"
	"fmt"
	"os"
)

type links uint8

const (
	mouse    links = 1
	keyboard links = 2
)

func (k links) String() string {
	if k == mouse {
		return "鼠标"
	}
	if k == keyboard {
		return "键盘"
	}
	return "鼠标和键盘"
}

type askUser func(string, string, []string, []string, *confirmation) (int, links, error)
type peripheral struct {
	kind                   links
	key, file              string
	count, current, target int
	check                  func() bool
	send                   func(int) bool
}

var cancelled = errors.New("cancelled")

func (p *peripheral) configure(base string, input int, ask askUser, change bool) error {
	p.file = ""
	if p.current < 1 || p.current > p.count || p.count < 2 || p.count > 3 {
		return fmt.Errorf("%s通道信息异常，未切换。", p.kind)
	}
	if p.count == 2 {
		p.target = 3 - p.current
		return nil
	}
	if base != "" && p.key != "" {
		p.file = fmt.Sprintf("%s-%d-%s-%02x", base, p.kind, p.key, input)
		if b, e := os.ReadFile(p.file); !change && e == nil && len(b) == 1 && b[0] >= 1 && b[0] <= 3 && int(b[0]) != p.current {
			p.target = int(b[0])
			return nil
		}
	}
	var channels []int
	var labels []string
	for i := 1; i <= p.count; i++ {
		if i != p.current {
			channels = append(channels, i)
			labels = append(labels, fmt.Sprintf("通道 %d", i))
		}
	}
	index, _, err := ask("选择"+p.kind.String()+"通道", fmt.Sprintf("%s · %s当前在通道 %d", inputName(input), p.kind, p.current), []string{"继续"}, labels, nil)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(channels) {
		return cancelled
	}
	p.target = channels[index]
	return nil
}

func (p peripheral) remember() error {
	if p.file == "" {
		return nil
	}
	return savePreference(p.file, []byte{byte(p.target)})
}

func (d *device) prepare(found []peripheral, want links, base string, input int, ask askUser, change bool) error {
	for _, kind := range []links{mouse, keyboard} {
		if want&kind == 0 {
			continue
		}
		var chosen *peripheral
		for i := range found {
			if found[i].kind != kind {
				continue
			}
			if chosen != nil {
				return fmt.Errorf("检测到多个可切换的%s，请只保留一个连接。", kind)
			}
			chosen = &found[i]
		}
		if chosen == nil {
			return fmt.Errorf("未检测到支持通道切换的%s。请检查蓝牙或 Unifying 接收器，或取消勾选。", kind)
		}
		if err := chosen.configure(base, input, ask, change); err != nil {
			return err
		}
		d.devices = append(d.devices, *chosen)
	}
	return nil
}

// Receiver pairing replies echo the requested slot in the first parameter.
func matchHIDReply(r []byte, slot, feature, fn byte, params []byte) (matched, rejected bool) {
	if !((len(r) == 7 && r[0] == 0x10) || (len(r) == 20 && r[0] == 0x11)) || r[1] != slot {
		return false, false
	}
	if (r[2] == 0xff || r[2] == 0x8f) && r[3] == feature && r[4] == fn {
		return false, true
	}
	if r[2] != feature || r[3] != fn {
		return false, false
	}
	if feature == 0x83 && fn == 0xb5 && (len(r) != 20 || len(params) == 0 || r[4] != params[0]) {
		return false, false
	}
	return true, false
}
