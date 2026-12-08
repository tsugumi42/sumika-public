// Package protocolctl provides a generic client and optional local process supervisor
// for OneBot v11 protocol backends exposing a SnowLuma/NotRainMeow-compatible HTTP control API.
// It never deploys, downloads, redistributes, or modifies protocol backend configuration files.
package protocolctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sumika-native/internal/config"
)

const (
	DefaultWebUIHost = "127.0.0.1"
	DefaultWebUIPort = 5099
)

// Process roles assigned after matching detected QQ UINs against Sumika configuration.
const (
	RoleBot      = "bot"
	RoleOwner    = "owner"
	RoleOther    = "other"
	RoleUnlogged = "unlogged"
)

var (
	ErrPasswordRequired   = errors.New("请先在控制台中保存协议端 WebUI 登录密码")
	ErrBadPassword        = errors.New("协议端 WebUI 密码不正确")
	ErrNeedsTOTP          = errors.New("协议端开启了 2FA 验证码，请先在协议端 WebUI 中处理")
	ErrConsentRequired    = errors.New("协议端尚未确认用户协议，请先在其 WebUI 中完成确认")
	ErrMustChangePassword = errors.New("协议端要求先修改初始密码，请先在其 WebUI 中改密")
	ErrRateLimited        = errors.New("协议端登录尝试过多，请稍后重试")
	ErrOwnerProtected     = errors.New("该 QQ 进程属于主人大号，已受保护禁止注入")
	ErrNotBotProcess      = errors.New("该 QQ 进程不是配置的机器人小号，已拒绝注入")
	ErrProcessNotFound    = errors.New("未找到对应的 QQ 进程，请先刷新进程列表")
)

// Endpoint describes the local protocol WebUI address.
type Endpoint struct {
	Scheme string
	Host   string
	Port   int
}

func (e Endpoint) BaseURL() string {
	scheme := e.Scheme
	if scheme == "" {
		scheme = "http"
	}
	host := e.Host
	if host == "" {
		host = DefaultWebUIHost
	}
	port := e.Port
	if port <= 0 {
		port = DefaultWebUIPort
	}
	return (&url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}).String()
}

