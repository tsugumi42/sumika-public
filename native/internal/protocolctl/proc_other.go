//go:build !windows

package protocolctl

import "os/exec"

func configureChild(_ *exec.Cmd, _ bool) {}
