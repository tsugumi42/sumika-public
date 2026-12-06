package main

import (
	"os"
	"path/filepath"

	backend "sumika-native/internal/app"
	"sumika-native/internal/loadstate"
)

type dataLocationState struct {
	current backend.RootLocation
	edit    string
	err     error
	notice  string
	busy    bool
	save    func(string)
	load    loadstate.Loader // "正在定位数据…"晚点才出现；页面第一次看到根目录没到时起算
}

// initDataLocation 在后台启动前固定根；之后改文件不会使日志和后台切到另一套数据。
func (s *shell) initDataLocation() {
	if s.demo {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		s.a.post(func() { s.a.location.err = err })
		return
	}
	s.initDataLocationFrom(filepath.Dir(exe))
}

func (s *shell) initDataLocationFrom(exeDir string) {
	if s.demo {
		return
	}
	loc, err := backend.ResourceRootFrom(s.opt.Root, exeDir)
	if err == nil {
		s.opt.Root = loc.Dir
		s.host.opt.Root = loc.Dir
	}
	s.a.post(func() {
		s.a.location = dataLocationState{current: loc, edit: loc.Dir, err: err,
			save: func(text string) { go s.writeDataLocation(exeDir, text) }}
	})
}

func (s *shell) writeDataLocation(exeDir, text string) {
	if s.demo {
		return
	}
	err := backend.WriteRootFile(exeDir, text)
	s.a.post(func() {
		p := &s.a.location
		p.busy = false
		if err != nil {
			p.notice = "保存失败：" + err.Error()
			return
		}
		p.notice = "已保存，重启生效"
		if p.current.Source == "命令行 -root" {
			p.notice += "；下次启动请移除 -root"
		}
	})
}
