package protocolctl

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"sumika-native/internal/toolchain"
)

// SourceConfig provides live Sumika configuration needed by the protocol manager.
type SourceConfig struct {
	QQDir       string
	ProtocolDir string
	BotUINs     []string
	OwnerUIN    string
	Password    string
}

// Manager coordinates launching the user's configured local QQ client and protocol backend,
// and performs strictly targeted hook injection limited to configured bot UINs.
type Manager struct {
	loadConfig func() SourceConfig
	findNode   func() (string, error)
	logf       func(string, ...any)
	httpClient *http.Client

	mu           sync.Mutex
	clientURL    string
	client       *Client
	managedCmd   *exec.Cmd
	managedPID   int
	managedDone  chan struct{}
	outputTail   []string
	oneClickBusy bool
	lastOneClick *OneClickResult
}

// Options configures a Manager instance.
type Options struct {
	LoadConfig func() SourceConfig
	FindNode   func() (string, error)
	Logf       func(string, ...any)
	HTTPClient *http.Client
	BaseURL    string // optional explicit base URL override (used in tests)
}

// NewManager creates a protocol manager backed by live configuration callbacks.
func NewManager(opt Options) *Manager {
	findNode := opt.FindNode
	if findNode == nil {
		findNode = toolchain.FindNode
	}
	m := &Manager{
		loadConfig: opt.LoadConfig,
		findNode:   findNode,
		logf:       opt.Logf,
		httpClient: opt.HTTPClient,
	}
	if strings.TrimSpace(opt.BaseURL) != "" {
		m.clientURL = strings.TrimRight(opt.BaseURL, "/")
		m.client = NewClient(m.clientURL, m.httpClient)
	}
	return m
}

func (m *Manager) log(format string, args ...any) {
	if m.logf != nil {
		m.logf(format, args...)
	}
}

func (m *Manager) config() SourceConfig {
	if m.loadConfig == nil {
		return SourceConfig{}
	}
	return m.loadConfig()
}

func (m *Manager) clientFor(cfg SourceConfig) *Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil && (strings.TrimSpace(cfg.ProtocolDir) == "" || m.clientURL == ReadRuntimeEndpoint(cfg.ProtocolDir).BaseURL()) {
		return m.client
	}
	url := m.clientURL
	if url == "" || strings.TrimSpace(cfg.ProtocolDir) != "" {
		url = ReadRuntimeEndpoint(cfg.ProtocolDir).BaseURL()
	}
	if m.client == nil || m.clientURL != url {
		m.clientURL = url
		m.client = NewClient(url, m.httpClient)
	}
	return m.client
}

// ClearAuthCache invalidates the cached WebUI session token (for example after updating the password).
func (m *Manager) ClearAuthCache() {
	m.mu.Lock()
	c := m.client
	m.mu.Unlock()
	if c != nil {
		c.clearToken()
	}
}

// ProtocolLauncher describes how a configured protocol directory can be started.
type ProtocolLauncher struct {
	Kind string
	Exe  string
	Args []string
	Dir  string
}

// DetectProtocolLauncher inspects protocolDir (read-only) to determine how to launch it.
// Supports Node-based index.mjs backends (SnowLuma / NotRainMeow) and standalone executables.
func DetectProtocolLauncher(protocolDir string, findNode func() (string, error)) (ProtocolLauncher, error) {
	dir := strings.TrimSpace(protocolDir)
	if dir == "" {
		return ProtocolLauncher{}, errors.New("未配置 qq.protocolDir，无法启动本地协议端")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ProtocolLauncher{}, fmt.Errorf("协议端目录不存在：%s", dir)
	}
	indexMJS := filepath.Join(dir, "index.mjs")
	if st, err := os.Stat(indexMJS); err == nil && !st.IsDir() {
		if findNode == nil {
			findNode = toolchain.FindNode
		}
		nodePath, err := findNode()
		if err != nil {
			return ProtocolLauncher{}, err
		}
		return ProtocolLauncher{
			Kind: "node-mjs",
			Exe:  nodePath,
			Args: []string{indexMJS},
			Dir:  dir,
		}, nil
	}
	candidates := []string{"NotRainMeow.exe", "SnowNative.exe", "protocol.exe"}
	if runtime.GOOS != "windows" {
		candidates = []string{"NotRainMeow", "SnowNative", "protocol"}
	}
	for _, name := range candidates {
		full := filepath.Join(dir, name)
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			return ProtocolLauncher{
				Kind: "executable",
				Exe:  full,
				Dir:  dir,
			}, nil
		}
	}
	return ProtocolLauncher{}, fmt.Errorf("目录 %s 中未找到可识别的协议端入口（index.mjs 或可执行程序）", dir)
}

