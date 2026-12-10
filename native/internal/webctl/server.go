// Package webctl serves the local loopback HTTP/SSE control plane and embedded PWA console.
// It uses only the Go standard library and depends on narrow Backend interfaces with no GUI coupling.
package webctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"sumika-native/internal/api"
	"sumika-native/internal/applog"
	"sumika-native/internal/config"
	"sumika-native/internal/ctlproto"
	"sumika-native/internal/extbridge"
	"sumika-native/internal/filelog"
	"sumika-native/internal/kwreply"
	"sumika-native/internal/linkexpand"
	"sumika-native/internal/linktemplate"
	"sumika-native/internal/protocolctl"
)

const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 7720
	clientHdr   = "X-Sumika-Client"
)

// Backend connects the HTTP control plane to Sumika's runtime, logs, settings, and protocol manager.
type Backend interface {
	Status(ctx context.Context) (ctlproto.Status, error)
	ReceiveStart(ctx context.Context) (ctlproto.Receive, error)
	ReceiveStop(ctx context.Context) (ctlproto.Receive, error)
	SetAutoReceive(ctx context.Context, on bool) error
	SetAutostart(ctx context.Context, on bool) error
	Logs(ctx context.Context, n int, level, module string) (ctlproto.Logs, error)
	SubscribeLogs(buf int) (<-chan applog.Entry, func())
	GateList(ctx context.Context) (ctlproto.GateList, error)
	GateSet(ctx context.Context, conversation, mode string) (ctlproto.GateChange, error)
	LinkSettings(ctx context.Context) (api.LinkSettingsView, error)
	SetLinkSettings(ctx context.Context, ch api.LinkSettingsChange, base string) (api.LinkSettingsView, error)
	LinkMediaCacheStats(ctx context.Context) (linkexpand.MediaCacheStats, error)
	ClearLinkMediaCache(ctx context.Context) (int, error)
	KeywordReplyConfig(ctx context.Context) (kwreply.Config, error)
	SaveKeywordReplyConfig(ctx context.Context, cfg kwreply.Config) (kwreply.Config, error)
	ExtBridgeConfig(ctx context.Context) (extbridge.Config, error)
	SaveExtBridgeConfig(ctx context.Context, cfg extbridge.Config) (extbridge.Config, error)
	SendExtReply(ctx context.Context, req extbridge.ReplyRequest) (extbridge.ReplyResult, error)
	Reader() api.Reader
	Protocol() *protocolctl.Manager
	SaveProtocolPassword(ctx context.Context, password string) error
	ClearProtocolPassword(ctx context.Context) error
	ShowDesktopWindow(ctx context.Context) error
}

// Options configures the local HTTP/PWA server.
type Options struct {
	Host string
	Port int
	Logf func(string, ...any)
}

// Server hosts the loopback PWA and JSON/SSE API.
type Server struct {
	b       Backend
	host    string
	port    int
	logf    func(string, ...any)
	handler http.Handler
	srv     *http.Server

	mu        sync.Mutex
	listeners []net.Listener
	closed    bool
}

// New constructs a Server ready to serve over loopback listeners or httptest.
func New(b Backend, opt Options) *Server {
	host := strings.TrimSpace(opt.Host)
	if host == "" {
		host = DefaultHost
	}
	port := opt.Port
	if port <= 0 || port > 65535 {
		port = DefaultPort
	}
	s := &Server{
		b:    b,
		host: host,
		port: port,
		logf: opt.Logf,
	}
	s.handler = s.buildHandler()
	s.srv = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s
}

// Handler returns the root http.Handler (used in tests and embedded serving).
func (s *Server) Handler() http.Handler { return s.handler }

// URL returns the canonical localhost URL for opening the PWA in a browser.
func (s *Server) URL() string {
	return fmt.Sprintf("http://localhost:%d", s.port)
}

func (s *Server) log(format string, args ...any) {
	if s.logf != nil {
		s.logf(format, args...)
	}
}

