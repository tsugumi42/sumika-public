package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"sumika-native/internal/api"
	backend "sumika-native/internal/app"
	"sumika-native/internal/applog"
	"sumika-native/internal/config"
	"sumika-native/internal/ctlproto"
	"sumika-native/internal/extbridge"
	"sumika-native/internal/kwreply"
	"sumika-native/internal/linkexpand"
	"sumika-native/internal/paths"
	"sumika-native/internal/protocolctl"
	"sumika-native/internal/secrets"
	"sumika-native/internal/toolchain"
	"sumika-native/internal/webctl"
)

const protocolPasswordSecretKey = "protocol.webui.password"

type webBackend struct {
	s     *shell
	ctl   *ctlBackend
	proto *protocolctl.Manager
}

func (w *webBackend) Status(ctx context.Context) (ctlproto.Status, error) {
	return w.ctl.Status(ctx)
}

func (w *webBackend) ReceiveStart(ctx context.Context) (ctlproto.Receive, error) {
	return w.ctl.ReceiveStart(ctx, 12*time.Second)
}

func (w *webBackend) ReceiveStop(ctx context.Context) (ctlproto.Receive, error) {
	return w.ctl.ReceiveStop(ctx)
}

func (w *webBackend) SetAutoReceive(ctx context.Context, on bool) error {
	return w.ctl.SetAutoReceive(ctx, on)
}

func (w *webBackend) SetAutostart(ctx context.Context, on bool) error {
	return w.ctl.SetAutostart(ctx, on)
}

func (w *webBackend) Logs(ctx context.Context, n int, level, module string) (ctlproto.Logs, error) {
	return w.ctl.Logs(ctx, n, ctlproto.LogFilter{Level: level, Module: module})
}

func (w *webBackend) SubscribeLogs(buf int) (<-chan applog.Entry, func()) {
	lg := w.s.lg.Load()
	if lg == nil {
		ch := make(chan applog.Entry)
		close(ch)
		return ch, func() {}
	}
	return lg.Subscribe(buf)
}

func (w *webBackend) GateList(ctx context.Context) (ctlproto.GateList, error) {
	return w.ctl.GateList(ctx)
}

func (w *webBackend) GateSet(ctx context.Context, conversation, mode string) (ctlproto.GateChange, error) {
	return w.ctl.GateSet(ctx, conversation, mode)
}

func (w *webBackend) LinkSettings(ctx context.Context) (api.LinkSettingsView, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return api.LinkSettingsView{}, err
	}
	return dr.LinkSettings(ctx)
}

func (w *webBackend) SetLinkSettings(ctx context.Context, ch api.LinkSettingsChange, base string) (api.LinkSettingsView, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return api.LinkSettingsView{}, err
	}
	return dr.SetLinkSettings(ctx, ch, base)
}

func (w *webBackend) LinkMediaCacheStats(ctx context.Context) (linkexpand.MediaCacheStats, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return linkexpand.MediaCacheStats{}, err
	}
	return dr.LinkMediaCacheStats(ctx)
}

func (w *webBackend) ClearLinkMediaCache(ctx context.Context) (int, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return 0, err
	}
	return dr.ClearLinkMediaCache(ctx)
}

func (w *webBackend) KeywordReplyConfig(ctx context.Context) (kwreply.Config, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return kwreply.Config{}, err
	}
	return dr.KeywordReplyConfig(ctx)
}

func (w *webBackend) SaveKeywordReplyConfig(ctx context.Context, cfg kwreply.Config) (kwreply.Config, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return kwreply.Config{}, err
	}
	return dr.SaveKeywordReplyConfig(ctx, cfg)
}

func (w *webBackend) ExtBridgeConfig(ctx context.Context) (extbridge.Config, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return extbridge.Config{}, err
	}
	return dr.ExtBridgeConfig(ctx)
}

func (w *webBackend) SaveExtBridgeConfig(ctx context.Context, cfg extbridge.Config) (extbridge.Config, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return extbridge.Config{}, err
	}
	return dr.SaveExtBridgeConfig(ctx, cfg)
}

func (w *webBackend) SendExtReply(ctx context.Context, req extbridge.ReplyRequest) (extbridge.ReplyResult, error) {
	dr, err := w.ctl.desktopReader()
	if err != nil {
		return extbridge.ReplyResult{}, err
	}
	return dr.SendExtReply(ctx, req)
}

func (w *webBackend) Reader() api.Reader {
	if w.s.host == nil {
		return nil
	}
	return w.s.host.current().Reader
}

