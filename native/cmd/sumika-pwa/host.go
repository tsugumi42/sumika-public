package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sumika-native/internal/api"
	backend "sumika-native/internal/app"
	"sumika-native/internal/applog"
	"sumika-native/internal/config"
	"sumika-native/internal/ctlproto"
	"sumika-native/internal/ctlserver"
	"sumika-native/internal/datalock"
	"sumika-native/internal/desksettings"
	"sumika-native/internal/filelog"
	"sumika-native/internal/paths"
	"sumika-native/internal/protocolctl"
	"sumika-native/internal/secrets"
	"sumika-native/internal/toolchain"
	"sumika-native/internal/traywin"
	"sumika-native/internal/watchdog"
	"sumika-native/internal/webctl"
)

const (
	appName                   = "Sumika"
	deskLogPrefix             = "desk"
	protocolPasswordSecretKey = "protocol.webui.password"

	phaseStarting  = "starting"
	phaseArchive   = "archive"
	phaseLocal     = "local"
	phaseReceiving = "receiving"
	phaseSwitching = "switching"
	phaseBlocked   = "blocked"
	phaseStopping  = "stopping"
	phaseStopped   = "stopped"
)

var (
	longDigits        = regexp.MustCompile(`[0-9]{5,}`)
	autoReceiveDelays = []time.Duration{
		5 * time.Second,
		10 * time.Second,
		20 * time.Second,
		40 * time.Second,
		time.Minute,
		time.Minute,
		time.Minute,
	}
)

type hostState struct {
	Phase            string
	Mode             backend.Mode
	Reader           api.Reader
	Reason           string
	Account          string
	NoRecv           string
	Accounts         int
	StoreUnavailable []string
}

type receiveOutcome int

const (
	receiveStarted receiveOutcome = iota
	receiveAlready
	receiveCancelled
	receiveNoAccount
	receiveBlocked
	receiveOpenFailed
	receiveLocalBusy
	receiveLocalNotReady
)

type receiveResult struct {
	Outcome receiveOutcome
	Err     error
}

func (r receiveResult) Retryable() bool {
	switch r.Outcome {
	case receiveOpenFailed, receiveLocalBusy, receiveLocalNotReady:
		return true
	}
	return false
}

type receiveChoice struct {
	account string
	count   int
	reason  string
}

// pwaHost owns the pure-Go Sumika backend lifecycle, loopback PWA HTTP/SSE control plane,
// local named-pipe ctlserver, protocol supervisor, and desktop settings without any GUI toolkit.
type pwaHost struct {
	opt       backend.Options
	watchedBy string
	onState   func(hostState)
	onQuit    func()

	ctx    context.Context
	cancel context.CancelFunc

	op        sync.Mutex
	cur       *backend.App
	desk      *backend.Desktop
	mode      backend.Mode
	localOnly bool
	account   string
	qqCount   int
	noRecv    string
	stopR     context.CancelFunc
	runCh     chan error

	stateMu          sync.RWMutex
	state            hostState
	storeUnavailable []string

	redactor backend.LogRedactor
	lg       atomic.Pointer[applog.Root]
	settings atomic.Pointer[desksettings.Store]
	autoRecv atomic.Bool
	recvMu   sync.Mutex
	autost   *watchdog.Autostart
	beat     atomic.Pointer[watchdog.Beater]

	proto *protocolctl.Manager

	ctlMu     sync.Mutex
	ctl       *ctlserver.Server
	ctlClosed bool

	webMu     sync.Mutex
	web       *webctl.Server
	webClosed bool

	quitOnce     sync.Once
	shutdownOnce sync.Once
	autoDelays   []time.Duration
	disablePipe  bool
	disableBeat  bool
	disablePower bool
	openURLFn    func(string) error
}

func newPWAHost(opt backend.Options, watchedBy string, onState func(hostState), onQuit func()) *pwaHost {
	ctx, cancel := context.WithCancel(context.Background())
	h := &pwaHost{
		opt:       opt,
		watchedBy: watchedBy,
		onState:   onState,
		onQuit:    onQuit,
		ctx:       ctx,
		cancel:    cancel,
		qqCount:   -1,
	}
	h.initAutostart()
	h.proto = protocolctl.NewManager(protocolctl.Options{
		LoadConfig: h.protocolSourceConfig,
		Logf:       h.logf,
	})
	return h
}

func (h *pwaHost) initAutostart() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if realPath, err := filepath.EvalSymlinks(exe); err == nil {
		exe = realPath
	}
	a := watchdog.Autostart{
		Store: watchdog.RegistryRunStore(),
		Name:  appName,
		Exe:   exe,
	}
	h.autost = &a
}

func (h *pwaHost) current() hostState {
	h.stateMu.RLock()
	defer h.stateMu.RUnlock()
	return h.state
}

func (h *pwaHost) logf(format string, args ...any) {
	if lg := h.lg.Load(); lg != nil {
		if !lg.Enabled(applog.Desk, slog.LevelInfo) {
			return
		}
		lg.Masked(applog.Desk, slog.LevelInfo)("%s", h.redactor.Redact(fmt.Sprintf(format, args...)))
		return
	}
	line := h.redactor.Redact(fmt.Sprintf(format, args...))
	if h.opt.Logf != nil {
		h.opt.Logf("%s", line)
		return
	}
	log.Printf("%s", line)
}

