//go:build !windows

package runlow

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// acquireSlot 在非 Windows 平台上使用临时目录下的文件排他锁（flock）排队，进程退出时由内核自动释放。
func acquireSlot(lane, ns string, stderr io.Writer) (func(), error) {
	lockPath := filepath.Join(os.TempDir(), SlotName(lane, ns)+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	waited := false
	deadline := time.Now().Add(60 * time.Second)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = f.Close()
			return nil, err
		}
		if !waited && time.Now().After(deadline) {
			fmt.Fprintf(stderr, "run-low：%s 档已经有一个测试在跑，排队等名额\n", lane)
			waited = true
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func runProcess(cfg processConfig) int {
	cmd := exec.Command(cfg.Args[0], cfg.Args[1:]...)
	cmd.Dir = cfg.Dir
	cmd.Env = cfg.Env
	cmd.Stdin = cfg.Stdin
	cmd.Stdout = cfg.Stdout
	cmd.Stderr = cfg.Stderr
	err := cmd.Run()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	fmt.Fprintf(cfg.Stderr, "run-low：起不来 %s：%v\n", cfg.Args[0], err)
	return 1
}
