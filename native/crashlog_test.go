package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	backend "sumika-native/internal/app"
)

// 子进程里真的崩一次（另一个协程里没接住的 panic），看 crash.log 里有没有出错信息和调用栈。
// 旧代码（没有 SetCrashOutput）下 crash.log 不存在，这条会红。
func TestCrashLogCapturesPanic(t *testing.T) {
	t.Parallel()
	if dir := os.Getenv("SUMIKA_CRASH_CHILD"); dir != "" {
		if err := openCrashLog(dir, time.Now()); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			panic("编造的崩溃：crashlog 测试")
		}()
		<-done
		return
	}
	data := t.TempDir()
	if err := os.MkdirAll(filepath.Join(data, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashLogCapturesPanic$")
	cmd.Env = append(os.Environ(), "SUMIKA_CRASH_CHILD="+data)
	if err := cmd.Run(); err == nil {
		t.Fatal("子进程应该崩溃退出，却正常结束了")
	}
	b, err := os.ReadFile(filepath.Join(data, "logs", crashLogName))
	if err != nil {
		t.Fatalf("没有崩溃记录：%v", err)
	}
	got := string(b)
	for _, want := range []string{"桌面程序启动", "panic", "编造的崩溃：crashlog 测试", "goroutine"} {
		if !strings.Contains(got, want) {
			t.Fatalf("崩溃记录里缺 %q：\n%s", want, got)
		}
	}
}

// 数据目录还没初始化（没有 logs/）时不替它建目录
func TestCrashLogSkipsWithoutLogsDir(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	if err := openCrashLog(data, time.Now()); err != nil {
		t.Fatalf("没有 logs/ 时应该什么都不做，得到 err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "logs")); !os.IsNotExist(err) {
		t.Fatal("不该替它建 logs/")
	}
}

// 超过 1 MiB 上限时先截断再写启动标记，且不泄漏 *os.File（解除 SetCrashOutput 后 Windows 上能立刻删除文件）。
func TestCrashLogTruncatesAndClosesHandle(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	logs := filepath.Join(data, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logs, crashLogName)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxCrashLog+1), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = debug.SetCrashOutput(nil, debug.CrashOptions{}) })
	if err := openCrashLog(data, time.Date(2026, 12, 7, 2, 30, 0, 0, time.Local)); err != nil {
		t.Fatalf("openCrashLog 失败：%v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "xxxx") || !strings.HasPrefix(got, "—— 桌面程序启动 2026-12-07 02:30:00") {
		t.Fatalf("超限 crash.log 没有从头截断：%d 字节，开头 %q", len(b), got[:min(len(got), 80)])
	}
	if err := debug.SetCrashOutput(nil, debug.CrashOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("解除 SetCrashOutput 后文件仍被占用（*os.File 未关闭）：%v", err)
	}
}

// crashLogsDir 路由：demo 和解析失败统一回退到 os.DevNull（不能在 %APPDATA% 落盘），正常配置落到 <dataDir>/logs。
func TestCrashLogsDirRouting(t *testing.T) {
	t.Parallel()
	opt := logEnv(t)
	if got := crashLogsDir(opt, true); got != os.DevNull {
		t.Fatalf("demo 模式 crashLogsDir = %q, want %q", got, os.DevNull)
	}
	want := filepath.Join(opt.DataDir, "logs")
	if got := crashLogsDir(opt, false); got != want {
		t.Fatalf("正式模式 crashLogsDir = %q, want %q", got, want)
	}
	// 损坏配置导致 resolveDataDir 失败时同样落到 os.DevNull，不退回 %APPDATA%
	badDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(badDir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "config", "sumika.yml"), []byte(":\tinvalid: [yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := crashLogsDir(backend.Options{Root: badDir, DataDir: badDir}, false); got != os.DevNull {
		t.Fatalf("配置损坏时 crashLogsDir = %q, want %q", got, os.DevNull)
	}
	// os.DevNull 下拼 crash.log 必须无法建文件，确保 mygo.App.Run() 内置 logCrashes() 干净跳过
	if f, err := os.OpenFile(filepath.Join(os.DevNull, crashLogName), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644); err == nil {
		f.Close()
		t.Fatal("os.DevNull/crash.log 不该打开成功")
	}
}