func (h *pwaHost) openLog() {
	if h.lg.Load() != nil {
		return
	}
	loc, err := backend.ResourceRoot(h.opt.Root)
	if err != nil {
		return
	}
	dir, err := resolveDataDir(h.opt)
	if err != nil {
		return
	}
	file, err := config.FileIn(loc.Dir, h.opt.DataDir)
	if err != nil {
		return
	}
	root := applog.New(filelog.New(dir, deskLogPrefix, nil, time.Now), time.Now)
	root.SetRedact(func(s string) string { return h.redactor.Redact(s) })
	h.lg.Store(root)
	h.opt.Logs = root
	h.logf("PWA 控制台宿主启动，数据目录 %s，配置文件 %s", dir, file)
}

func (h *pwaHost) initSettings() {
	if h.settings.Load() != nil {
		return
	}
	dir, err := resolveDataDir(h.opt)
	if err != nil {
		h.logf("找不到数据目录，桌面开关（启动后自动接收 QQ）暂不可用：%v", err)
		return
	}
	st := desksettings.New(dir)
	on, err := st.AutoReceive()
	if err != nil {
		h.logf("读取桌面开关出错，启动后自动接收 QQ 按关闭处理：%v", err)
	}
	h.recvMu.Lock()
	h.autoRecv.Store(on)
	h.recvMu.Unlock()
	h.settings.Store(st)
}

func (h *pwaHost) resolveDataDir() string {
	if st := h.settings.Load(); st != nil && strings.TrimSpace(st.Dir()) != "" {
		return st.Dir()
	}
	if strings.TrimSpace(h.opt.DataDir) != "" {
		return h.opt.DataDir
	}
	dir, err := resolveDataDir(h.opt)
	if err != nil {
		return ""
	}
	return dir
}

func (h *pwaHost) webListenOptions() webctl.Options {
	opt := webctl.Options{
		Host: webctl.DefaultHost,
		Port: webctl.DefaultPort,
		Logf: h.logf,
	}
	if loc, err := backend.ResourceRoot(h.opt.Root); err == nil {
		if cfg, err := config.LoadIn(loc.Dir, h.opt.DataDir); err == nil {
			if strings.TrimSpace(cfg.Console.Host) != "" {
				opt.Host = cfg.Console.Host
			}
			if cfg.Console.Port > 0 && cfg.Console.Port <= 65535 {
				opt.Port = cfg.Console.Port
			}
		}
	}
	return opt
}

func (h *pwaHost) StartWeb(override *webctl.Options) error {
	opts := h.webListenOptions()
	if override != nil {
		if override.Host != "" {
			opts.Host = override.Host
		}
		if override.Port > 0 {
			opts.Port = override.Port
		}
		if override.Logf != nil {
			opts.Logf = override.Logf
		}
	}
	srv := webctl.New(&webAdapter{h: h}, opts)

	h.webMu.Lock()
	if h.webClosed {
		h.webMu.Unlock()
		return nil
	}
	h.web = srv
	h.webMu.Unlock()

	if err := srv.Start(); err != nil {
		h.logf("本地 Web 控制台（PWA）启动失败：%v", err)
		h.webMu.Lock()
		if h.web == srv {
			h.web = nil
		}
		h.webMu.Unlock()
		return err
	}
	h.logf("本地 Web 控制台（PWA）已就绪：%s", srv.URL())
	return nil
}

func (h *pwaHost) WebURL() string {
	h.webMu.Lock()
	srv := h.web
	h.webMu.Unlock()
	if srv != nil {
		return srv.URL()
	}
	opts := h.webListenOptions()
	return fmt.Sprintf("http://localhost:%d", opts.Port)
}

func (h *pwaHost) WebHandler() *webctl.Server {
	h.webMu.Lock()
	defer h.webMu.Unlock()
	return h.web
}

func (h *pwaHost) startCtlPipe() {
	if h.disablePipe {
		return
	}
	name, err := ctlproto.PipeName(false)
	if err != nil {
		h.logf("本机控制接口未启动：%v", err)
		return
	}
	ln, err := ctlserver.ListenPipe(name)
	if err != nil {
		h.logf("本机控制接口未启动：%v", err)
		return
	}
	srv := ctlserver.New(&ctlAdapter{h: h}, ctlserver.Options{
		Logf:      h.logf,
		HandleKey: h.handleKey,
	})
	h.ctlMu.Lock()
	if h.ctlClosed {
		h.ctlMu.Unlock()
		ln.Close()
		return
	}
	h.ctl = srv
	h.ctlMu.Unlock()
	h.logf("本机控制接口已开（当前用户专用的命名管道，不开网络端口）")
	if err := srv.Serve(ln); err != nil {
		h.logf("本机控制接口停了：%v", err)
	}
}

func (h *pwaHost) startHeartbeat() {
	if h.disableBeat {
		return
	}
	st := h.settings.Load()
	if st == nil {
		return
	}
	interval := time.Duration(config.DefaultWatchdog().HeartbeatSeconds) * time.Second
	if loc, err := backend.ResourceRoot(h.opt.Root); err == nil {
		if cfg, err := config.LoadIn(loc.Dir, h.opt.DataDir); err == nil {
			interval = time.Duration(cfg.Watchdog.HeartbeatSeconds) * time.Second
		}
	}
	version := buildVersion()
	b := watchdog.NewBeater(st.Dir(), interval, func() watchdog.Snapshot {
		hs := h.current()
		phase := hs.Phase
		if phase == "" {
			phase = phaseStarting
		}
		return watchdog.Snapshot{
			Version:      version,
			Phase:        phase,
			RunningTurns: runningTurnsOf(hs),
		}
	}, h.logf)
	h.beat.Store(b)
	go b.Run(h.ctx)
}

