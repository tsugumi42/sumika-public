package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	backend "sumika-native/internal/app"
	"sumika-native/internal/applog"
	"sumika-native/internal/config"
	"sumika-native/internal/filelog"
	"sumika-native/internal/watchdog"
)

const (
	watchedByEnv   = "SUMIKA_WATCHED_BY"
	watchLogPrefix = "watch"
)

func watchChildArgs(args []string) []string {
	out := make([]string, 0, len(args)+1)
	hasQuiet := false
	for _, a := range args {
		n := strings.TrimLeft(a, "-")
		if len(a)-len(n) <= 2 && len(a) > len(n) {
			if n == "watch" || n == "watch=true" {
				continue
			}
			if n == "quiet" || n == "quiet=true" {
				hasQuiet = true
			}
		}
		out = append(out, a)
	}
	if !hasQuiet {
		out = append(out, "-quiet")
	}
	return out
}

func watchDataDir(opt backend.Options) (dir string, fallback bool, err error) {
	if d, err := resolveDataDir(opt); err == nil {
		return d, false, nil
	}
	base, cerr := os.UserCacheDir()
	if cerr != nil {
		return "", false, cerr
	}
	return filepath.Join(base, appName, "watchdog"), true, nil
}

func watchLockName(dataDir string) string {
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(filepath.Clean(dataDir))))
	return fmt.Sprintf("SumikaWatchdog-%08x", h.Sum32())
}

func watchParamsWith(opt backend.Options, logf func(string, ...any), onConfig func(config.Config)) watchdog.Params {
	w := config.DefaultWatchdog()
	if loc, err := backend.ResourceRoot(opt.Root); err != nil {
		logf("读不到资源根，看门狗用默认设置：%v", err)
	} else if cfg, err := config.LoadIn(loc.Dir, opt.DataDir); err != nil {
		logf("读不了配置，看门狗用默认设置：%v", err)
	} else {
		w = cfg.Watchdog
		if onConfig != nil {
			onConfig(cfg)
		}
	}
	return watchdog.ParamsFrom(w)
}

func openWatchLog(dir string) *applog.Root {
	root := applog.New(filelog.New(dir, watchLogPrefix, nil, time.Now), time.Now)
	root.SetRedact(func(s string) string { return backend.RedactLog(s, nil) })
	return root
}

func runWatchdog(opt backend.Options, childArgs []string) int {
	dir, fallback, err := watchDataDir(opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "守护进程找不到放记录的地方：", err)
		return 2
	}
	root := openWatchLog(dir)
	defer root.Close()
	logf := root.Logf(applog.Watch)
	exe, err := os.Executable()
	if err != nil {
		logf("找不到自己的路径，守护进程退出：%v", err)
		return 2
	}
	release, ok, err := watchdog.AcquireLock(watchLockName(dir))
	if err != nil {
		logf("取守护进程的锁失败，退出：%v", err)
		return 2
	}
	if !ok {
		logf("已经有一个守护进程在守着这个数据目录，这个直接退出")
		return 0
	}
	defer release()
	if fallback {
		logf("读不到配置里的数据目录，守护进程的记录先放在 %s", dir)
	}
	logf("守护进程启动，进程 %d，拉起 %s %v", os.Getpid(), exe, childArgs)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	sup := &watchdog.Supervisor{
		DataDir:  dir,
		Notifier: watchdog.ToastNotifier{},
		Params: func() watchdog.Params {
			return watchParamsWith(opt, logf, func(cfg config.Config) { backend.ApplyLogSettings(root, cfg.Logs) })
		},
		Spawn: func(context.Context) (watchdog.Child, error) {
			return watchdog.StartExec(exe, childArgs, []string{fmt.Sprintf("%s=%d", watchedByEnv, os.Getpid())})
		},
		Probe:        watchdog.ProbeCtl,
		ShuttingDown: watchdog.SystemShuttingDown,
		Logf:         root.Logf(applog.Watchdog),
		Warnf:        root.Warnf(applog.Watchdog),
		Errorf:       root.Errorf(applog.Watchdog),
	}
	switch sup.Run(ctx) {
	case watchdog.ResultGaveUp:
		return 1
	default:
		return 0
	}
}