// Snapshot summarizes the current state of the local QQ client, protocol backend, and processes.
type Snapshot struct {
	Endpoint              string          `json:"endpoint"`
	Reachable             bool            `json:"reachable"`
	ManagedRunning        bool            `json:"managedRunning"`
	ManagedPID            int             `json:"managedPid,omitempty"`
	QQDirConfigured       bool            `json:"qqDirConfigured"`
	ProtocolDirConfigured bool            `json:"protocolDirConfigured"`
	ProtocolKind          string          `json:"protocolKind,omitempty"`
	HasPassword           bool            `json:"hasPassword"`
	AuthError             string          `json:"authError,omitempty"`
	Processes             []ProcessInfo   `json:"processes"`
	OnlineAccounts        []OnlineAccount `json:"onlineAccounts"`
	OutputTail            []string        `json:"outputTail,omitempty"`
	OneClickRunning       bool            `json:"oneClickRunning"`
	LastOneClick          *OneClickResult `json:"lastOneClick,omitempty"`
}

// Snapshot collects live protocol reachability, managed process state, and classified QQ processes.
func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	cfg := m.config()
	cli := m.clientFor(cfg)

	m.mu.Lock()
	managedPID := m.managedPID
	managedRunning := m.managedCmd != nil
	tail := append([]string(nil), m.outputTail...)
	busy := m.oneClickBusy
	var lastOC *OneClickResult
	if m.lastOneClick != nil {
		cp := *m.lastOneClick
		cp.Steps = append([]StepStatus(nil), m.lastOneClick.Steps...)
		lastOC = &cp
	}
	m.mu.Unlock()

	snap := Snapshot{
		Endpoint:              cli.BaseURL(),
		ManagedRunning:        managedRunning,
		ManagedPID:            managedPID,
		QQDirConfigured:       strings.TrimSpace(cfg.QQDir) != "",
		ProtocolDirConfigured: strings.TrimSpace(cfg.ProtocolDir) != "",
		HasPassword:           strings.TrimSpace(cfg.Password) != "",
		Processes:             []ProcessInfo{},
		OnlineAccounts:        []OnlineAccount{},
		OutputTail:            tail,
		OneClickRunning:       busy,
		LastOneClick:          lastOC,
	}
	if launcher, err := DetectProtocolLauncher(cfg.ProtocolDir, m.findNode); err == nil {
		snap.ProtocolKind = launcher.Kind
	}

	pingCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	snap.Reachable = cli.Ping(pingCtx)
	cancel()
	if !snap.Reachable {
		return snap
	}

	if !snap.HasPassword {
		snap.AuthError = ErrPasswordRequired.Error()
		return snap
	}

	qctx, qcancel := context.WithTimeout(ctx, 4*time.Second)
	defer qcancel()
	procs, err := cli.ListProcesses(qctx, cfg.Password)
	if err != nil {
		snap.AuthError = err.Error()
		return snap
	}
	for _, p := range procs {
		snap.Processes = append(snap.Processes, ClassifyProcess(p, cfg.BotUINs, cfg.OwnerUIN))
	}
	if online, err := cli.ListOnlineAccounts(qctx, cfg.Password); err == nil {
		snap.OnlineAccounts = online
	}
	return snap
}

// StartProtocol starts the user-configured local protocol backend if not already reachable.
func (m *Manager) StartProtocol(ctx context.Context) error {
	cfg := m.config()
	cli := m.clientFor(cfg)
	if cli.Ping(ctx) {
		return nil
	}

	launcher, err := DetectProtocolLauncher(cfg.ProtocolDir, m.findNode)
	if err != nil {
		return err
	}

	m.mu.Lock()
	if m.managedCmd != nil {
		m.mu.Unlock()
		return m.waitProtocolReady(ctx, cli, 8*time.Second)
	}
	cmd := exec.Command(launcher.Exe, launcher.Args...)
	cmd.Dir = launcher.Dir
	configureChild(cmd, true)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("启动协议端失败：%w", err)
	}
	done := make(chan struct{})
	m.managedCmd = cmd
	m.managedPID = cmd.Process.Pid
	m.managedDone = done
	m.outputTail = nil
	m.mu.Unlock()

	m.log("已拉起本地协议端（pid=%d，类型=%s）", cmd.Process.Pid, launcher.Kind)
	go m.collectOutput(stdout)
	go m.collectOutput(stderr)
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		if m.managedCmd == cmd {
			m.managedCmd = nil
			m.managedPID = 0
			m.managedDone = nil
		}
		m.mu.Unlock()
		close(done)
		if err != nil {
			m.log("托管的本地协议端已退出：%v", err)
		} else {
			m.log("托管的本地协议端已正常退出")
		}
	}()

	return m.waitProtocolReady(ctx, cli, 10*time.Second)
}