func (h *pwaHost) migrateAutostart() {
	if h.autost == nil {
		return
	}
	switch changed, err := h.autost.Migrate(); {
	case err != nil:
		h.logf("迁移开机自启注册表项失败：%v", err)
	case changed:
		h.logf("开机自启已更新为守护进程启动模式")
	}
}

// StartAll initializes logging, settings, local PWA HTTP server, ctlserver pipe,
// heartbeat, backend store/runtime, and optional auto-receive.
func (h *pwaHost) StartAll(openBrowser bool) {
	h.redactor.Refresh(h.opt)
	h.openLog()
	h.initSettings()
	h.migrateAutostart()
	_ = h.StartWeb(nil)
	if openBrowser {
		_ = h.OpenConsole()
	}
	go h.startCtlPipe()
	h.startHeartbeat()
	h.StartBackend()
	h.maybeAutoReceive()
}

// StartBackend opens Sumika's backend in archive mode (when QQ accounts are configured)
// or local-only mode (when no QQ accounts are configured).
func (h *pwaHost) StartBackend() {
	h.op.Lock()
	defer h.op.Unlock()
	h.redactor.Refresh(h.opt)
	h.set(hostState{Phase: phaseStarting})

	choice := chooseReceiveAccount(h.opt)
	h.account, h.noRecv, h.qqCount = choice.account, choice.reason, choice.count
	if h.account != "" {
		h.logf("可开始接收的小号 %s", config.MaskID(h.account))
	} else {
		h.logf("当前不能开始接收：%s", h.noRecv)
	}

	p, initialized, err := backend.InitDataDir(h.ctx, h.opt)
	if err != nil {
		if h.ctx.Err() != nil {
			return
		}
		h.block(blockedReason(err))
		return
	}
	if initialized {
		h.logf("新建了数据目录 %s", p.Root)
		if err := backend.EnsureExampleCharacter(p, h.opt, h.qqCount == 0); err != nil {
			if h.ctx.Err() != nil {
				return
			}
			h.block("后台没在运行：" + err.Error())
			return
		}
	}
	if h.qqCount == 0 {
		if err := h.open(backend.Receive, true); err != nil {
			if h.ctx.Err() != nil {
				return
			}
			h.block(blockedReason(err))
			return
		}
		reason := "本地可用（QQ 没开）"
		if initialized {
			reason += "；新建了数据目录 " + p.Root
		}
		h.set(hostState{Phase: phaseLocal, Mode: backend.Receive, Reader: h.deskReader(), Reason: reason})
		return
	}
	if err := h.open(backend.Archive, false); err != nil {
		if h.ctx.Err() != nil {
			return
		}
		h.block(blockedReason(err))
		return
	}
	h.set(hostState{Phase: phaseArchive, Mode: backend.Archive, Reader: h.deskReader(), Reason: "只看历史"})
}

func (h *pwaHost) open(mode backend.Mode, localOnly bool) error {
	opt := h.opt
	h.redactor.Refresh(opt)
	opt.Mode = mode
	opt.LocalOnly = mode == backend.Receive && localOnly
	if mode == backend.Receive && !localOnly {
		opt.Account = h.account
	} else {
		opt.Account = ""
	}
	h.stateMu.Lock()
	h.storeUnavailable = nil
	h.stateMu.Unlock()

	a, err := backend.Open(h.ctx, opt)
	if err != nil {
		return err
	}
	h.cur, h.desk, h.mode = a, a.Desktop(), mode
	h.localOnly = mode == backend.Receive && localOnly
	h.stateMu.Lock()
	h.storeUnavailable = a.StoreUnavailableLines()
	h.stateMu.Unlock()

	if mode == backend.Receive {
		runCtx, stop := context.WithCancel(context.Background())
		h.stopR, h.runCh = stop, make(chan error, 1)
		go func(ch chan error) { ch <- a.Run(runCtx) }(h.runCh)
		go h.watchRun(a, h.runCh)
	}
	return nil
}

func (h *pwaHost) watchRun(a *backend.App, ch chan error) {
	err := <-ch
	ch <- err
	h.op.Lock()
	defer h.op.Unlock()
	if h.cur != a || h.ctx.Err() != nil {
		return
	}
	h.closeCurrent()
	reason := "接收停了"
	if err != nil {
		reason = "接收停了：" + err.Error()
	}
	if h.localOnly {
		h.fallbackLocal(reason)
		return
	}
	h.fallback(reason)
}

func (h *pwaHost) deskReader() api.Reader {
	if h.desk == nil {
		return nil
	}
	return &h.desk.Reader
}

func (h *pwaHost) closeCurrent() error {
	if h.cur == nil {
		return nil
	}
	h.desk.Close()
	var err error
	if h.mode == backend.Receive {
		h.stopR()
		err = <-h.runCh
	} else {
		err = h.cur.Close()
	}
	h.cur, h.desk, h.stopR, h.runCh = nil, nil, nil, nil
	return err
}

func (h *pwaHost) fallback(reason string) {
	if err := h.open(backend.Archive, false); err != nil {
		h.block(blockedReason(err) + "（" + reason + "）")
		return
	}
	h.set(hostState{Phase: phaseArchive, Mode: backend.Archive, Reader: h.deskReader(), Reason: reason})
}

func (h *pwaHost) fallbackLocal(reason string) {
	if err := h.open(backend.Receive, true); err != nil {
		h.block("后台没在运行：" + err.Error() + "（" + reason + "）")
		return
	}
	h.set(hostState{Phase: phaseLocal, Mode: backend.Receive, Reader: h.deskReader(), Reason: reason})
}

func (h *pwaHost) block(reason string) {
	h.localOnly = false
	h.set(hostState{Phase: phaseBlocked, Reason: reason})
}

