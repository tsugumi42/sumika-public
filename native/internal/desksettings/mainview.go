package desksettings

import (
	"encoding/json"
	"fmt"
)

const (
	keyMainView       = "mainView"
	MainViewLegacy    = "legacy"
	MainViewWorkbench = "workbench"
)

// MainView 读桌面界面模式。旧界面已退役：没有这项、文件不存在、值为 workbench，
// 以及历史文件里残留的 legacy，均静默返回 workbench 且不报错。
// 仅在文件损坏、非字符串或出现未知值时返回错误，供宿主记日志。
func (s *Store) MainView() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.load()
	if err != nil {
		return MainViewWorkbench, err
	}
	raw, ok := m[keyMainView]
	if !ok {
		return MainViewWorkbench, nil
	}
	var view string
	if err := json.Unmarshal(raw, &view); err != nil {
		return MainViewWorkbench, fmt.Errorf("%s 里的 %s 不是字符串", s.File(), keyMainView)
	}
	if view == MainViewLegacy || view == MainViewWorkbench {
		return MainViewWorkbench, nil
	}
	return MainViewWorkbench, fmt.Errorf("%s 里的 %s 不是 %s 或 %s", s.File(), keyMainView, MainViewLegacy, MainViewWorkbench)
}

// SetMainView 只接受 workbench（旧界面已退役）。其他键原样留着。
func (s *Store) SetMainView(view string) error {
	if view != MainViewWorkbench {
		return fmt.Errorf("界面只能是 %s", MainViewWorkbench)
	}
	return s.setKey(keyMainView, view)
}
