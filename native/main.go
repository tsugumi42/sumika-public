// Sumika 桌面入口：纯 Go 系统托盘 + 本地回环 PWA 控制台（零 GUI 工具包依赖），和 Go 后台在同一个进程里。
// 默认只看历史（archive）；托盘菜单或 PWA 控制台里可一键精准注入小号、开关 QQ 接收、管理链接解析与查看 QQ 历史/自动识图流。
//
//	go build -ldflags "-H windowsgui -s -w" -o sumika.exe .
//	sumika.exe [-root <资源根>] [-data <数据目录>] [-account <号>] [-quiet]
package main

import (
	_ "embed"
	"flag"
	"os"
	"strings"

	backend "sumika-native/internal/app"
	"sumika-native/internal/traywin"
)

//go:embed assets/tray/tray-32.png
var trayIconPNG []byte

const (
	appName             = "Sumika"
	singleInstanceMutex = "Local\\Sumika"
)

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

	watchedBy = os.Getenv(watchedByEnv)
	if watchedBy != "" {
		_ = os.Unsetenv(watchedByEnv)
	}

	release, already, err := traywin.SingleInstance(singleInstanceMutex)
	if err == nil && already {
		// 已有 Sumika 实例在运行：直接唤起本地 PWA 控制台后退出。
		tmp := newShell(opt, false)
		tmp.openWebConsole()
		return
	}
	if release != nil {
		defer release()
	}

	crashLogEnabled = true
	heartbeatEnabled = true

	sh := newShell(opt, false)
	sh.quiet = *quiet || watchedBy != ""
	sh.useWatchedAutostart()
	os.Exit(sh.run())
}