func (h *pwaHost) set(s hostState) {
	s.Reason = h.redactor.Redact(s.Reason)
	s.NoRecv = h.redactor.Redact(h.noRecv)
	s.Accounts = h.qqCount
	if h.account != "" {
		s.Account = config.MaskID(h.account)
	}
	h.logState(s)

	h.stateMu.Lock()
	s.StoreUnavailable = append([]string(nil), h.storeUnavailable...)
	h.state = s
	h.stateMu.Unlock()

	if h.desk != nil {
		h.desk.Publish(api.RuntimeView{
			Mode:    string(s.Mode),
			Phase:   s.Phase,
			Account: h.account,
			Reason:  s.Reason,
		})
	}
	if !h.disablePower {
		traywin.KeepRunning(s.Phase == phaseReceiving)
	}
	if h.onState != nil {
		h.onState(s)
	}
}

func (h *pwaHost) logState(s hostState) {
	line := phaseText(s.Phase)
	if s.Mode != "" {
		line += "，模式 " + string(s.Mode)
	}
	reason := strings.TrimPrefix(s.Reason, phaseText(s.Phase)+"：")
	if reason != "" && reason != phaseText(s.Phase) {
		line += "：" + reason
	}
	h.logf("后台状态：%s", line)
}

func (h *pwaHost) runningTurns() int {
	if h.desk == nil {
		return 0
	}
	return h.desk.Reader.RunningTurns()
}

func (h *pwaHost) StartReceive() receiveResult {
	h.op.Lock()
	defer h.op.Unlock()
	if h.ctx.Err() != nil {
		return receiveResult{Outcome: receiveCancelled}
	}
	if h.mode == backend.Receive && h.cur != nil && !h.localOnly {
		return receiveResult{Outcome: receiveAlready}
	}
	if h.account == "" {
		h.set(hostState{Phase: h.state.Phase, Mode: h.state.Mode, Reader: h.state.Reader, Reason: "不能开始接收：" + h.noRecv})
		return receiveResult{Outcome: receiveNoAccount, Err: errors.New(h.noRecv)}
	}
	fromLocal := h.localOnly
	if fromLocal {
		if n := h.runningTurns(); n > 0 {
			reason := fmt.Sprintf("本地有回合在跑（%d 个），等它结束再开始接收", n)
			h.set(hostState{Phase: phaseLocal, Mode: backend.Receive, Reader: h.state.Reader, Reason: "不能开始接收：" + reason})
			return receiveResult{Outcome: receiveLocalBusy, Err: errors.New(reason)}
		}
		h.set(hostState{Phase: phaseSwitching, Reason: "正在开始接收 QQ（先关掉只开本地）"})
	} else {
		h.set(hostState{Phase: phaseSwitching, Reason: "正在开始接收 QQ"})
	}
	if err := h.closeCurrent(); err != nil {
		h.block("关闭后台失败：" + err.Error())
		return receiveResult{Outcome: receiveBlocked, Err: err}
	}
	if err := h.open(backend.Receive, false); err != nil {
		if h.ctx.Err() != nil {
			return receiveResult{Outcome: receiveCancelled}
		}
		if fromLocal {
			h.fallbackLocal("开始接收失败：" + err.Error())
		} else {
			h.fallback("开始接收失败：" + err.Error())
		}
		if h.cur == nil {
			return receiveResult{Outcome: receiveBlocked, Err: err}
		}
		return receiveResult{Outcome: receiveOpenFailed, Err: err}
	}
	h.set(hostState{Phase: phaseReceiving, Mode: backend.Receive, Reader: h.deskReader(), Reason: "接收中"})
	return receiveResult{Outcome: receiveStarted}
}

func (h *pwaHost) startReceiveAuto() receiveResult {
	h.op.Lock()
	if h.ctx.Err() != nil {
		h.op.Unlock()
		return receiveResult{Outcome: receiveCancelled}
	}
	if h.localOnly && h.state.Phase == phaseLocal {
		if h.account == "" {
			h.set(hostState{Phase: phaseLocal, Mode: backend.Receive, Reader: h.state.Reader, Reason: "不能开始接收：" + h.noRecv})
			h.op.Unlock()
			return receiveResult{Outcome: receiveNoAccount, Err: errors.New(h.noRecv)}
		}
		if n := h.runningTurns(); n > 0 {
			h.op.Unlock()
			return receiveResult{Outcome: receiveLocalBusy, Err: fmt.Errorf("本地有回合在跑（%d 个），等它结束再开始接收", n)}
		}
		if err := backend.CheckReceiveReady(h.ctx, h.opt, h.account); err != nil {
			h.set(hostState{Phase: phaseLocal, Mode: backend.Receive, Reader: h.state.Reader, Reason: "本地可用，等条件齐了再开始接收：" + err.Error()})
			h.op.Unlock()
			return receiveResult{Outcome: receiveLocalNotReady, Err: err}
		}
	}
	h.op.Unlock()
	return h.StartReceive()
}