func (m *Manager) collectOutput(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 8<<10), 128<<10)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		m.mu.Lock()
		m.outputTail = append(m.outputTail, line)
		if len(m.outputTail) > 60 {
			m.outputTail = m.outputTail[len(m.outputTail)-60:]
		}
		m.mu.Unlock()
	}
}

func (m *Manager) waitProtocolReady(ctx context.Context, cli *Client, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		pctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
		ok := cli.Ping(pctx)
		cancel()
		if ok {
			return nil
		}
		m.mu.Lock()
		done := m.managedDone
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errors.New("协议端启动后立即退出，请检查启动输出日志")
		case <-time.After(250 * time.Millisecond):
		}
	}
	return fmt.Errorf("等待协议端 WebUI（%s）就绪超时", cli.BaseURL())
}

// StopManagedProtocol terminates only the protocol child process spawned by this Manager.
// It never kills externally started protocol instances or user QQ processes.
func (m *Manager) StopManagedProtocol() error {
	m.mu.Lock()
	cmd := m.managedCmd
	done := m.managedDone
	pid := m.managedPID
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	m.log("正在停止 Sumika 托管的协议端进程（pid=%d）", pid)
	err := cmd.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return err
}

// LaunchQQ launches the QQ desktop executable from configured qq.qqDir without hiding its window.
func (m *Manager) LaunchQQ(_ context.Context) error {
	cfg := m.config()
	qqDir := strings.TrimSpace(cfg.QQDir)
	if qqDir == "" {
		return errors.New("未配置 qq.qqDir，无法启动 QQ")
	}
	exeName := "QQ.exe"
	if runtime.GOOS != "windows" {
		exeName = "qq"
	}
	exePath := filepath.Join(qqDir, exeName)
	if st, err := os.Stat(exePath); err != nil || st.IsDir() {
		return fmt.Errorf("未在目录 %s 下找到 %s", qqDir, exeName)
	}
	cmd := exec.Command(exePath)
	cmd.Dir = qqDir
	configureChild(cmd, false)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 QQ 失败：%w", err)
	}
	go func() { _ = cmd.Wait() }()
	m.log("已拉起本地 QQ 客户端（pid=%d）", cmd.Process.Pid)
	return nil
}

// InjectBot injects a single QQ PID after verifying it belongs to a configured bot UIN
// and strictly rejecting the owner's personal QQ account.
func (m *Manager) InjectBot(ctx context.Context, pid int) (ProcessInfo, error) {
	cfg := m.config()
	cli := m.clientFor(cfg)
	procs, err := cli.ListProcesses(ctx, cfg.Password)
	if err != nil {
		return ProcessInfo{}, err
	}
	var target *ProcessInfo
	for _, raw := range procs {
		if raw.PID == pid {
			c := ClassifyProcess(raw, cfg.BotUINs, cfg.OwnerUIN)
			target = &c
			break
		}
	}
	if target == nil {
		return ProcessInfo{}, ErrProcessNotFound
	}
	if target.Role == RoleOwner {
		return *target, ErrOwnerProtected
	}
	if !target.CanInject {
		return *target, ErrNotBotProcess
	}
	updated, err := cli.LoadProcess(ctx, cfg.Password, pid)
	if err != nil {
		return ClassifyProcess(updated, cfg.BotUINs, cfg.OwnerUIN), err
	}
	res := ClassifyProcess(updated, cfg.BotUINs, cfg.OwnerUIN)
	m.log("已精准注入机器人小号进程（pid=%d，账号=%s）", pid, res.UINMasked)
	return res, nil
}

// UnloadBot detaches hook injection for a single non-owner QQ PID.
func (m *Manager) UnloadBot(ctx context.Context, pid int) (ProcessInfo, error) {
	cfg := m.config()
	cli := m.clientFor(cfg)
	procs, err := cli.ListProcesses(ctx, cfg.Password)
	if err != nil {
		return ProcessInfo{}, err
	}
	for _, raw := range procs {
		if raw.PID == pid {
			c := ClassifyProcess(raw, cfg.BotUINs, cfg.OwnerUIN)
			if c.Role == RoleOwner {
				return c, ErrOwnerProtected
			}
			break
		}
	}
	updated, err := cli.UnloadProcess(ctx, cfg.Password, pid)
	if err != nil {
		return ClassifyProcess(updated, cfg.BotUINs, cfg.OwnerUIN), err
	}
	return ClassifyProcess(updated, cfg.BotUINs, cfg.OwnerUIN), nil
}

