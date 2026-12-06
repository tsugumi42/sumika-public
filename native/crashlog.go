package main

// 崩溃记录：-H windowsgui 编出来的程序没有控制台，Go 运行时崩溃（没接住的 panic、fatal error）时打到 stderr 的出错信息和调用栈
// 一行都留不下。2026-11-12 19:37 前后桌面程序就这样无声地没了，事后查不出死在哪。
// 这里用 runtime/debug.SetCrashOutput 把它另外写一份到 <数据目录>/logs/crash.log（追加写，没崩过就是空文件）。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	backend "sumika-native/internal/app"
)

// crashLogEnabled 只在真正的程序入口 runMain 里打开：崩溃输出管的是整个进程，运行时会一直持有一份复制的句柄；
// 测试直接调 openDeskLog 时若也打开，Windows 上 t.TempDir 收尾删不掉 crash.log（11-13 队列里三条桌面日志测试因此红）。
var crashLogEnabled bool

// crashLogName 是崩溃记录的文件名，放在 logs/ 下，和 desk-<日期>.log 挨着
const crashLogName = "crash.log"

// maxCrashLog 是单份 crash.log 的上限（1 MiB，与 mygo#2116 一致）；超过后在下次启动前截断重来。
const maxCrashLog = 1 << 20

// crashLogsDir 决定在 mygo.App.Run() 之前传给 mygo.App.SetPath(mygo.PathLogs, ...) 的目录：
// mygo v0.11+ 的 App.Run() 会在 WhenReady 之前自动在 PathLogs/crash.log 设崩溃输出。
//   - 演示模式（-demo）或数据目录解析失败时返回 os.DevNull，让 App.Run() 内置的 logCrashes() 找不到可写文件而跳过，
//     不会在 %APPDATA%\Sumika*\logs\ 留下多余的 crash.log；
//   - 正式模式且能解出数据目录时返回 <dataDir>/logs：SetPath 覆盖后 App.Path(PathLogs) 不自动 MkdirAll，
//     所以已初始化的目录在启动早期就能落到 <dataDir>/logs/crash.log，未初始化的目录也不会被凭空建出 logs/。
func crashLogsDir(opt backend.Options, demo bool) string {
	if demo {
		return os.DevNull
	}
	dir, err := resolveDataDir(opt)
	if err != nil || dir == "" {
		return os.DevNull
	}
	return filepath.Join(dir, "logs")
}

// openCrashLog 在 dataDir/logs 已经存在时打开 crash.log 并交给运行时；logs/ 还没建（数据目录没初始化）就不建、返回 nil。
// 每次启动先检查 1 MiB 上限并写一行启动标记，崩溃时运行时写的调用栈就落在它后面，能看出是哪一次启动崩的。
// SetCrashOutput 会复制句柄，这里写完即关，不泄漏 *os.File。
func openCrashLog(dataDir string, now time.Time) error {
	logs := filepath.Join(dataDir, "logs")
	if st, err := os.Stat(logs); err != nil || !st.IsDir() {
		return nil
	}
	path := filepath.Join(logs, crashLogName)
	// 先截断再按追加打开：Windows 下 O_APPEND 打开的句柄不能截断（同 mygo/crash.go）。
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxCrashLog {
		_ = os.Truncate(path, 0)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		return err
	}
	fmt.Fprintf(f, "—— 桌面程序启动 %s，进程 %d ——\n", now.Format("2006-01-02 15:04:05"), os.Getpid())
	return nil
}