func (h *pwaHost) maybeAutoReceive() {
	if !h.autoRecv.Load() {
		return
	}
	if ph := h.current().Phase; ph != phaseArchive && ph != phaseLocal {
		h.logf("设了启动后自动接收 QQ，但后台现在是「%s」，这次不接收", phaseText(ph))
		return
	}
	h.logf("按设置，启动后自动开始接收 QQ")
	delays := h.autoDelays
	if delays == nil {
		delays = autoReceiveDelays
	}
	r := h.startReceiveAuto()
	if !r.Retryable() {
		return
	}
	h.logf("启动后自动接收没成功：%v", r.Err)
	for i, d := range delays {
		h.logf("启动后自动接收没成功，%s 后再试（第 %d/%d 次）", d, i+1, len(delays))
		t := time.NewTimer(d)
		select {
		case <-h.ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		ph := h.current().Phase
		if !h.autoRecv.Load() || (ph != phaseArchive && ph != phaseLocal) {
			return
		}
		r = h.startReceiveAuto()
		if !r.Retryable() {
			return
		}
		h.logf("启动后自动接收没成功：%v", r.Err)
	}
}

func (h *pwaHost) StopReceive() string {
	h.op.Lock()
	defer h.op.Unlock()
	if h.ctx.Err() != nil || h.mode != backend.Receive || h.cur == nil {
		return ""
	}
	if h.localOnly {
		return "现在没在接收 QQ（只开了本地）"
	}
	h.set(hostState{Phase: phaseSwitching, Reason: "正在停止接收"})
	if err := h.closeCurrent(); err != nil {
		h.fallback("停止接收时出错：" + err.Error())
		return ""
	}
	h.fallback("已停止接收")
	return ""
}

func (h *pwaHost) OneClickConnect() {
	ctx, cancel := context.WithTimeout(h.ctx, 90*time.Second)
	defer cancel()
	res := h.proto.OneClick(ctx, protocolctl.OneClickOptions{
		StartProtocol: true,
		LaunchQQ:      true,
		WaitInject:    6 * time.Second,
		StartReceive: func(c context.Context) error {
			r, err := (&webAdapter{h: h}).ReceiveStart(c)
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
		h.logf("一键注入并连接完成：%s", res.Message)
	} else {
		h.logf("一键注入并连接未完成：%s", res.Message)
	}
}

func (h *pwaHost) AutoReceive() bool {
	return h.autoRecv.Load()
}

func (h *pwaHost) SetAutoReceive(on bool) error {
	st := h.settings.Load()
	if st == nil {
		return errors.New("没找到数据目录，改不了这个开关")
	}
	h.recvMu.Lock()
	defer h.recvMu.Unlock()
	if err := st.SetAutoReceive(on); err != nil {
		h.logf("修改启动后自动接收 QQ 失败：%v", err)
		return err
	}
	h.autoRecv.Store(on)
	if on {
		h.logf("启动后自动接收 QQ：已打开")
	} else {
		h.logf("启动后自动接收 QQ：已关闭")
	}
	return nil
}

func (h *pwaHost) Autostart() (bool, bool) {
	if h.autost == nil {
		return false, false
	}
	return h.autost.On(), true
}

func (h *pwaHost) SetAutostart(on bool) error {
	if h.autost == nil {
		return errors.New("当前平台或路径不支持设置开机自动启动")
	}
	if err := h.autost.Set(on); err != nil {
		h.logf("修改开机自动启动失败：%v", err)
		return err
	}
	if on {
		h.logf("开机自动启动：已打开")
	} else {
		h.logf("开机自动启动：已关闭")
	}
	return nil
}

func (h *pwaHost) OpenConsole() error {
	target := h.WebURL()
	if target == "" {
		return errors.New("Web 控制台地址尚未就绪")
	}
	if h.openURLFn != nil {
		return h.openURLFn(target)
	}
	return openBrowserURL(target, h.logf)
}

func (h *pwaHost) RequestQuit() {
	h.quitOnce.Do(func() {
		if h.onQuit != nil {
			h.onQuit()
		}
	})
}

func (h *pwaHost) Shutdown() error {
	var outErr error
	h.shutdownOnce.Do(func() {
		if b := h.beat.Load(); b != nil {
			b.MarkQuitting()
		}
		h.ctlMu.Lock()
		h.ctlClosed = true
		ctlSrv := h.ctl
		h.ctl = nil
		h.ctlMu.Unlock()
		if ctlSrv != nil {
			ctlSrv.Close()
		}

		h.webMu.Lock()
		h.webClosed = true
		webSrv := h.web
		h.web = nil
		h.webMu.Unlock()
		if webSrv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = webSrv.Shutdown(ctx)
			cancel()
		}

		h.cancel()
		h.op.Lock()
		h.set(hostState{Phase: phaseStopping, Reason: "正在退出"})
		outErr = h.closeCurrent()
		h.set(hostState{Phase: phaseStopped})
		h.op.Unlock()

		if !h.disablePower {
			traywin.KeepRunning(false)
		}
		if lg := h.lg.Load(); lg != nil {
			_ = lg.Close()
		}
	})
	return outErr
}

func (h *pwaHost) handleKey() ([]byte, error) {
	st := h.settings.Load()
	if st == nil {
		return nil, errors.New("没找到数据目录")
	}
	return st.HandleKey()
}

func (h *pwaHost) protocolSourceConfig() protocolctl.SourceConfig {
	var out protocolctl.SourceConfig
	if loc, err := backend.ResourceRoot(h.opt.Root); err == nil {
		if cfg, err := config.LoadIn(loc.Dir, h.opt.DataDir); err == nil {
			out.QQDir = cfg.QQ.QQDir
			out.ProtocolDir = cfg.QQ.ProtocolDir
			out.OwnerUIN = string(cfg.QQ.Owner)
			for _, acc := range cfg.QQ.Accounts {
				if id := strings.TrimSpace(string(acc.ID)); id != "" {
					out.BotUINs = append(out.BotUINs, id)
				}
			}
		}
	}
	if dir := h.resolveDataDir(); dir != "" {
		if st, err := secrets.Open((paths.Paths{Root: dir}).SecretsFile()); err == nil {
			if pwd, ok := st.Get(protocolPasswordSecretKey); ok {
				out.Password = pwd
			}
		}
	}
	return out
}

func (h *pwaHost) desktopReader() (*backend.DesktopReader, error) {
	h.op.Lock()
	defer h.op.Unlock()
	if h.desk == nil {
		return nil, ctlproto.Errorf(ctlproto.CodeReadOnly, "请先打开可写后台")
	}
	return &h.desk.Reader, nil
}

func (h *pwaHost) status(ctx context.Context) (ctlproto.Status, error) {
	st := ctlproto.Status{
		Alerts:      []ctlproto.Alert{},
		Pid:         os.Getpid(),
		Version:     buildVersion(),
		AutoReceive: h.autoRecv.Load(),
		DataDir:     h.resolveDataDir(),
		Watchdog:    h.watchdogInfo(),
	}
	if on, ok := h.Autostart(); ok {
		st.Autostart = &on
	}
	hs := h.current()
	st.Mode = string(hs.Mode)
	st.Phase = hs.Phase
	if st.Phase == "" {
		st.Phase = phaseStarting
	}
	st.Reason = hs.Reason
	st.Account = hs.Account
	st.NoRecv = hs.NoRecv
	st.Accounts = hs.Accounts
	if hs.Reader != nil {
		st.Connection, st.Alerts = runtimeOf(ctx, hs.Reader)
		st.RunningTurns = runningTurnsOf(hs)
		if sc, ok := hs.Reader.(interface{ SelfcheckLine() string }); ok {
			st.Selfcheck = sc.SelfcheckLine()
		}
		if wb, ok := hs.Reader.(interface{ WebBalances() []string }); ok {
			st.WebBalances = wb.WebBalances()
		}
	}
	return st, nil
}

func (h *pwaHost) watchdogInfo() *ctlproto.WatchdogInfo {
	info := &ctlproto.WatchdogInfo{Supervised: h.watchedBy != ""}
	st := h.settings.Load()
	if st == nil {
		return info
	}
	ws, err := watchdog.ReadState(st.Dir())
	if err != nil {
		return info
	}
	info.Running = ws.Running(time.Now(), watchdog.ProcessAlive)
	info.State, info.Restarts = ws.State, ws.Restarts
	if info.Running {
		info.Pid = ws.Pid
	}
	if li := ws.LastIncident; li != nil {
		info.LastIncidentAt, info.LastReason, info.LastFile = li.Time.Format(time.RFC3339), li.Reason, li.File
	}
	return info
}

func (h *pwaHost) receiveStart(ctx context.Context, wait time.Duration) (ctlproto.Receive, error) {
	done := make(chan struct{})
	go func() {
		h.StartReceive()
		close(done)
	}()
	settled := false
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-done:
			settled = true
		case <-t.C:
			r := receiveOf(h.current(), false)
			return r, &ctlproto.Error{
				Code: ctlproto.CodeTimeout,
				Msg:  fmt.Sprintf("等了 %v，阶段还没落定（现在是「%s」）", wait, phaseText(r.Phase)),
				Data: r,
			}
		case <-ctx.Done():
			return ctlproto.Receive{}, ctx.Err()
		}
	} else {
		select {
		case <-done:
			settled = true
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
			return ctlproto.Receive{}, ctx.Err()
		}
	}
	r := receiveOf(h.current(), settled)
	if settled && !r.Receiving {
		return r, &ctlproto.Error{Code: ctlproto.CodeFailed, Msg: r.Reason, Data: r}
	}
	return r, nil
}

