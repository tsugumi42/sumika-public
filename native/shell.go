package main

// 桌面宿主外壳：纯 Go Win32 系统托盘（internal/traywin）+ 本地回环 PWA 控制台（webctl）+ 命名管道控制接口（ctlserver）+ 后台宿主（host）。
// 零 mygo / GUI 窗口依赖；关停统一走 shutdown，按“关管道与 Web → 标退出心跳 → 存存储增量 → 关后台 → 放防休眠 → 关日志”顺序收尾。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	backend "sumika-native/internal/app"
	"sumika-native/internal/applog"
	"sumika-native/internal/ctlserver"
	"sumika-native/internal/desksettings"
	"sumika-native/internal/protocolctl"
	"sumika-native/internal/resstat"
	"sumika-native/internal/storagestat"
	"sumika-native/internal/traywin"
	"sumika-native/internal/watchdog"
	"sumika-native/internal/webctl"
)

// quitBudget 是整个退出的上限；超时按异常退出，退出码非零。
const quitBudget = 30 * time.Second

const (
	quitRunning = iota
	quitStopping
	quitStopped
)

type shell struct {
	opt   backend.Options
	demo  bool
	quiet bool
	host  *host
	tray  *traywin.Tray

	base       context.Context
	baseCancel context.CancelFunc

	lg               atomic.Pointer[applog.Root]
	unroute          atomic.Pointer[func()]
	noHostRedact     backend.LogRedactor
	noHostRedactOnce sync.Once

	settings    atomic.Pointer[desksettings.Store]
	autoRecv    atomic.Bool
	autoDelays  []time.Duration
	quickSettle time.Duration
	uiCallLimit time.Duration
	recvMu      sync.Mutex

	openAtLogin    func() bool
	setOpenAtLogin func(bool) error
	loginOn        atomic.Bool
	loginLoaded    atomic.Bool
	autostart      *watchdog.Autostart
	beat           atomic.Pointer[watchdog.Beater]

	quitApp       func()
	keepRunning   func(active bool)
	openConsoleFn func()

	storageMu  sync.Mutex
	storage    *storagestat.Service
	storageDir string

	resOnce sync.Once
	res     *resstat.Sampler

	ctlMu     sync.Mutex
	ctl       *ctlserver.Server
	ctlClosed bool
	ctlPipe   string

	webMu     sync.Mutex
	web       *webctl.Server
	webClosed bool
	proto     *protocolctl.Manager

	stateMu   sync.RWMutex
	hostState hostState
	quit      atomic.Int32
	shutOnce  sync.Once
	exitCode  atomic.Int32
}

func newShell(opt backend.Options, demo bool) *shell {
	ctx, cancel := context.WithCancel(context.Background())
	s := &shell{
		opt:        opt,
		demo:       demo,
		base:       ctx,
		baseCancel: cancel,
		openAtLogin: func() bool {
			return false
		},
		setOpenAtLogin: func(bool) error {
			return errors.New("当前环境未初始化开机自动启动")
		},
		keepRunning: traywin.KeepRunning,
	}
	s.quitApp = func() {
		if s.tray != nil {
			s.tray.Quit()
		}
	}
	return s
}

func (s *shell) baseCtx() context.Context {
	if s.base != nil {
		return s.base
	}
	return context.Background()
}

func (s *shell) currentState() hostState {
	if s.host != nil {
		return s.host.current()
	}
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.hostState
}

func (s *shell) refreshOpenAtLogin() bool {
	if s.openAtLogin == nil {
		return false
	}
	on := s.openAtLogin()
	s.loginOn.Store(on)
	s.loginLoaded.Store(true)
	return on
}

func (s *shell) toggleOpenAtLogin(on bool) {
	if s.setOpenAtLogin == nil {
		return
	}
	if err := s.setOpenAtLogin(on); err != nil {
		s.logf("改开机自动启动失败：%v", err)
		return
	}
	s.loginOn.Store(on)
	s.loginLoaded.Store(true)
}

