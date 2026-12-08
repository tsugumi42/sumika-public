package toolchain

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNodeNotFound reports that no usable Node.js executable was found on PATH or standard install dirs.
var ErrNodeNotFound = errors.New("未找到 Node.js 可执行文件，请先安装 Node.js 或将其加入 PATH")

func regularFileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// FindNode locates the local Node.js executable via PATH or standard Windows install directories.
func FindNode() (string, error) {
	return findNodeIn(exec.LookPath, regularFileExists, os.Getenv("ProgramFiles"), os.Getenv("ProgramW6432"), os.Getenv("LocalAppData"))
}

func findNodeIn(lookPath func(string) (string, error), exists func(string) bool, programFiles, programW6432, localAppData string) (string, error) {
	if lookPath != nil {
		if p, err := lookPath("node"); err == nil && strings.TrimSpace(p) != "" {
			return p, nil
		}
	}
	if runtime.GOOS == "windows" && exists != nil {
		candidates := []string{}
		for _, base := range []string{programFiles, programW6432} {
			if strings.TrimSpace(base) != "" {
				candidates = append(candidates, filepath.Join(base, "nodejs", "node.exe"))
			}
		}
		if strings.TrimSpace(localAppData) != "" {
			candidates = append(candidates, filepath.Join(localAppData, "Programs", "nodejs", "node.exe"))
		}
		for _, c := range candidates {
			if exists(c) {
				return c, nil
			}
		}
	}
	return "", ErrNodeNotFound
}