func (h *pwaHost) receiveStop(ctx context.Context) (ctlproto.Receive, error) {
	before := h.current().Phase
	var note string
	done := make(chan struct{})
	go func() {
		note = h.StopReceive()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return ctlproto.Receive{}, ctx.Err()
	}
	r := receiveOf(h.current(), true)
	if note != "" {
		r.Reason = note
	}
	if r.Phase == phaseBlocked && before != phaseBlocked {
		return r, &ctlproto.Error{Code: ctlproto.CodeFailed, Msg: r.Reason, Data: r}
	}
	return r, nil
}

func (h *pwaHost) logs(n int, f ctlproto.LogFilter) (ctlproto.Logs, error) {
	lg := h.lg.Load()
	if lg == nil {
		return ctlproto.Logs{}, errors.New("日志尚未初始化")
	}
	if f.Level != "" || f.Module != "" {
		if _, ok := applog.ParseLevel(f.Level); f.Level != "" && !ok {
			return ctlproto.Logs{}, fmt.Errorf("没有这个级别：%s（可用：debug、info、warn、error）", f.Level)
		}
		if _, ok := applog.ByName(f.Module); f.Module != "" && !ok {
			return ctlproto.Logs{}, fmt.Errorf("没有这个模块：%s（可用：%s）", f.Module, strings.Join(applog.Names(), "、"))
		}
		res, err := lg.Query(n, applog.Filter{Level: f.Level, Module: f.Module})
		if err != nil {
			return ctlproto.Logs{}, fmt.Errorf("读日志：%w", err)
		}
		lines := res.Lines
		if lines == nil {
			lines = []string{}
		}
		return ctlproto.Logs{Lines: lines, Scanned: res.Scanned, Matched: res.Matched, Old: res.Old}, nil
	}
	lines, err := lg.Tail(n)
	if err != nil {
		return ctlproto.Logs{}, fmt.Errorf("读日志：%w", err)
	}
	if lines == nil {
		lines = []string{}
	}
	return ctlproto.Logs{Lines: lines}, nil
}

