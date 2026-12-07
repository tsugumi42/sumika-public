package main

import (
	"github.com/egoist/mygo/ui"
	"sumika-native/internal/desksettings"
)

// workbenchColumnMax 是消息列、输入框的最大宽度。
const workbenchColumnMax = 752

type workbenchState struct {
	row            ui.Handle
	rowID, savedID string
	savedOffset    float32
	anchorID       string
	anchorOffset   float32
	shell          wbShell // 窗口外壳状态（workbench_shell.go）
}

func (a *app) workbenchAnchor(c *ui.Context, i int, row ui.Element) {
	w := &a.workbench
	if i < 0 || i >= len(a.msgs) {
		return
	}
	first, last := a.list.Visible()
	if i == first && first <= last {
		if w.rowID == a.msgs[i].id {
			bounds, list := w.row.Bounds(c), a.list.Bounds(c)
			if bounds.H > 0 && list.H > 0 {
				w.savedID, w.savedOffset = w.rowID, max(0, list.Y-bounds.Y)
			}
		} else {
			w.rowID = a.msgs[i].id
			c.AnimationFrame()
		}
		row.Bind(&w.row)
	}
	if w.anchorID != "" && a.msgs[i].id == w.anchorID {
		ui.Box(c.Key("switch-anchor")).Absolute().Top(w.anchorOffset).Size(1, 1).ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		w.anchorID = ""
	}
}

func (s *shell) loadMainView(st *desksettings.Store) {
	if _, err := st.MainView(); err != nil {
		s.logf("读界面开关出错，按工作台界面：%v", err)
	}
	material, merr := st.PanelMaterial()
	if merr != nil {
		s.logf("读面板材质出错，按液态玻璃：%v", merr)
	}
	look, lerr := st.Look()
	if lerr != nil {
		s.logf("读界面外观出错，按默认：%v", lerr)
	}
	panes, perr := st.ShellPanes()
	if perr != nil {
		s.logf("读栏位偏好出错，按默认：%v", perr)
	}
	s.a.post(func() {
		s.a.desktop = st
		s.a.workbench.shell.adoptPanes(panesFromDesk(panes))
		s.a.workbench.shell.adoptLook(look)
		s.a.workbench.shell.material = material
	})
}