// ReadRuntimeEndpoint reads <protocolDir>/config/runtime.json in read-only mode to discover
// the configured WebUI host/port/TLS settings. Missing or invalid files fall back to 127.0.0.1:5099.
func ReadRuntimeEndpoint(protocolDir string) Endpoint {
	ep := Endpoint{Scheme: "http", Host: DefaultWebUIHost, Port: DefaultWebUIPort}
	if strings.TrimSpace(protocolDir) == "" {
		return ep
	}
	raw, err := os.ReadFile(filepath.Join(protocolDir, "config", "runtime.json"))
	if err != nil {
		return ep
	}
	var doc struct {
		WebUIHost string `json:"webuiHost"`
		WebUIPort int    `json:"webuiPort"`
		WebUITLS  struct {
			Enabled bool `json:"enabled"`
		} `json:"webuiTls"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ep
	}
	if doc.WebUIPort > 0 && doc.WebUIPort <= 65535 {
		ep.Port = doc.WebUIPort
	}
	h := strings.TrimSpace(doc.WebUIHost)
	switch h {
	case "", "0.0.0.0", "::", "[::]":
		ep.Host = DefaultWebUIHost
	default:
		ep.Host = h
	}
	if doc.WebUITLS.Enabled {
		ep.Scheme = "https"
	}
	return ep
}

type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(strings.TrimSpace(s))
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexString(strings.TrimSpace(n.String()))
	return nil
}

// ProcessAccount is the QQ account detected inside a running QQ process prior to injection.
type ProcessAccount struct {
	UIN      string `json:"-"`
	Nickname string `json:"nickname,omitempty"`
}

// ProcessInfo describes a discovered local QQ process with role classification.
type ProcessInfo struct {
	PID               int             `json:"pid"`
	Name              string          `json:"name"`
	Injected          bool            `json:"injected"`
	Connected         bool            `json:"connected"`
	LoggedIn          bool            `json:"loggedIn"`
	Status            string          `json:"status"`
	Error             string          `json:"error,omitempty"`
	Method            string          `json:"method,omitempty"`
	RawUIN            string          `json:"-"`
	Account           *ProcessAccount `json:"account,omitempty"`
	UINMasked         string          `json:"uinMasked,omitempty"`
	Nickname          string          `json:"nickname,omitempty"`
	Role              string          `json:"role"`
	CanInject         bool            `json:"canInject"`
	InjectBlockReason string          `json:"injectBlockReason,omitempty"`
}

type rawProcessInfo struct {
	PID       int        `json:"pid"`
	Name      string     `json:"name"`
	Injected  bool       `json:"injected"`
	Connected bool       `json:"connected"`
	LoggedIn  bool       `json:"loggedIn"`
	UIN       flexString `json:"uin"`
	Status    string     `json:"status"`
	Error     string     `json:"error"`
	Method    string     `json:"method"`
	Account   *struct {
		UIN      flexString `json:"uin"`
		Nickname string     `json:"nickname"`
	} `json:"account"`
}

func (r rawProcessInfo) toInfo() ProcessInfo {
	p := ProcessInfo{
		PID:       r.PID,
		Name:      r.Name,
		Injected:  r.Injected,
		Connected: r.Connected,
		LoggedIn:  r.LoggedIn,
		Status:    r.Status,
		Error:     r.Error,
		Method:    r.Method,
		RawUIN:    string(r.UIN),
	}
	if r.Account != nil {
		uin := string(r.Account.UIN)
		p.Account = &ProcessAccount{UIN: uin, Nickname: r.Account.Nickname}
		if uin != "" {
			p.RawUIN = uin
		}
		p.Nickname = r.Account.Nickname
	}
	return p
}

// ClassifyProcess labels a discovered QQ process as bot, owner, other, or unlogged.
// Owner QQ processes are strictly locked out of injection regardless of configuration.
func ClassifyProcess(p ProcessInfo, botUINs []string, ownerUIN string) ProcessInfo {
	uin := strings.TrimSpace(p.RawUIN)
	if uin == "" && p.Account != nil {
		uin = strings.TrimSpace(p.Account.UIN)
	}
	p.RawUIN = uin
	if uin != "" {
		p.UINMasked = config.MaskID(uin)
	}
	ownerUIN = strings.TrimSpace(ownerUIN)
	switch {
	case uin != "" && ownerUIN != "" && uin == ownerUIN:
		p.Role = RoleOwner
		p.CanInject = false
		p.InjectBlockReason = "主人大号已受保护，禁止自动或手动注入"
	case uin != "" && slices.Contains(botUINs, uin):
		p.Role = RoleBot
		p.CanInject = true
		p.InjectBlockReason = ""
	case uin != "":
		p.Role = RoleOther
		p.CanInject = false
		p.InjectBlockReason = "未在 Sumika 配置的机器人小号列表中"
	default:
		p.Role = RoleUnlogged
		p.CanInject = false
		p.InjectBlockReason = "未识别到已登录账号，等待登录小号"
	}
	return p
}

// OnlineAccount represents an online OneBot account reported by GET /api/qq-list.
type OnlineAccount struct {
	UIN       string `json:"-"`
	UINMasked string `json:"uinMasked"`
	Nickname  string `json:"nickname,omitempty"`
}

// LogEntry is a normalized log event forwarded from GET /api/logs/stream.
type LogEntry struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Module  string    `json:"module"`
	Message string    `json:"message"`
}

// Client talks to a local OneBot-WebUI control server (e.g. SnowLuma / NotRainMeow).
type Client struct {
	baseURL string
	http    *http.Client

	mu    sync.Mutex
	token string
}

// NewClient constructs an HTTP client targeting the local protocol WebUI base URL.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    httpClient,
	}
}

func (c *Client) BaseURL() string { return c.baseURL }

func (c *Client) clearToken() {
	c.mu.Lock()
	c.token = ""
	c.mu.Unlock()
}

func (c *Client) cachedToken() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

// Ping checks whether the protocol WebUI HTTP server is responding on its public endpoint.
func (c *Client) Ping(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/ui/public", nil)
	if err != nil {
		return false
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 500
}

// Login authenticates against POST /api/login and caches the session token in memory.
func (c *Client) Login(ctx context.Context, password string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", ErrPasswordRequired
	}
	payload, _ := json.Marshal(map[string]string{"password": password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))

	if resp.StatusCode == http.StatusTooManyRequests {
		return "", ErrRateLimited
	}
	var out struct {
		Success            bool   `json:"success"`
		Token              string `json:"token"`
		NeedsTOTP          bool   `json:"needsTotp"`
		MustChangePassword bool   `json:"mustChangePassword"`
		Message            string `json:"message"`
	}
	_ = json.Unmarshal(body, &out)
	if out.NeedsTOTP {
		return "", ErrNeedsTOTP
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return "", ErrBadPassword
	}
	if !out.Success || out.Token == "" {
		if out.Message != "" {
			return "", fmt.Errorf("协议端登录失败：%s", out.Message)
		}
		return "", fmt.Errorf("协议端登录失败（HTTP %d）", resp.StatusCode)
	}
	if out.MustChangePassword {
		return "", ErrMustChangePassword
	}
	c.mu.Lock()
	c.token = out.Token
	c.mu.Unlock()
	return out.Token, nil
}

func (c *Client) doAuthed(ctx context.Context, password, method, path string, body []byte) ([]byte, int, error) {
	tok := c.cachedToken()
	if tok == "" {
		var err error
		tok, err = c.Login(ctx, password)
		if err != nil {
			return nil, 0, err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		var r io.Reader
		if len(body) > 0 {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, 0, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, resp.StatusCode, readErr
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.clearToken()
			tok, err = c.Login(ctx, password)
			if err != nil {
				return nil, http.StatusUnauthorized, err
			}
			continue
		}
		if resp.StatusCode == http.StatusForbidden {
			var f struct {
				ConsentRequired    bool   `json:"consentRequired"`
				MustChangePassword bool   `json:"mustChangePassword"`
				Message            string `json:"message"`
			}
			_ = json.Unmarshal(raw, &f)
			if f.ConsentRequired {
				return nil, resp.StatusCode, ErrConsentRequired
			}
			if f.MustChangePassword {
				return nil, resp.StatusCode, ErrMustChangePassword
			}
			if f.Message != "" {
				return nil, resp.StatusCode, errors.New(f.Message)
			}
		}
		return raw, resp.StatusCode, nil
	}
	return nil, http.StatusUnauthorized, ErrBadPassword
}

// ListProcesses returns all QQ processes discovered by the protocol backend.
func (c *Client) ListProcesses(ctx context.Context, password string) ([]ProcessInfo, error) {
	raw, code, err := c.doAuthed(ctx, password, http.MethodGet, "/api/processes", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("查询 QQ 进程列表失败（HTTP %d）", code)
	}
	var resp struct {
		List    []rawProcessInfo `json:"list"`
		Message string           `json:"message"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("解析 QQ 进程列表失败：%w", err)
	}
	out := make([]ProcessInfo, 0, len(resp.List))
	for _, item := range resp.List {
		out = append(out, item.toInfo())
	}
	return out, nil
}