func (h *pwaHost) gateList(ctx context.Context) (ctlproto.GateList, error) {
	h.op.Lock()
	cur := h.cur
	h.op.Unlock()
	if cur == nil {
		return ctlproto.GateList{}, errors.New("后台没在运行，现在读不了也改不了群档位")
	}
	rows, err := cur.GateList(ctx)
	if err != nil {
		return ctlproto.GateList{}, err
	}
	out := ctlproto.GateList{Groups: make([]ctlproto.GateRow, 0, len(rows))}
	for _, r := range rows {
		out.Groups = append(out.Groups, ctlproto.GateRow{
			Conversation: r.Conversation,
			Name:         r.Name,
			Mode:         r.Mode,
			Source:       r.Source,
			Actual:       r.Actual,
		})
	}
	return out, nil
}

func (h *pwaHost) gateSet(conversation, mode string) (ctlproto.GateChange, error) {
	h.op.Lock()
	defer h.op.Unlock()
	if h.cur == nil {
		return ctlproto.GateChange{}, errors.New("后台没在运行，现在读不了也改不了群档位")
	}
	ch, err := h.cur.LowerGate(conversation, mode)
	switch {
	case errors.Is(err, backend.ErrGateReadOnly):
		return ctlproto.GateChange{}, ctlproto.Errorf(ctlproto.CodeReadOnly, err.Error())
	case errors.Is(err, backend.ErrGateNotAllowed), errors.Is(err, backend.ErrGateBadGroup), errors.Is(err, backend.ErrGateUnknownGroup):
		return ctlproto.GateChange{}, ctlproto.Errorf(ctlproto.CodeInvalid, err.Error())
	case err != nil:
		return ctlproto.GateChange{}, err
	}
	return ctlproto.GateChange{Conversation: ch.Conversation, Before: ch.Before, After: ch.After}, nil
}

// ── Adapters for ctlserver.Backend and webctl.Backend ──

type ctlAdapter struct{ h *pwaHost }

func (a *ctlAdapter) Status(ctx context.Context) (ctlproto.Status, error) { return a.h.status(ctx) }
func (a *ctlAdapter) ReceiveStart(ctx context.Context, wait time.Duration) (ctlproto.Receive, error) {
	return a.h.receiveStart(ctx, wait)
}
func (a *ctlAdapter) ReceiveStop(ctx context.Context) (ctlproto.Receive, error) {
	return a.h.receiveStop(ctx)
}
func (a *ctlAdapter) ShowWindow(context.Context) error { return a.h.OpenConsole() }
func (a *ctlAdapter) Logs(_ context.Context, n int, f ctlproto.LogFilter) (ctlproto.Logs, error) {
	return a.h.logs(n, f)
}
func (a *ctlAdapter) GateList(ctx context.Context) (ctlproto.GateList, error) {
	return a.h.gateList(ctx)
}
func (a *ctlAdapter) GateSet(_ context.Context, conversation, mode string) (ctlproto.GateChange, error) {
	return a.h.gateSet(conversation, mode)
}
func (a *ctlAdapter) SetAutoReceive(_ context.Context, on bool) error { return a.h.SetAutoReceive(on) }
func (a *ctlAdapter) SetAutostart(_ context.Context, on bool) error   { return a.h.SetAutostart(on) }
func (a *ctlAdapter) Quit()                                           { a.h.RequestQuit() }

type webAdapter struct{ h *pwaHost }

func (w *webAdapter) Status(ctx context.Context) (ctlproto.Status, error) { return w.h.status(ctx) }
func (w *webAdapter) ReceiveStart(ctx context.Context) (ctlproto.Receive, error) {
	return w.h.receiveStart(ctx, 12*time.Second)
}
func (w *webAdapter) ReceiveStop(ctx context.Context) (ctlproto.Receive, error) {
	return w.h.receiveStop(ctx)
}
func (w *webAdapter) SetAutoReceive(_ context.Context, on bool) error { return w.h.SetAutoReceive(on) }
func (w *webAdapter) SetAutostart(_ context.Context, on bool) error   { return w.h.SetAutostart(on) }
func (w *webAdapter) Logs(_ context.Context, n int, level, module string) (ctlproto.Logs, error) {
	return w.h.logs(n, ctlproto.LogFilter{Level: level, Module: module})
}
func (w *webAdapter) SubscribeLogs(buf int) (<-chan applog.Entry, func()) {
	lg := w.h.lg.Load()
	if lg == nil {
		ch := make(chan applog.Entry)
		close(ch)
		return ch, func() {}
	}
	return lg.Subscribe(buf)
}
func (w *webAdapter) GateList(ctx context.Context) (ctlproto.GateList, error) {
	return w.h.gateList(ctx)
}
func (w *webAdapter) GateSet(_ context.Context, conversation, mode string) (ctlproto.GateChange, error) {
	return w.h.gateSet(conversation, mode)
}
func (w *webAdapter) LinkSettings(ctx context.Context) (api.LinkSettingsView, error) {
	dr, err := w.h.desktopReader()
	if err != nil {
		return api.LinkSettingsView{}, err
	}
	return dr.LinkSettings(ctx)
}
func (w *webAdapter) SetLinkSettings(ctx context.Context, ch api.LinkSettingsChange, base string) (api.LinkSettingsView, error) {
	dr, err := w.h.desktopReader()
	if err != nil {
		return api.LinkSettingsView{}, err
	}
	return dr.SetLinkSettings(ctx, ch, base)
}
func (w *webAdapter) Reader() api.Reader             { return w.h.current().Reader }
func (w *webAdapter) Protocol() *protocolctl.Manager { return w.h.proto }
func (w *webAdapter) secretsPath() (string, error) {
	dir := w.h.resolveDataDir()
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("数据目录尚未就绪，无法访问密钥库")
	}
	return (paths.Paths{Root: dir}).SecretsFile(), nil
}
func (w *webAdapter) SaveProtocolPassword(_ context.Context, password string) error {
	sf, err := w.secretsPath()
	if err != nil {
		return err
	}
	st, err := secrets.Create(sf)
	if err != nil {
		return err
	}
	return st.Set(protocolPasswordSecretKey, password)
}
func (w *webAdapter) ClearProtocolPassword(_ context.Context) error {
	sf, err := w.secretsPath()
	if err != nil {
		return err
	}
	st, err := secrets.Open(sf)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return st.Delete(protocolPasswordSecretKey)
}
func (w *webAdapter) ShowDesktopWindow(context.Context) error { return w.h.OpenConsole() }

