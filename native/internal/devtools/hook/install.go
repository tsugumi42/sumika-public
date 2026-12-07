package hook

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"sumika-native/internal/devtools/gitrun"
)

// Install 是 sumika-dev hook install 的入口：将本仓 git 钩子路径切到仓库跟踪的 .githooks/。
func Install(args []string, root string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "用法：sumika-dev hook install（不带参数，配置 git core.hooksPath = .githooks）")
		return 2
	}
	hooksDir := filepath.Join(root, ".githooks")
	st, err := os.Stat(hooksDir)
	if err != nil || !st.IsDir() {
		fmt.Fprintf(stderr, "错误：找不到 %s 目录，未修改 core.hooksPath\n", hooksDir)
		return 1
	}
	_, errOut, code, err := gitrun.RunStderr(root, nil, nil, "config", "core.hooksPath", ".githooks")
	if err != nil {
		fmt.Fprintf(stderr, "错误：起不来 git：%v\n", err)
		return 1
	}
	if code != 0 {
		fmt.Fprintf(stderr, "错误：git config core.hooksPath .githooks 失败（退出码 %d）：%s\n", code, strings.TrimSpace(string(errOut)))
		return 1
	}
	fmt.Fprintln(stdout, "已安装原生 git 钩子：git config core.hooksPath .githooks")
	return 0
}
