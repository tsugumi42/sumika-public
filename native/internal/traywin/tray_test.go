package traywin

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

func TestSingleInstanceMutex(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows mutex test")
	}
	name := fmt.Sprintf("Local\\SumikaTrayTest_%d", time.Now().UnixNano())
	rel1, dup1, err := SingleInstance(name)
	if err != nil || dup1 {
		t.Fatalf("first acquire failed: dup=%v err=%v", dup1, err)
	}
	_, dup2, err := SingleInstance(name)
	if err != nil || !dup2 {
		t.Fatalf("second acquire should detect duplicate: dup=%v err=%v", dup2, err)
	}
	rel1()
	rel3, dup3, err := SingleInstance(name)
	if err != nil || dup3 {
		t.Fatalf("acquire after release should succeed: dup=%v err=%v", dup3, err)
	}
	rel3()
}

func TestKeepRunningSmoke(t *testing.T) {
	KeepRunning(true)
	KeepRunning(false)
}
