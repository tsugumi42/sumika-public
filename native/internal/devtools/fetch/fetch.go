package fetch

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

const fetchUsage = `用法：sumika-dev fetch <目标> [参数]
  tools                 下载并核验 rg、fd 到 vendor/bin/
  assets                下载并核验文渊圆体 v1.100 与 Twemoji v17.0.3
  twemoji [--yes] [--version vX.Y.Z] [--tgz 文件] [--out 目录]
                        下载或从本地压缩包更新 Twemoji（默认干跑）
  ort [--yes]           下载并双重核验 onnxruntime.dll（默认干跑）
`

var targets = map[string]func(args []string, root string, stdout, stderr io.Writer) int{
	"tools":   runTools,
	"assets":  runAssets,
	"twemoji": runTwemoji,
	"ort":     runORT,
}

// HasTarget 报告 name 是否是已登记的 fetch 子目标。
func HasTarget(name string) bool {
	_, ok := targets[name]
	return ok
}

// TargetNames 返回所有受支持的 fetch 子目标（排序后）。
func TargetNames() []string {
	names := make([]string, 0, len(targets))
	for n := range targets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Run 是 sumika-dev fetch 的入口。
func Run(args []string, root string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "fetch 后面要跟目标名（现有：%s）\n%s", strings.Join(TargetNames(), "、"), fetchUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, fetchUsage)
		return 0
	}
	fn, ok := targets[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "fetch 不认识的目标 %q（现有：%s）\n%s", args[0], strings.Join(TargetNames(), "、"), fetchUsage)
		return 2
	}
	return fn(args[1:], root, stdout, stderr)
}