// Start binds loopback listener(s) and serves until Close/Shutdown.
// For 127.0.0.1 or localhost, it binds IPv4 and opportunistically binds [::1] on the same port
// so browsers resolving localhost to IPv6 first connect with zero Happy-Eyeballs delay.
func (s *Server) Start() error {
	addr4 := net.JoinHostPort(s.host, strconv.Itoa(s.port))
	if strings.EqualFold(s.host, "localhost") {
		addr4 = net.JoinHostPort("127.0.0.1", strconv.Itoa(s.port))
	}
	ln4, err := net.Listen("tcp", addr4)
	if err != nil {
		return err
	}
	lns := []net.Listener{ln4}
	if s.host == "127.0.0.1" || strings.EqualFold(s.host, "localhost") {
		if ln6, err6 := net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(s.port))); err6 == nil {
			lns = append(lns, ln6)
		}
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		for _, ln := range lns {
			ln.Close()
		}
		return nil
	}
	s.listeners = lns
	s.mu.Unlock()

	for _, ln := range lns {
		go func(l net.Listener) {
			if err := s.srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.log("本地 Web 控制台监听退出：%v", err)
			}
		}(ln)
	}
	s.log("本地 Web 控制台（PWA）已启动：%s", s.URL())
	return nil
}

// Shutdown gracefully stops all listeners and active HTTP/SSE connections.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	return s.srv.Shutdown(ctx)
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("POST /api/receive/start", s.handleReceiveStart)
	mux.HandleFunc("POST /api/receive/stop", s.handleReceiveStop)
	mux.HandleFunc("POST /api/desktop/toggles", s.handleDesktopToggles)
	mux.HandleFunc("POST /api/desktop/show", s.handleDesktopShow)
	mux.HandleFunc("POST /api/protocol/start", s.handleProtocolStart)
	mux.HandleFunc("POST /api/protocol/stop", s.handleProtocolStop)
	mux.HandleFunc("POST /api/protocol/launch-qq", s.handleProtocolLaunchQQ)
	mux.HandleFunc("POST /api/protocol/inject", s.handleProtocolInject)
	mux.HandleFunc("POST /api/protocol/unload", s.handleProtocolUnload)
	mux.HandleFunc("POST /api/protocol/oneclick", s.handleProtocolOneClick)
	mux.HandleFunc("POST /api/protocol/password", s.handleProtocolPassword)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/gates", s.handleGates)
	mux.HandleFunc("POST /api/gates/set", s.handleGateSet)
	mux.HandleFunc("GET /api/links", s.handleLinks)
	mux.HandleFunc("POST /api/links", s.handleLinkSet)
	mux.HandleFunc("POST /api/links/cache/clear", s.handleLinksCacheClear)
	mux.HandleFunc("GET /api/kwreply", s.handleKWReplyGet)
	mux.HandleFunc("POST /api/kwreply", s.handleKWReplySave)
	mux.HandleFunc("POST /api/kwreply/test", s.handleKWReplyTest)
	mux.HandleFunc("GET /api/ext/config", s.handleExtConfigGet)
	mux.HandleFunc("POST /api/ext/config", s.handleExtConfigSave)
	mux.HandleFunc("POST /api/ext/reply", s.handleExtReply)
	mux.HandleFunc("GET /api/history/conversations", s.handleHistoryConversations)
	mux.HandleFunc("GET /api/history/messages", s.handleHistoryMessages)
	mux.HandleFunc("GET /api/history/images/recent", s.handleHistoryRecentImages)
	mux.HandleFunc("GET /api/history/media", s.handleHistoryMedia)
	mux.Handle("/", s.staticHandler())

	return s.guardMiddleware(mux)
}

