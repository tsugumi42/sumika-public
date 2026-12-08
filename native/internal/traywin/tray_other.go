//go:build !windows

package traywin

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// SingleInstance is a no-op lock on non-Windows platforms.
func SingleInstance(_ string) (func(), bool, error) {
	return func() {}, false, nil
}

// KeepRunning is a no-op on non-Windows platforms.
func KeepRunning(_ bool) {}

// Tray provides a signal-driven headless fallback on non-Windows platforms.
type Tray struct {
	opt  Options
	once sync.Once
	done chan struct{}
}

// New creates a headless Tray fallback.
func New(opt Options) *Tray {
	return &Tray{opt: opt, done: make(chan struct{})}
}

// Run invokes OnReady and blocks until Quit or SIGINT/SIGTERM.
func (t *Tray) Run() error {
	if t.opt.OnReady != nil {
		go t.opt.OnReady()
	}
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	select {
	case <-t.done:
	case <-sig:
	}
	return nil
}

// SetTooltip is a no-op on non-Windows platforms.
func (t *Tray) SetTooltip(_ string) {}

// Quit stops Run.
func (t *Tray) Quit() {
	t.once.Do(func() { close(t.done) })
}
