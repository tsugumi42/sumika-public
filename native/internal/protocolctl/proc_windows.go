//go:build windows

package protocolctl

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func configureChild(cmd *exec.Cmd, hideWindow bool) {
	if !hideWindow {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