func (s *Server) staticHandler() http.Handler {
	root := staticFS()
	fileServer := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
		} else if r.URL.Path == "/sw.js" {
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Service-Worker-Allowed", "/")
		} else if r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html") || strings.HasSuffix(r.URL.Path, ".js") || strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if r.URL.Path == "/" {
			data, err := fs.ReadFile(root, "index.html")
			if err != nil {
				http.Error(w, "missing index.html", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

func (s *Server) guardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")

		if !isLoopbackHost(r.Host) {
			writeJSONError(w, http.StatusForbidden, "forbidden host")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !isLoopbackOrigin(origin) {
				writeJSONError(w, http.StatusForbidden, "forbidden origin")
				return
			}
			hdr := r.Header.Get(clientHdr)
			allowed := hdr == "pwa" || (strings.HasPrefix(r.URL.Path, "/api/ext/") && hdr == "ext")
			if !allowed {
				writeJSONError(w, http.StatusForbidden, "missing client header")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else {
		host = strings.Trim(host, "[]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return isLoopbackHost(u.Host)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func readJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

type statusPayload struct {
	OK       bool                  `json:"ok"`
	URL      string                `json:"url"`
	Sumika   ctlproto.Status       `json:"sumika"`
	Protocol *protocolctl.Snapshot `json:"protocol,omitempty"`
	Modules  []string              `json:"modules"`
}

func (s *Server) collectStatus(ctx context.Context) (statusPayload, error) {
	st, err := s.b.Status(ctx)
	if err != nil {
		return statusPayload{}, err
	}
	out := statusPayload{
		OK:      true,
		URL:     s.URL(),
		Sumika:  st,
		Modules: applog.Names(),
	}
	if pm := s.b.Protocol(); pm != nil {
		snap := pm.Snapshot(ctx)
		out.Protocol = &snap
	}
	return out, nil
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	out, err := s.collectStatus(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReceiveStart(w http.ResponseWriter, r *http.Request) {
	res, err := s.b.ReceiveStart(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error(), "receive": res})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "receive": res})
}

func (s *Server) handleReceiveStop(w http.ResponseWriter, r *http.Request) {
	res, err := s.b.ReceiveStop(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error(), "receive": res})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "receive": res})
}

func (s *Server) handleDesktopToggles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AutoReceive *bool `json:"autoReceive"`
		Autostart   *bool `json:"autostart"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if body.AutoReceive != nil {
		if err := s.b.SetAutoReceive(r.Context(), *body.AutoReceive); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if body.Autostart != nil {
		if err := s.b.SetAutostart(r.Context(), *body.Autostart); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	s.handleStatus(w, r)
}

func (s *Server) handleDesktopShow(w http.ResponseWriter, r *http.Request) {
	if err := s.b.ShowDesktopWindow(r.Context()); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleProtocolStart(w http.ResponseWriter, r *http.Request) {
	pm := s.b.Protocol()
	if pm == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "协议端托管未启用")
		return
	}
	if err := pm.StartProtocol(r.Context()); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "protocol": pm.Snapshot(r.Context())})
}

func (s *Server) handleProtocolStop(w http.ResponseWriter, r *http.Request) {
	pm := s.b.Protocol()
	if pm == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "协议端托管未启用")
		return
	}
	if err := pm.StopManagedProtocol(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "protocol": pm.Snapshot(r.Context())})
}

func (s *Server) handleProtocolLaunchQQ(w http.ResponseWriter, r *http.Request) {
	pm := s.b.Protocol()
	if pm == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "协议端托管未启用")
		return
	}
	if err := pm.LaunchQQ(r.Context()); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleProtocolInject(w http.ResponseWriter, r *http.Request) {
	pm := s.b.Protocol()
	if pm == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "协议端托管未启用")
		return
	}
	var body struct {
		PID int `json:"pid"`
	}
	if err := readJSONBody(r, &body); err != nil || body.PID <= 0 {
		writeJSONError(w, http.StatusBadRequest, "无效的进程 PID")
		return
	}
	proc, err := pm.InjectBot(r.Context(), body.PID)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, protocolctl.ErrOwnerProtected) || errors.Is(err, protocolctl.ErrNotBotProcess) {
			code = http.StatusForbidden
		}
		writeJSON(w, code, map[string]any{"ok": false, "error": err.Error(), "process": proc})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "process": proc})
}

func (s *Server) handleProtocolUnload(w http.ResponseWriter, r *http.Request) {
	pm := s.b.Protocol()
	if pm == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "协议端托管未启用")
		return
	}
	var body struct {
		PID int `json:"pid"`
	}
	if err := readJSONBody(r, &body); err != nil || body.PID <= 0 {
		writeJSONError(w, http.StatusBadRequest, "无效的进程 PID")
		return
	}
	proc, err := pm.UnloadBot(r.Context(), body.PID)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, protocolctl.ErrOwnerProtected) {
			code = http.StatusForbidden
		}
		writeJSON(w, code, map[string]any{"ok": false, "error": err.Error(), "process": proc})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "process": proc})
}

func (s *Server) handleProtocolOneClick(w http.ResponseWriter, r *http.Request) {
	pm := s.b.Protocol()
	if pm == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "协议端托管未启用")
		return
	}
	body := struct {
		StartProtocol *bool `json:"startProtocol"`
		LaunchQQ      *bool `json:"launchQQ"`
		StartReceive  *bool `json:"startReceive"`
	}{}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	startProto := body.StartProtocol == nil || *body.StartProtocol
	launchQQ := body.LaunchQQ != nil && *body.LaunchQQ
	startRecv := body.StartReceive == nil || *body.StartReceive

	opt := protocolctl.OneClickOptions{
		StartProtocol: startProto,
		LaunchQQ:      launchQQ,
	}
	if startRecv {
		opt.StartReceive = func(ctx context.Context) error {
			_, err := s.b.ReceiveStart(ctx)
			return err
		}
	}
	res := pm.OneClick(r.Context(), opt)
	code := http.StatusOK
	if !res.OK {
		code = http.StatusBadRequest
	}
	writeJSON(w, code, map[string]any{"ok": res.OK, "result": res, "protocol": pm.Snapshot(r.Context())})
}

func (s *Server) handleProtocolPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
		Clear    bool   `json:"clear"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if body.Clear || strings.TrimSpace(body.Password) == "" {
		if err := s.b.ClearProtocolPassword(r.Context()); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if pm := s.b.Protocol(); pm != nil {
			pm.ClearAuthCache()
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hasPassword": false})
		return
	}
	if err := s.b.SaveProtocolPassword(r.Context(), body.Password); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pm := s.b.Protocol(); pm != nil {
		pm.ClearAuthCache()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hasPassword": true})
}

type logItem struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Module  string `json:"module"`
	Message string `json:"message"`
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 2000 {
			limit = n
		}
	}
	level := strings.TrimSpace(r.URL.Query().Get("level"))
	module := strings.TrimSpace(r.URL.Query().Get("module"))
	res, err := s.b.Logs(r.Context(), limit, level, module)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	entries := make([]logItem, 0, len(res.Lines))
	for _, line := range res.Lines {
		if parsed, ok := filelog.ParseLine(line); ok {
			lv := parsed.Level
			if lv == "" {
				lv = "INFO"
			}
			mod := parsed.Module
			if mod == "" {
				mod = "sumika"
			}
			entries = append(entries, logItem{
				Time:    parsed.At.Format("15:04:05"),
				Level:   lv,
				Module:  mod,
				Message: parsed.Msg,
			})
		} else {
			entries = append(entries, logItem{
				Time:    "",
				Level:   "INFO",
				Module:  "sumika",
				Message: line,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entries": entries, "scanned": res.Scanned, "matched": res.Matched})
}

func (s *Server) handleGates(w http.ResponseWriter, r *http.Request) {
	list, err := s.b.GateList(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "groups": list.Groups})
}

func (s *Server) handleGateSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Conversation string `json:"conversation"`
		Mode         string `json:"mode"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if body.Mode != "off" && body.Mode != "dry" {
		writeJSONError(w, http.StatusForbidden, "控制面仅允许将群聊调低为 off（关闭）或 dry（试运行）；正式开口请保持由配置或主界面确认")
		return
	}
	ch, err := s.b.GateSet(r.Context(), strings.TrimSpace(body.Conversation), body.Mode)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "change": ch})
}

type linkKindStatus struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
}

type linkPlatformStatus struct {
	ID           string           `json:"id"`
	Label        string           `json:"label"`
	Enabled      bool             `json:"enabled"`
	ImageMode    string           `json:"imageMode"`
	Translatable bool             `json:"translatable"`
	TranslateOn  bool             `json:"translateOn"`
	Kinds        []linkKindStatus `json:"kinds,omitempty"`
}

func linkPlatformsOf(exp config.LinkExpand) []linkPlatformStatus {
	cat := linktemplate.Catalog()
	out := make([]linkPlatformStatus, 0, len(cat))
	for _, p := range cat {
		kinds := make([]linkKindStatus, 0, len(p.Kinds))
		for _, k := range p.Kinds {
			if k.Support != linktemplate.SupportExpand {
				continue
			}
			kinds = append(kinds, linkKindStatus{
				ID:      k.ID,
				Label:   k.Label,
				Enabled: exp.KindEnabled(p.ID, k.ID),
			})
		}
		out = append(out, linkPlatformStatus{
			ID:           p.ID,
			Label:        p.Label,
			Enabled:      exp.PlatformEnabled(p.ID),
			ImageMode:    exp.ImageModeOf(p.ID),
			Translatable: linktemplate.PlatformTranslatable(p),
			TranslateOn:  exp.TranslateOn(p.ID),
			Kinds:        kinds,
		})
	}
	return out
}

func (s *Server) handleLinks(w http.ResponseWriter, r *http.Request) {
	view, err := s.b.LinkSettings(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	cacheStats, _ := s.b.LinkMediaCacheStats(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"links":      view,
		"platforms":  linkPlatformsOf(view.Configured.Expand),
		"mediaCache": cacheStats,
	})
}

func (s *Server) handleLinksCacheClear(w http.ResponseWriter, r *http.Request) {
	cleared, err := s.b.ClearLinkMediaCache(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	cacheStats, _ := s.b.LinkMediaCacheStats(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"cleared":    cleared,
		"mediaCache": cacheStats,
	})
}

func (s *Server) handleLinkSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key           string             `json:"key"`
		Version       string             `json:"version"`
		Bool          bool               `json:"bool"`
		Int           int                `json:"int"`
		Text          string             `json:"text"`
		Mode          string             `json:"mode"`
		Site          string             `json:"site"`
		Conversations []string           `json:"conversations"`
		Users         []string           `json:"users"`
		Card          config.LinkForward `json:"card"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	ch, err := buildLinkChange(body.Key, body.Bool, body.Int, body.Text, body.Mode, body.Site, body.Conversations, body.Users, body.Card)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	view, err := s.b.SetLinkSettings(r.Context(), ch, body.Version)
	cacheStats, _ := s.b.LinkMediaCacheStats(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":         false,
			"error":      err.Error(),
			"links":      view,
			"platforms":  linkPlatformsOf(view.Configured.Expand),
			"mediaCache": cacheStats,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"links":      view,
		"platforms":  linkPlatformsOf(view.Configured.Expand),
		"mediaCache": cacheStats,
	})
}

func buildLinkChange(key string, b bool, n int, text, mode, site string, convs, users []string, card config.LinkForward) (api.LinkSettingsChange, error) {
	switch config.LinkKey(strings.TrimSpace(key)) {
	case config.LinkContextEnabled,
		config.LinkEnabled,
		config.LinkBareBiliID,
		config.LinkRotateOnReject,
		config.LinkPanoramaOriginals,
		config.LinkVideoEnabled,
		config.LinkTranslateEnabled,
		config.LinkTweetTextCard,
		config.LinkArtistAutoDetect,
		config.LinkStripTrailingHashtags,
		config.LinkSendHistoryCheck,
		config.LinkSendForwardVideo,
		config.LinkSendForwardQuoteReply,
		config.LinkXSyndication:
		return api.LinkSettingsChange{Key: config.LinkKey(key), Bool: b}, nil
	case config.LinkMaxLinks,
		config.LinkImageMaxMB,
		config.LinkVideoMaxMB,
		config.LinkVideoTimeout,
		config.LinkDirectImageMax,
		config.LinkTranslateTimeout,
		config.LinkTranslateRetries,
		config.LinkTweetCardMaxHeight,
		config.LinkSendEchoWaitMS,
		config.LinkRatePerMinute,
		config.LinkRateMaxWait,
		config.LinkXFXTimeout:
		return api.LinkSettingsChange{Key: config.LinkKey(key), Int: n}, nil
	case config.LinkPrivateStatus,
		config.LinkStartEmoji,
		config.LinkDoneEmoji,
		config.LinkFailEmoji,
		config.LinkTranslateTarget,
		config.LinkTranslateModel,
		config.LinkTweetCardTheme,
		config.LinkArtistMode,
		config.LinkProxy:
		return api.LinkSettingsChange{Key: config.LinkKey(key), Text: text}, nil
	case config.LinkSendersMode:
		return api.LinkSettingsChange{Key: config.LinkSendersMode, Mode: mode, Text: text}, nil
	case config.LinkSendersUsers:
		return api.LinkSettingsChange{Key: config.LinkSendersUsers, Users: users}, nil
	case config.LinkList:
		return api.LinkSettingsChange{Key: config.LinkList, Mode: mode, Conversations: convs}, nil
	case config.LinkPlatformEnabled:
		return api.LinkSettingsChange{Key: config.LinkPlatformEnabled, Site: site, Bool: b}, nil
	case config.LinkKindEnabled:
		return api.LinkSettingsChange{Key: config.LinkKindEnabled, Site: site, Text: text, Bool: b}, nil
	case config.LinkPlatformImage:
		return api.LinkSettingsChange{Key: config.LinkPlatformImage, Site: site, Text: text}, nil
	case config.LinkPlatformTranslate:
		return api.LinkSettingsChange{Key: config.LinkPlatformTranslate, Site: site, Bool: b}, nil
	case config.LinkForwardCard:
		return api.LinkSettingsChange{Key: config.LinkForwardCard, Card: card}, nil
	default:
		return api.LinkSettingsChange{}, fmt.Errorf("不支持的链接设置键：%s", key)
	}
}

func (s *Server) handleKWReplyGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.b.KeywordReplyConfig(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var known []api.KnownLinkConversation
	if lv, err := s.b.LinkSettings(r.Context()); err == nil {
		known = lv.KnownConversations
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"config":             cfg,
		"knownConversations": known,
	})
}

func (s *Server) handleKWReplySave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Config kwreply.Config `json:"config"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	saved, err := s.b.SaveKeywordReplyConfig(r.Context(), body.Config)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"config": saved,
	})
}

func (s *Server) handleKWReplyTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text         string          `json:"text"`
		Conversation string          `json:"conversation"`
		Config       *kwreply.Config `json:"config,omitempty"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	var cfg kwreply.Config
	if body.Config != nil {
		valid, err := kwreply.NormalizeAndValidate(*body.Config)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg = valid
	} else {
		var err error
		cfg, err = s.b.KeywordReplyConfig(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	res := kwreply.TestMatch(cfg, body.Text, strings.TrimSpace(body.Conversation), nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"result": res,
	})
}

func (s *Server) handleExtConfigGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.b.ExtBridgeConfig(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var known []api.KnownLinkConversation
	if lv, err := s.b.LinkSettings(r.Context()); err == nil {
		known = lv.KnownConversations
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"config":             cfg,
		"knownConversations": known,
	})
}

