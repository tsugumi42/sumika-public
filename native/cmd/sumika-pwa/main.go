// Sumika pure-Go tray + local PWA host (zero GUI toolkit dependencies).
//
//	go build -ldflags "-H windowsgui -s -w" -o sumika-pwa.exe ./cmd/sumika-pwa
//	sumika-pwa.exe [-root <dir>] [-data <dir>] [-account <id>] [-quiet]
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"strings"

	backend "sumika-native/internal/app"
	"sumika-native/internal/traywin"
)

//go:embed tray-32.png
var trayIconPNG []byte

const singleInstanceMutex = "Local\\SumikaPWA"

func main() {
	root := flag.String("root", "", "Sumika 资源根目录（默认按可执行文件与工作目录自动查找）")
	data := flag.String("data", "", "数据目录（默认读取 sumika.yml 中的 dataDir）")
	account := flag.String("account", "", "指定要接收的 QQ 小号（多个小号时需要）")
	quiet := flag.Bool("quiet", false, "静默启动到系统托盘，不自动打开浏览器")
	watch := flag.Bool("watch", false, "以守护进程模式运行（开机自启使用）")
	flag.Parse()

	opt := backend.Options{
		Root:    strings.TrimSpace(*root),
		DataDir: strings.TrimSpace(*data),
		Account: strings.TrimSpace(*account),
	}

	if *watch {
		os.Exit(runWatchdog(opt, watchChildArgs(os.Args[1:])))
	}

	watchedBy := os.Getenv(watchedByEnv)
	if watchedBy != "" {
		_ = os.Unsetenv(watchedByEnv)
	}

	release, already, err := traywin.SingleInstance(singleInstanceMutex)
	if err == nil && already {
		// Another sumika-pwa instance is already running: bring up the PWA console and exit.
		tmp := newPWAHost(opt, "", nil, nil)
		_ = tmp.OpenConsole()
		return
	}
	if release != nil {
		defer release()
	}

	var tray *traywin.Tray
	var h *pwaHost

	updateTooltip := func(s hostState) {
		if tray == nil || h == nil {
			return
		}
		tip := fmt.Sprintf("Sumika · %s (%s)", phaseText(s.Phase), h.WebURL())
		tray.SetTooltip(tip)
	}

	h = newPWAHost(opt, watchedBy, updateTooltip, func() {
		if tray != nil {
			tray.Quit()
		}
	})

	tray = traywin.New(traywin.Options{
		Tooltip: "Sumika · 本地 PWA 控制台",
		IconPNG: trayIconPNG,
		OnLeftClick: func() {
			go func() { _ = h.OpenConsole() }()
		},
		BuildMenu: func() []traywin.MenuItem {
			hs := h.current()
			phase := hs.Phase
			if phase == "" {
				phase = phaseStarting
			}
			switching := phase == phaseSwitching || phase == phaseStarting || phase == phaseStopping
			receiving := phase == phaseReceiving

			statusLabel := "状态：" + phaseText(phase)
			if hs.Account != "" {
				statusLabel += "（" + hs.Account + "）"
			}

			var recvItem traywin.MenuItem
			if receiving {
				recvItem = traywin.MenuItem{
					Label:   "停止接收 QQ",
					OnClick: func() { go h.StopReceive() },
				}
			} else {
				recvItem = traywin.MenuItem{
					Label:    "开始接收 QQ",
					Disabled: switching || hs.Account == "",
					OnClick:  func() { go h.StartReceive() },
				}
			}

			autoStartOn, autoStartOK := h.Autostart()
			autoRecvOn := h.AutoReceive()

			return []traywin.MenuItem{
				{
					Label:   "打开 Web 控制台 (" + strings.TrimPrefix(h.WebURL(), "http://") + ")",
					OnClick: func() { go func() { _ = h.OpenConsole() }() },
				},
				{Separator: true},
				{
					Label:    statusLabel,
					Disabled: true,
				},
				{
					Label:    "一键注入并连接小号",
					Disabled: switching || hs.Account == "",
					OnClick:  func() { go h.OneClickConnect() },
				},
				recvItem,
				{Separator: true},
				{
					Label:   "启动后自动接收 QQ",
					Checked: autoRecvOn,
					OnClick: func() { go func() { _ = h.SetAutoReceive(!autoRecvOn) }() },
				},
				{
					Label:    "开机自动启动",
					Checked:  autoStartOn,
					Disabled: !autoStartOK,
					OnClick:  func() { go func() { _ = h.SetAutostart(!autoStartOn) }() },
				},
				{Separator: true},
				{
					Label:   "退出 Sumika",
					OnClick: func() { h.RequestQuit() },
				},
			}
		},
		OnReady: func() {
			openOnBoot := !*quiet && watchedBy == ""
			go h.StartAll(openOnBoot)
		},
	})

	if err := tray.Run(); err != nil {
		h.logf("托盘消息循环退出异常：%v", err)
	}
	_ = h.Shutdown()
}