func (w *webBackend) Protocol() *protocolctl.Manager {
	return w.proto
}

func (w *webBackend) secretsPath() (string, error) {
	dir := w.s.resolveDataDir()
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("数据目录尚未就绪，无法访问密钥库")
	}
	return (paths.Paths{Root: dir}).SecretsFile(), nil
}

func (w *webBackend) SaveProtocolPassword(_ context.Context, password string) error {
	sf, err := w.secretsPath()
	if err != nil {
		return err
	}
	st, err := secrets.Create(sf)
	if err != nil {
		return err
	}
	if err := st.Set(protocolPasswordSecretKey, password); err != nil {
		return err
	}
	return nil
}

func (w *webBackend) ClearProtocolPassword(_ context.Context) error {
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

func (w *webBackend) ShowDesktopWindow(ctx context.Context) error {
	return w.ctl.ShowWindow(ctx)
}

func (s *shell) resolveDataDir() string {
	if ds := s.settings.Load(); ds != nil && strings.TrimSpace(ds.Dir()) != "" {
		return ds.Dir()
	}
	if strings.TrimSpace(s.opt.DataDir) != "" {
		return s.opt.DataDir
	}
	loc, err := backend.ResourceRoot(s.opt.Root)
	if err != nil {
		return ""
	}
	cfg, err := config.LoadIn(loc.Dir, s.opt.DataDir)
	if err != nil {
		return ""
	}
	return cfg.DataDir
}

func (s *shell) protocolSourceConfig() protocolctl.SourceConfig {
	var out protocolctl.SourceConfig
	loc, err := backend.ResourceRoot(s.opt.Root)
	if err == nil {
		if cfg, err := config.LoadIn(loc.Dir, s.opt.DataDir); err == nil {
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
	if dir := s.resolveDataDir(); dir != "" {
		if st, err := secrets.Open((paths.Paths{Root: dir}).SecretsFile()); err == nil {
			if pwd, ok := st.Get(protocolPasswordSecretKey); ok {
				out.Password = pwd
			}
		}
	}
	return out
}

func (s *shell) webListenOptions() webctl.Options {
	opt := webctl.Options{
		Host: webctl.DefaultHost,
		Port: webctl.DefaultPort,
		Logf: s.logf,
	}
	if loc, err := backend.ResourceRoot(s.opt.Root); err == nil {
		if cfg, err := config.LoadIn(loc.Dir, s.opt.DataDir); err == nil {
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

// startWebCtl starts the loopback PWA HTTP/SSE control server alongside the named-pipe ctlserver.
// Failure to bind is logged and never blocks the desktop app from running.
func (s *shell) startWebCtl() {
	if s.demo {
		return
	}
	protoMgr := protocolctl.NewManager(protocolctl.Options{
		LoadConfig: s.protocolSourceConfig,
		Logf:       s.logf,
	})
	wb := &webBackend{
		s:     s,
		ctl:   &ctlBackend{s: s},
		proto: protoMgr,
	}
	srv := webctl.New(wb, s.webListenOptions())

	s.webMu.Lock()
	if s.webClosed {
		s.webMu.Unlock()
		return
	}
	s.proto = protoMgr
	s.web = srv
	s.webMu.Unlock()

	if err := srv.Start(); err != nil {
		s.logf("本地 Web 控制台（PWA）未启动：%v", err)
		s.webMu.Lock()
		if s.web == srv {
			s.web = nil
		}
		s.webMu.Unlock()
	}
}

func (s *shell) webURL() string {
	s.webMu.Lock()
	srv := s.web
	s.webMu.Unlock()
	if srv == nil {
		return ""
	}
	return srv.URL()
}

func (s *shell) openWebConsole() {
	target := s.webURL()
	if target == "" {
		target = fmt.Sprintf("http://localhost:%d", s.webListenOptions().Port)
	}
	if runtime.GOOS == "windows" {
		if r, ok := toolchain.Lookup("rundll32"); ok {
			cmd := exec.Command(r.Path, "url.dll,FileProtocolHandler", target)
			if err := cmd.Start(); err != nil {
				s.logf("打开 Web 控制台失败：%v", err)
			}
			return
		}
	}
	s.logf("当前环境未找到系统链接打开程序，请手动访问：%s", target)
}

// closeWebCtl shuts down the HTTP/SSE control server asynchronously so UI quit never stalls.
func (s *shell) closeWebCtl() {
	s.webMu.Lock()
	s.webClosed = true
	srv := s.web
	s.web = nil
	s.webMu.Unlock()
	if srv != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		}()
	}
}