func (s *Server) handleExtConfigSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Config extbridge.Config `json:"config"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	saved, err := s.b.SaveExtBridgeConfig(r.Context(), body.Config)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"config": saved,
	})
}

func (s *Server) handleExtReply(w http.ResponseWriter, r *http.Request) {
	var req extbridge.ReplyRequest
	if err := readJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	res, err := s.b.SendExtReply(r.Context(), req)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"result": res,
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ctx := r.Context()
	var writeMu sync.Mutex
	sendEvent := func(eventName string, payload any) bool {
		raw, err := json.Marshal(payload)
		if err != nil {
			return true
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !sendEvent("ready", map[string]any{"ok": true}) {
		return
	}
	if st, err := s.collectStatus(ctx); err == nil {
		if !sendEvent("status", st) {
			return
		}
	}

	sumikaCh, unsub := s.b.SubscribeLogs(128)
	if unsub != nil {
		defer unsub()
	}

	protoLogCh := make(chan logItem, 128)
	if pm := s.b.Protocol(); pm != nil {
		go func() {
			for {
				if ctx.Err() != nil {
					return
				}
				err := pm.StreamLogs(ctx, func(e protocolctl.LogEntry) {
					item := logItem{
						Time:    e.Time.Format("15:04:05"),
						Level:   e.Level,
						Module:  e.Module,
						Message: e.Message,
					}
					select {
					case protoLogCh <- item:
					default:
					}
				})
				if ctx.Err() != nil {
					return
				}
				wait := 4 * time.Second
				if errors.Is(err, protocolctl.ErrPasswordRequired) || errors.Is(err, protocolctl.ErrBadPassword) {
					wait = 10 * time.Second
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}()
	}

	statusTick := time.NewTicker(4 * time.Second)
	defer statusTick.Stop()
	pingTick := time.NewTicker(20 * time.Second)
	defer pingTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-sumikaCh:
			if !ok {
				sumikaCh = nil
				continue
			}
			if !sendEvent("log", logItem{
				Time:    e.Time.Format("15:04:05"),
				Level:   e.Level,
				Module:  e.Module,
				Message: e.Message,
			}) {
				return
			}
		case item := <-protoLogCh:
			if !sendEvent("log", item) {
				return
			}
		case <-statusTick.C:
			if st, err := s.collectStatus(ctx); err == nil {
				if !sendEvent("status", st) {
					return
				}
			}
		case <-pingTick.C:
			if !sendEvent("ping", map[string]int64{"ts": time.Now().UnixMilli()}) {
				return
			}
		}
	}
}