// ── Helpers ──

func resolveDataDir(opt backend.Options) (string, error) {
	loc, err := backend.ResourceRoot(opt.Root)
	if err != nil {
		return "", err
	}
	cfg, err := config.LoadIn(loc.Dir, opt.DataDir)
	if err != nil {
		return "", err
	}
	if opt.DataDir != "" {
		return opt.DataDir, nil
	}
	return cfg.DataDirIn(loc.Dir), nil
}

func chooseReceiveAccount(opt backend.Options) receiveChoice {
	loc, err := backend.ResourceRoot(opt.Root)
	if err != nil {
		return receiveChoice{count: -1, reason: "读不到配置：" + err.Error()}
	}
	cfg, err := config.LoadIn(loc.Dir, opt.DataDir)
	if err != nil {
		return receiveChoice{count: -1, reason: "读不到配置：" + err.Error()}
	}
	count := len(cfg.QQ.Accounts)
	if opt.Account != "" {
		for _, a := range cfg.QQ.Accounts {
			if string(a.ID) == opt.Account {
				return receiveChoice{account: opt.Account, count: count}
			}
		}
		if count == 0 {
			return receiveChoice{count: 0, reason: "配置里没有 QQ 小号，现在只开了本地"}
		}
		return receiveChoice{count: count, reason: fmt.Sprintf("配置里没有 %s 这个小号", config.MaskID(opt.Account))}
	}
	switch count {
	case 0:
		return receiveChoice{count: 0, reason: "配置里没有 QQ 小号，现在只开了本地"}
	case 1:
		return receiveChoice{account: string(cfg.QQ.Accounts[0].ID), count: 1}
	}
	return receiveChoice{count: count, reason: fmt.Sprintf("配置里有 %d 个小号，要用 -account 指定一个", count)}
}

func blockedReason(err error) string {
	if errors.Is(err, datalock.ErrDataInUse) {
		return "后台没在运行：锁被另一个进程占用"
	}
	return "后台没在运行：" + err.Error()
}

func phaseText(phase string) string {
	switch phase {
	case phaseStarting:
		return "正在检查后台"
	case phaseArchive:
		return "只看历史"
	case phaseLocal:
		return "本地可用"
	case phaseReceiving:
		return "接收中"
	case phaseSwitching:
		return "正在切换"
	case phaseBlocked:
		return "后台受阻"
	case phaseStopping:
		return "正在退出"
	case phaseStopped:
		return "已停止"
	default:
		return "初始化中"
	}
}

func receiveOf(hs hostState, settled bool) ctlproto.Receive {
	return ctlproto.Receive{
		Phase:     hs.Phase,
		Mode:      string(hs.Mode),
		Reason:    hs.Reason,
		Receiving: hs.Phase == phaseReceiving,
		Settled:   settled,
	}
}

func runningTurnsOf(hs hostState) int {
	if rt, ok := hs.Reader.(interface{ RunningTurns() int }); ok {
		return rt.RunningTurns()
	}
	return 0
}

func runtimeOf(ctx context.Context, r api.Reader) (string, []ctlproto.Alert) {
	alerts := []ctlproto.Alert{}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	sub, err := r.WatchRuntime(ctx)
	if err != nil {
		return "", alerts
	}
	defer sub.Close()
	select {
	case snap, ok := <-sub.Updates():
		if !ok {
			return "", alerts
		}
		v := snap.Result.Value
		for _, al := range v.Alerts.Items {
			alerts = append(alerts, ctlproto.Alert{
				Title: longDigits.ReplaceAllStringFunc(al.Title, config.MaskID),
				Body:  longDigits.ReplaceAllStringFunc(al.Body, config.MaskID),
			})
		}
		return v.Connection, alerts
	case <-ctx.Done():
		return "", alerts
	}
}

func buildVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "未知"
	}
	v := bi.Main.Version
	if v == "" {
		v = "(devel)"
	}
	for _, kv := range bi.Settings {
		switch kv.Key {
		case "vcs.revision":
			v += " " + kv.Value[:min(len(kv.Value), 8)]
		case "vcs.modified":
			if kv.Value == "true" {
				v += "+dirty"
			}
		}
	}
	return v
}

func openBrowserURL(target string, logf func(string, ...any)) error {
	if runtime.GOOS == "windows" {
		if r, ok := toolchain.Lookup("rundll32"); ok {
			cmd := exec.Command(r.Path, "url.dll,FileProtocolHandler", target)
			if err := cmd.Start(); err != nil {
				if logf != nil {
					logf("打开 Web 控制台失败：%v", err)
				}
				return err
			}
			return nil
		}
	}
	if logf != nil {
		logf("当前环境未找到系统链接打开程序，请手动访问：%s", target)
	}
	return nil
}