func (s *shell) run() int {
	s.host = newHost(s.opt, s.applyHost)
	s.tray = traywin.New(traywin.Options{
		Tooltip:     "Sumika · 正在启动",
		IconPNG:     trayIconPNG,
		OnLeftClick: func() { go s.showMain() },
		BuildMenu:   s.menu,
		OnReady: func() {
			go s.startAll()
		},
	})
	if err := s.tray.Run(); err != nil {
		s.logf("托盘消息循环退出异常：%v", err)
	}
	s.shutdown()
	return int(s.exitCode.Load())
}

func (s *shell) startAll() {
	s.openLogAndRoute()
	s.initSettings()
	go s.startCtl()
	s.startWebCtl()
	if !s.quiet {
		s.showMain()
	}
	s.migrateAutostart()
	s.startHeartbeat()
	s.host.start()
	s.maybeAutoReceive()
}

func (s *shell) openLog() {
	if s.demo || s.lg.Load() != nil {
		return
	}
	lg, err := openDeskLog(s.opt, time.Now)
	if err != nil {
		return
	}
	lg.SetRedact(s.redactLine)
	s.lg.Store(lg)
	if s.host != nil {
		s.host.redactor.Refresh(s.host.opt)
		s.host.opt.Logs = lg
	}
}

func (s *shell) openLogAndRoute() {
	s.openLog()
	if lg := s.lg.Load(); lg != nil {
		restore := backend.RouteLogs(lg, s.redactLine)
		s.unroute.Store(&restore)
	}
}

func (s *shell) redactLine(line string) string {
	if s.host != nil {
		return s.host.redactor.Redact(line)
	}
	s.noHostRedactOnce.Do(func() { s.noHostRedact.Refresh(s.opt) })
	return s.noHostRedact.Redact(line)
}

func (s *shell) logf(format string, args ...any) {
	if lg := s.lg.Load(); lg != nil {
		if !lg.Enabled(applog.Desk, slog.LevelInfo) {
			return
		}
		lg.Masked(applog.Desk, slog.LevelInfo)("%s", s.redactLine(fmt.Sprintf(format, args...)))
		return
	}
	log.Printf("%s", s.redactLine(fmt.Sprintf(format, args...)))
}

func (s *shell) closeLog() {
	if restore := s.unroute.Swap(nil); restore != nil {
		(*restore)()
	}
	if lg := s.lg.Swap(nil); lg != nil {
		lg.Close()
	}
}

func (s *shell) applyHost(st hostState) {
	if s.quit.Load() == quitStopped {
		return
	}
	s.stateMu.Lock()
	s.hostState = st
	s.stateMu.Unlock()

	if s.keepRunning != nil && !s.demo {
		active := s.quit.Load() == quitRunning && (st.Phase == phaseReceiving || st.Phase == phaseLocal)
		s.keepRunning(active)
	}
	if s.tray != nil {
		tip := "Sumika · " + phaseText(st.Phase)
		if u := s.webURL(); u != "" {
			tip += " (" + u + ")"
		}
		s.tray.SetTooltip(tip)
	}
}

func phaseText(p string) string {
	switch p {
	case phaseStarting:
		return "正在检查后台"
	case phaseArchive:
		return "只看历史"
	case phaseLocal:
		return "本地可用（QQ 没开）"
	case phaseReceiving:
		return "接收中"
	case phaseSwitching:
		return "正在切换"
	case phaseBlocked:
		return "后台没在运行"
	case phaseStopping:
		return "正在退出"
	}
	return "已停"
}

// showMain 打开本地 PWA 控制台（取代原 mygo 主窗口）。
func (s *shell) showMain() {
	if s.openConsoleFn != nil {
		s.openConsoleFn()
		return
	}
	s.openWebConsole()
}