// StreamLogs attaches to the protocol backend SSE log stream if reachable and authenticated.
func (m *Manager) StreamLogs(ctx context.Context, onEntry func(LogEntry)) error {
	cfg := m.config()
	if strings.TrimSpace(cfg.Password) == "" {
		return ErrPasswordRequired
	}
	cli := m.clientFor(cfg)
	return cli.StreamLogs(ctx, cfg.Password, onEntry)
}

// StepStatus captures one stage of the one-click launch + inject pipeline.
type StepStatus struct {
	Name   string `json:"name"`
	State  string `json:"state"` // pending | running | ok | warn | error
	Detail string `json:"detail"`
}

// OneClickOptions controls optional launch and receive steps in OneClick.
type OneClickOptions struct {
	StartProtocol bool
	LaunchQQ      bool
	StartReceive  func(context.Context) error
	WaitInject    time.Duration
}

// OneClickResult reports the full outcome of OneClick.
type OneClickResult struct {
	OK          bool         `json:"ok"`
	InjectedPID int          `json:"injectedPid,omitempty"`
	Message     string       `json:"message"`
	Steps       []StepStatus `json:"steps"`
	FinishedAt  time.Time    `json:"finishedAt"`
}

// OneClick executes: Protocol check/start -> Bot QQ discovery -> Targeted bot-only injection -> Sumika receive.
func (m *Manager) OneClick(ctx context.Context, opt OneClickOptions) OneClickResult {
	m.mu.Lock()
	if m.oneClickBusy {
		m.mu.Unlock()
		return OneClickResult{
			OK:         false,
			Message:    "一键启动正在执行中，请稍候",
			FinishedAt: time.Now(),
		}
	}
	m.oneClickBusy = true
	m.mu.Unlock()

	res := OneClickResult{
		Steps: []StepStatus{
			{Name: "协议端服务", State: "pending", Detail: "等待检查"},
			{Name: "机器人 QQ 进程", State: "pending", Detail: "等待识别"},
			{Name: "精准注入小号", State: "pending", Detail: "等待就绪"},
			{Name: "Sumika 接收连接", State: "pending", Detail: "等待启动"},
		},
	}
	finish := func(ok bool, msg string) OneClickResult {
		res.OK = ok
		res.Message = msg
		res.FinishedAt = time.Now()
		cp := res
		cp.Steps = append([]StepStatus(nil), res.Steps...)
		m.mu.Lock()
		m.oneClickBusy = false
		m.lastOneClick = &cp
		m.mu.Unlock()
		return res
	}

	cfg := m.config()
	cli := m.clientFor(cfg)

	// Step 1: Protocol backend reachability / start.
	res.Steps[0] = StepStatus{Name: "协议端服务", State: "running", Detail: "正在检测 " + cli.BaseURL()}
	if !cli.Ping(ctx) {
		if !opt.StartProtocol {
			res.Steps[0] = StepStatus{Name: "协议端服务", State: "error", Detail: "协议端未运行，且未启用自动拉起"}
			return finish(false, "协议端未运行")
		}
		if err := m.StartProtocol(ctx); err != nil {
			res.Steps[0] = StepStatus{Name: "协议端服务", State: "error", Detail: err.Error()}
			return finish(false, "启动协议端失败："+err.Error())
		}
		res.Steps[0] = StepStatus{Name: "协议端服务", State: "ok", Detail: "已自动启动并就绪"}
	} else {
		res.Steps[0] = StepStatus{Name: "协议端服务", State: "ok", Detail: "已在运行"}
	}

	if strings.TrimSpace(cfg.Password) == "" {
		res.Steps[1] = StepStatus{Name: "机器人 QQ 进程", State: "error", Detail: ErrPasswordRequired.Error()}
		return finish(false, ErrPasswordRequired.Error())
	}

	// Step 2: Discover QQ processes and strictly locate configured bot UIN (never owner UIN).
	res.Steps[1] = StepStatus{Name: "机器人 QQ 进程", State: "running", Detail: "正在识别已登录的机器人小号"}
	findBot := func() (*ProcessInfo, int, int, error) {
		procs, err := cli.ListProcesses(ctx, cfg.Password)
		if err != nil {
			return nil, 0, 0, err
		}
		ownerCount := 0
		for _, raw := range procs {
			c := ClassifyProcess(raw, cfg.BotUINs, cfg.OwnerUIN)
			if c.Role == RoleOwner {
				ownerCount++
				continue
			}
			if c.Role == RoleBot {
				return &c, len(procs), ownerCount, nil
			}
		}
		return nil, len(procs), ownerCount, nil
	}

	botProc, totalProcs, ownerCount, err := findBot()
	if err != nil {
		res.Steps[1] = StepStatus{Name: "机器人 QQ 进程", State: "error", Detail: err.Error()}
		return finish(false, "查询 QQ 进程失败："+err.Error())
	}
	if botProc == nil && opt.LaunchQQ && strings.TrimSpace(cfg.QQDir) != "" {
		if totalProcs == ownerCount {
			if err := m.LaunchQQ(ctx); err != nil {
				res.Steps[1] = StepStatus{Name: "机器人 QQ 进程", State: "error", Detail: err.Error()}
				return finish(false, "启动 QQ 失败："+err.Error())
			}
			res.Steps[1] = StepStatus{Name: "机器人 QQ 进程", State: "warn", Detail: "已拉起 QQ 客户端，请登录机器人小号后再点一次一键连接"}
			return finish(false, "已拉起 QQ 客户端，等待登录机器人小号")
		}
	}
	if botProc == nil {
		detail := "未检测到已登录的机器人小号进程（大号已自动跳过）"
		if ownerCount > 0 {
			detail = fmt.Sprintf("检测到 %d 个主人大号进程（已保护跳过），尚未发现机器人小号", ownerCount)
		}
		res.Steps[1] = StepStatus{Name: "机器人 QQ 进程", State: "warn", Detail: detail}
		return finish(false, detail)
	}
	res.Steps[1] = StepStatus{
		Name:   "机器人 QQ 进程",
		State:  "ok",
		Detail: fmt.Sprintf("已锁定小号 %s（PID %d）", botProc.UINMasked, botProc.PID),
	}

	// Step 3: Targeted injection for the bot PID only.
	res.InjectedPID = botProc.PID
	if botProc.Injected && botProc.Connected {
		res.Steps[2] = StepStatus{Name: "精准注入小号", State: "ok", Detail: fmt.Sprintf("PID %d 已注入并连接", botProc.PID)}
	} else {
		res.Steps[2] = StepStatus{Name: "精准注入小号", State: "running", Detail: fmt.Sprintf("正在注入小号 PID %d", botProc.PID)}
		if _, err := cli.LoadProcess(ctx, cfg.Password, botProc.PID); err != nil {
			res.Steps[2] = StepStatus{Name: "精准注入小号", State: "error", Detail: err.Error()}
			return finish(false, "注入小号失败："+err.Error())
		}
		waitLim := opt.WaitInject
		if waitLim <= 0 {
			waitLim = 10 * time.Second
		}
		deadline := time.Now().Add(waitLim)
		connected := false
		for time.Now().Before(deadline) {
			if online, err := cli.ListOnlineAccounts(ctx, cfg.Password); err == nil {
				for _, acc := range online {
					if acc.UIN == botProc.RawUIN {
						connected = true
						break
					}
				}
			}
			if connected {
				break
			}
			select {
			case <-ctx.Done():
				res.Steps[2] = StepStatus{Name: "精准注入小号", State: "error", Detail: ctx.Err().Error()}
				return finish(false, "等待注入完成被取消")
			case <-time.After(300 * time.Millisecond):
			}
		}
		if connected {
			res.Steps[2] = StepStatus{Name: "精准注入小号", State: "ok", Detail: fmt.Sprintf("PID %d 注入成功，OneBot 已上线", botProc.PID)}
		} else {
			res.Steps[2] = StepStatus{Name: "精准注入小号", State: "warn", Detail: fmt.Sprintf("PID %d 已触发注入，等待 OneBot 上线", botProc.PID)}
		}
	}

	// Step 4: Start Sumika OneBot receive.
	if opt.StartReceive != nil {
		res.Steps[3] = StepStatus{Name: "Sumika 接收连接", State: "running", Detail: "正在开启 Sumika QQ 接收"}
		if err := opt.StartReceive(ctx); err != nil {
			res.Steps[3] = StepStatus{Name: "Sumika 接收连接", State: "error", Detail: err.Error()}
			return finish(false, "开启 Sumika 接收失败："+err.Error())
		}
		res.Steps[3] = StepStatus{Name: "Sumika 接收连接", State: "ok", Detail: "Sumika 已进入接收状态"}
	} else {
		res.Steps[3] = StepStatus{Name: "Sumika 接收连接", State: "ok", Detail: "已完成协议端注入"}
	}

	return finish(true, fmt.Sprintf("小号 %s 已精准注入并连接（大号未受影响）", botProc.UINMasked))
}
