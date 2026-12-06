package main

// 设置页“平台账号”里主人 QQ 私聊审批的开关（规格-主人QQ私聊审批）：默认关，打开后离开时审批会发到你的 QQ 私聊、回复同意就批。
// 值走设置注册表（和输入框底行的审批方式同一条写入路径）：读一次拿版本号，写成功才改显示，失败值不变、下一帧重读。
// 说明那一行写明风险（QQ 号被盗就能批），来自设置项表里的常驻说明；这里不再另写一遍。

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/winshell"
)

const (
	remoteApprovalKey     = "qq.remoteApproval.enabled"
	remoteApprovalAwayKey = "qq.remoteApproval.awayAfterSeconds"
)

type remoteApprovalUI struct {
	gen      uint64
	asked    bool
	busy     bool
	known    bool
	enabled  bool
	readOnly string
	version  api.SettingsVersion
	note     string
	loadErr  string
}

// remoteApprovalRow 画开关一行。后台没有设置注册表（演示、旧数据源）返回 false，交回只读的普通行。
func (a *app) remoteApprovalRow(c *ui.Context, it api.Result[api.Setting]) bool {
	reg, ok := a.reader.(api.SettingsRegistry)
	if !ok || it.State != api.Ready && it.State != api.Unsupported {
		return false
	}
	a.ensureReg(reg)
	st := &a.remoteUI
	s := it.Value
	name := s.Name
	if name == "" {
		name = s.Key
	}
	hint := s.Help
	switch {
	case st.loadErr != "":
		hint = "读不到：" + st.loadErr
	case st.note != "":
		hint = st.note
	case st.readOnly != "":
		hint = st.readOnly
	}
	disabled := a.reg.busy || !st.known || st.readOnly != ""
	onChange := func(v bool) {
		if !a.reg.busy && st.known && v != st.enabled {
			a.writeReg(reg, remoteApprovalKey, v)
		}
	}
	id := "setting-" + s.Key
	if k := a.settingsKit(); k != nil {
		k.Row(c, id, name, hint, func() { k.SwitchValue(c, id+"-switch", name, st.enabled, disabled, onChange) })
		return true
	}
	a.settingsToggle(c, id, name, st.enabled, disabled, onChange)
	return true
}

// remoteApprovalAwayRow 画“离开多久后发到 QQ”的行内档位滑块（0=立即，15/30/60/120/300/600 秒，零弹窗）。
func (a *app) remoteApprovalAwayRow(c *ui.Context, kit *winshell.Kit, it api.Result[api.Setting]) bool {
	reg, ok := a.reader.(api.SettingsRegistry)
	if !ok || it.State != api.Ready && it.State != api.Unsupported {
		return false
	}
	st := a.ensureReg(reg)
	fallback := 60
	if n, ok := it.Value.Value.(int); ok {
		fallback = n
	} else if f, ok := it.Value.Value.(float64); ok {
		fallback = int(math.Round(f))
	}
	val, known := st.intVal(remoteApprovalAwayKey, fallback)
	ro := st.readOnlyReason(remoteApprovalAwayKey)
	disabled := st.busy || !known || ro != ""
	name := it.Value.Name
	if name == "" {
		name = "离开多久后发到 QQ"
	}
	id := "setting-" + remoteApprovalAwayKey
	kit.Row(c, id, name, st.hint(remoteApprovalAwayKey, ""), func() {
		kit.SliderControl(c, id+"-ctl", name, float64(val), winshell.SliderSpec{
			Stops:           sliderStopsWith([]float64{0, 15, 30, 60, 120, 300, 600}, float64(val)),
			Ticks:           true,
			CommitOnRelease: true,
			Disabled:        disabled,
			Format: func(v float64) string {
				n := int(math.Round(v))
				if n == 0 {
					return "立即"
				}
				return fmt.Sprintf("%d 秒", n)
			},
		}, func(next float64) {
			n := max(0, min(600, int(math.Round(next))))
			if !disabled && n != val {
				a.writeReg(reg, remoteApprovalAwayKey, n)
			}
		})
	})
	return true
}

func (st *remoteApprovalUI) apply(v api.SettingsView) {
	st.version = v.Version
	for _, item := range v.Items {
		if item.Key != remoteApprovalKey {
			continue
		}
		if on, ok := item.Value.(bool); ok {
			st.enabled, st.known = on, true
		}
		st.readOnly = ""
		if item.ReadOnly {
			st.readOnly = item.Reason
			if st.readOnly == "" {
				st.readOnly = "这里只能看"
			}
		}
	}
}