func (s *shell) oneClickConnect() {
	s.webMu.Lock()
	pm := s.proto
	s.webMu.Unlock()
	if pm == nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.baseCtx(), 90*time.Second)
	defer cancel()
	ctl := &ctlBackend{s: s}
	res := pm.OneClick(ctx, protocolctl.OneClickOptions{
		StartProtocol: true,
		LaunchQQ:      true,
		WaitInject:    6 * time.Second,
		StartReceive: func(c context.Context) error {
			r, err := ctl.ReceiveStart(c, 12*time.Second)
			if err != nil {
				return err
			}
			if !r.Receiving {
				return errors.New(r.Reason)
			}
			return nil
		},
	})
	if res.OK {
		s.logf("一键注入并连接完成：%s", res.Message)
	} else {
		s.logf("一键注入并连接未完成：%s", res.Message)
	}
}

// menu 每次右键弹出前按当前状态重建动态菜单。
func (s *shell) menu() []traywin.MenuItem {
	st := s.currentState()
	openLabel := "打开 Web 控制台（PWA）"
	if u := s.webURL(); u != "" {
		openLabel = "打开 Web 控制台（" + u + "）"
	}
	items := []traywin.MenuItem{
		{Label: openLabel, OnClick: func() { go s.showMain() }},
		{Separator: true},
		{Label: "状态：" + phaseText(st.Phase), Disabled: true},
	}
	if !s.demo {
		busy := s.quit.Load() != quitRunning || st.Phase == phaseStarting || st.Phase == phaseSwitching
		items = append(items, traywin.MenuItem{
			Label:    "一键注入并连接小号",
			Disabled: busy || st.Account == "",
			OnClick:  func() { go s.oneClickConnect() },
		})
		if st.Phase == phaseReceiving {
			items = append(items, traywin.MenuItem{
				Label:    "停止接收 QQ",
				Disabled: busy,
				OnClick:  func() { go s.host.stopReceive() },
			})
		} else {
			label := "开始接收 QQ"
			if st.Account != "" {
				label += "（" + st.Account + "）"
			}
			items = append(items, traywin.MenuItem{
				Label:    label,
				Disabled: busy || st.Account == "",
				OnClick:  func() { go s.host.startReceive() },
			})
		}
		autoOn := s.autoRecv.Load()
		items = append(items,
			traywin.MenuItem{Separator: true},
			traywin.MenuItem{
				Label:    "启动后自动接收 QQ",
				Checked:  autoOn,
				Disabled: s.settings.Load() == nil,
				OnClick:  func() { go s.setAutoReceive(!autoOn) },
			},
		)
	}
	loginOn := s.refreshOpenAtLogin()
	items = append(items,
		traywin.MenuItem{
			Label:   "开机自动启动",
			Checked: loginOn,
			OnClick: func() { go s.toggleOpenAtLogin(!loginOn) },
		},
		traywin.MenuItem{Separator: true},
		traywin.MenuItem{
			Label:   "退出 Sumika",
			OnClick: func() { s.quitApp() },
		},
	)
	return items
}

// shutdown 是唯一的同步退出收尾入口：关控制接口和 Web 控制台 → 标心跳退出 → 写回存储增量 → 收后台 → 释放防休眠与日志。
func (s *shell) shutdown() {
	s.shutOnce.Do(func() {
		s.closeCtl()
		s.closeWebCtl()
		s.quit.Store(quitStopping)
		if s.keepRunning != nil {
			s.keepRunning(false)
		}
		s.markQuitting()
		s.closeStorage()

		h := s.host
		done := make(chan error, 1)
		go func() {
			if h == nil {
				done <- nil
				return
			}
			done <- h.shutdown()
		}()
		select {
		case err := <-done:
			if err != nil {
				s.logf("退出时收后台出错：%v", err)
			}
		case <-time.After(quitBudget):
			s.logf("退出超过 %v 后台还没收完，按异常退出", quitBudget)
			s.exitCode.Store(1)
		}
		s.quit.Store(quitStopped)
		if s.baseCancel != nil {
			s.baseCancel()
		}
		s.closeLog()
	})
}