// ListOnlineAccounts returns accounts currently connected to OneBot.
func (c *Client) ListOnlineAccounts(ctx context.Context, password string) ([]OnlineAccount, error) {
	raw, code, err := c.doAuthed(ctx, password, http.MethodGet, "/api/qq-list", nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("查询在线账号失败（HTTP %d）", code)
	}
	var resp struct {
		List []struct {
			UIN      flexString `json:"uin"`
			Nickname string     `json:"nickname"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	out := make([]OnlineAccount, 0, len(resp.List))
	for _, it := range resp.List {
		u := string(it.UIN)
		out = append(out, OnlineAccount{UIN: u, UINMasked: config.MaskID(u), Nickname: it.Nickname})
	}
	return out, nil
}

// LoadProcess triggers hook injection for a single QQ PID.
func (c *Client) LoadProcess(ctx context.Context, password string, pid int) (ProcessInfo, error) {
	return c.processAction(ctx, password, pid, "load")
}

// UnloadProcess detaches hook injection for a single QQ PID.
func (c *Client) UnloadProcess(ctx context.Context, password string, pid int) (ProcessInfo, error) {
	return c.processAction(ctx, password, pid, "unload")
}

func (c *Client) processAction(ctx context.Context, password string, pid int, action string) (ProcessInfo, error) {
	if pid <= 0 {
		return ProcessInfo{}, errors.New("无效的进程 PID")
	}
	raw, code, err := c.doAuthed(ctx, password, http.MethodPost, "/api/processes/"+strconv.Itoa(pid)+"/"+action, nil)
	if err != nil {
		return ProcessInfo{}, err
	}
	var resp struct {
		Success bool            `json:"success"`
		Process *rawProcessInfo `json:"process"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ProcessInfo{}, fmt.Errorf("解析注入响应失败：%w", err)
	}
	if code >= 400 || !resp.Success {
		if resp.Message != "" {
			return ProcessInfo{}, errors.New(resp.Message)
		}
		if resp.Process != nil && resp.Process.Error != "" {
			return resp.Process.toInfo(), errors.New(resp.Process.Error)
		}
		return ProcessInfo{}, fmt.Errorf("执行 %s 失败（HTTP %d）", action, code)
	}
	if resp.Process != nil {
		return resp.Process.toInfo(), nil
	}
	return ProcessInfo{PID: pid}, nil
}

// StreamLogs subscribes to GET /api/logs/stream and forwards parsed log entries until ctx ends or stream closes.
func (c *Client) StreamLogs(ctx context.Context, password string, onEntry func(LogEntry)) error {
	tok := c.cachedToken()
	if tok == "" {
		var err error
		tok, err = c.Login(ctx, password)
		if err != nil {
			return err
		}
	}
	streamClient := &http.Client{Transport: c.http.Transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/logs/stream", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := streamClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		c.clearToken()
		return ErrBadPassword
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("协议端日志流返回 HTTP %d", resp.StatusCode)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 16<<10), 512<<10)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		var item struct {
			Type      string `json:"type"`
			Level     string `json:"level"`
			Scope     string `json:"scope"`
			Module    string `json:"module"`
			Tag       string `json:"tag"`
			Message   string `json:"message"`
			Msg       string `json:"msg"`
			Text      string `json:"text"`
			Timestamp any    `json:"timestamp"`
			Time      any    `json:"time"`
		}
		if err := json.Unmarshal([]byte(payload), &item); err != nil {
			continue
		}
		if item.Type == "ready" {
			continue
		}
		msg := firstNonEmpty(item.Message, item.Msg, item.Text)
		if msg == "" {
			continue
		}
		lv := normalizeLevel(item.Level)
		mod := firstNonEmpty(item.Scope, item.Module, item.Tag)
		if mod == "" {
			mod = "protocol"
		}
		if onEntry != nil {
			onEntry(LogEntry{
				Time:    parseAnyTime(item.Timestamp, item.Time),
				Level:   lv,
				Module:  "proto:" + mod,
				Message: msg,
			})
		}
	}
	return sc.Err()
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func normalizeLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "error", "fatal", "err":
		return "ERROR"
	case "warn", "warning":
		return "WARN"
	case "debug", "trace":
		return "DEBUG"
	default:
		return "INFO"
	}
}

func parseAnyTime(vs ...any) time.Time {
	for _, v := range vs {
		switch t := v.(type) {
		case string:
			if parsed, err := time.Parse(time.RFC3339Nano, t); err == nil {
				return parsed
			}
			if parsed, err := time.Parse(time.RFC3339, t); err == nil {
				return parsed
			}
		case float64:
			if t > 1e12 {
				return time.UnixMilli(int64(t))
			}
			if t > 1e9 {
				return time.Unix(int64(t), 0)
			}
		}
	}
	return time.Now()
}
