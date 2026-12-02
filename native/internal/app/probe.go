package app

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"sumika-native/internal/config"
	"sumika-native/internal/paths"
)

// DialContextFunc 允许测试替换拨号。
type DialContextFunc func(context.Context, string, string) (net.Conn, error)

// receiveProbeTimeout 是自动接收前试连协议端的时限：只做一次 TCP 握手，不连真服务、不发 WebSocket
const receiveProbeTimeout = 2 * time.Second

// CheckReceiveReady 是自动接收在拆掉本地后台之前做的便宜检查：号在配置里、有 URL、取得到令牌，
// 协议端地址能连上（TCP 连一下就断，2 秒）。令牌和 URL 只用于检查，错误里不回显令牌。
// 它不建库、不改数据目录、不装适配器；检查过了才值得关掉本地可用去开完整接收。
func CheckReceiveReady(ctx context.Context, opt Options, account string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	location, err := ResourceRoot(opt.Root)
	if err != nil {
		return err
	}
	cfg, err := config.LoadIn(location.Dir, opt.DataDir)
	if err != nil {
		return fmt.Errorf("读配置：%w", err)
	}
	dataDir := opt.DataDir
	if dataDir == "" {
		dataDir = cfg.DataDirIn(location.Dir)
	}
	p, err := paths.Open(dataDir)
	if err != nil {
		return err
	}
	acct, err := pickAccount(cfg, account)
	if err != nil {
		return err
	}
	raw := strings.TrimSpace(acct.URL)
	if raw == "" {
		return fmt.Errorf("账号 %s 没有写 qq.accounts[].url：这一版不自动找协议端地址", config.MaskID(string(acct.ID)))
	}
	if _, err := tokenFor(p, acct); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("账号 %s 的 qq.accounts[].url 读不懂", config.MaskID(string(acct.ID)))
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return fmt.Errorf("账号 %s 的 qq.accounts[].url 只认 ws:// 或 wss://", config.MaskID(string(acct.ID)))
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	endpoint := net.JoinHostPort(u.Hostname(), port)
	dial := opt.DialContext
	if dial == nil {
		d := &net.Dialer{Timeout: receiveProbeTimeout}
		dial = d.DialContext
	}
	probe, cancel := context.WithTimeout(ctx, receiveProbeTimeout)
	defer cancel()
	conn, err := dial(probe, "tcp", endpoint)
	if conn != nil {
		conn.Close()
	}
	if err != nil {
		return fmt.Errorf("协议端地址连不上：%w", err)
	}
	return nil
}
