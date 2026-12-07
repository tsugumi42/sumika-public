package fetch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const toolsDownloadTimeout = 120 * time.Second

// ToolSpec 描述一个钉死版本与各平台压缩包 SHA-256 的外部搜索工具。
type ToolSpec struct {
	Bin       string
	Repo      string
	TagPrefix string
	Version   string
	Asset     func(version, triple, ext string) string
	SHA256    map[string]string
}

// PinnedTools 钉住的版本和各平台压缩包的 SHA-256（来自 GitHub 官方发布文件 digest）。
// 升级：改版本号和摘要，单独一个提交。
var PinnedTools = []ToolSpec{
	{
		Bin:       "rg",
		Repo:      "BurntSushi/ripgrep",
		TagPrefix: "",
		Version:   "15.2.0",
		Asset: func(version, triple, ext string) string {
			return fmt.Sprintf("ripgrep-%s-%s.%s", version, triple, ext)
		},
		SHA256: map[string]string{
			"x86_64-pc-windows-msvc":    "71b2fef860abe467217a538ff31de02f5258807c0129f771846f87bd029aafc5",
			"aarch64-pc-windows-msvc":   "e4abca10c3a64ebea742667dd7009449d49403db5460dd6873e389fa2945360f",
			"x86_64-unknown-linux-musl": "33e15bcf1624b25cdd2a55813a47a2f95dbe126268203e76aa6a585d1e7b149c",
		},
	},
	{
		Bin:       "fd",
		Repo:      "sharkdp/fd",
		TagPrefix: "v",
		Version:   "10.5.0",
		Asset: func(version, triple, ext string) string {
			return fmt.Sprintf("fd-v%s-%s.%s", version, triple, ext)
		},
		SHA256: map[string]string{
			"x86_64-pc-windows-msvc":    "a227701b8551c35a9931d9f6da75503cf86d88e182d71fb849a70864c5d57cd7",
			"aarch64-pc-windows-msvc":   "a2bcddcfd259b05357a77bbc6cd671fdb30f63fd266a0e748305890a8c5ceaa6",
			"x86_64-unknown-linux-musl": "761c72dc8e120d85b22292063be8a796e2eeb20eb3e4f38b8fa2343ccf3514a7",
		},
	},
}

// ToolsOptions 控制 fetch tools 的运行环境，测试里可以替换平台、服务器与工具列表。
type ToolsOptions struct {
	Root         string
	GOOS         string
	GOARCH       string
	CI           bool
	BaseURL      string
	Client       *http.Client
	Tools        []ToolSpec
	CheckVersion func(exe string) string
}

func platformTarget(goos, goarch string) (triple, ext, exe string) {
	arch := goarch
	switch goarch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}
	switch goos {
	case "windows":
		return arch + "-pc-windows-msvc", "zip", ".exe"
	case "darwin":
		return arch + "-apple-darwin", "tar.gz", ""
	default:
		return arch + "-unknown-linux-musl", "tar.gz", ""
	}
}

func defaultCheckVersion(exe string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	first, _, _ := strings.Cut(out.String(), "\n")
	return strings.TrimSpace(first)
}

func findNamedFile(dir, name string) (string, error) {
	var found string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == name {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return found, nil
}

// FetchTools 下载并校验 rg、fd 到 <Root>/vendor/bin/。
// 非 CI 环境单工具失败只打警告返回 0；CI=true 时跑完其余工具后返回 1。
func FetchTools(ctx context.Context, opt ToolsOptions, stdout, stderr io.Writer) int {
	if opt.GOOS == "" {
		opt.GOOS = runtime.GOOS
	}
	if opt.GOARCH == "" {
		opt.GOARCH = runtime.GOARCH
	}
	if opt.BaseURL == "" {
		opt.BaseURL = "https://github.com"
	}
	if len(opt.Tools) == 0 {
		opt.Tools = PinnedTools
	}
	if opt.CheckVersion == nil {
		opt.CheckVersion = defaultCheckVersion
	}

	binDir := filepath.Join(opt.Root, "vendor", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "创建目录 %s 失败：%v\n", binDir, err)
		return 1
	}

	triple, ext, exe := platformTarget(opt.GOOS, opt.GOARCH)
	exitCode := 0
	for _, t := range opt.Tools {
		if err := fetchOneTool(ctx, opt, binDir, triple, ext, exe, t, stdout); err != nil {
			fmt.Fprintf(stderr, "%s：%v。搜内容 / 找文件工具暂时不可用，联网后运行 sumika-dev fetch tools 重试。\n", t.Bin, err)
			if opt.CI {
				exitCode = 1
			}
		}
	}
	return exitCode
}

func fetchOneTool(ctx context.Context, opt ToolsOptions, binDir, triple, ext, exe string, t ToolSpec, stdout io.Writer) error {
	target := filepath.Join(binDir, t.Bin+exe)
	if st, err := os.Stat(target); err == nil && !st.IsDir() && st.Size() > 0 {
		fmt.Fprintf(stdout, "%s：已存在，跳过\n", t.Bin)
		return nil
	}
	want, ok := t.SHA256[triple]
	if !ok || want == "" {
		return fmt.Errorf("这个平台（%s）没有钉住的摘要，不下载；要用就在 PinnedTools 里补上官方发布文件的 SHA-256", triple)
	}
	asset := t.Asset(t.Version, triple, ext)
	url := fmt.Sprintf("%s/%s/releases/download/%s%s/%s", strings.TrimRight(opt.BaseURL, "/"), t.Repo, t.TagPrefix, t.Version, asset)
	fmt.Fprintf(stdout, "%s：下载 %s（%s）\n", t.Bin, t.Version, url)

	dlCtx, cancel := context.WithTimeout(ctx, toolsDownloadTimeout)
	defer cancel()
	archiveBytes, err := downloadVerified(dlCtx, opt.Client, url, want, "sumika-dev-fetch")
	if err != nil {
		return err
	}

	tmp := filepath.Join(binDir, ".tmp-"+t.Bin)
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if ext == "zip" {
		if err := extractZipBytes(archiveBytes, tmp); err != nil {
			return fmt.Errorf("解压失败：%w", err)
		}
	} else {
		if err := extractTarGzBytes(archiveBytes, tmp); err != nil {
			return fmt.Errorf("解压失败：%w", err)
		}
	}

	foundExe, err := findNamedFile(tmp, t.Bin+exe)
	if err != nil {
		return err
	}
	if foundExe == "" {
		return fmt.Errorf("压缩包里没有 %s", t.Bin+exe)
	}
	if err := os.Rename(foundExe, target); err != nil {
		return err
	}
	if opt.GOOS != "windows" {
		_ = os.Chmod(target, 0o755)
	}
	ver := opt.CheckVersion(target)
	if ver != "" {
		fmt.Fprintf(stdout, "%s：完成，%s\n", t.Bin, ver)
	} else {
		fmt.Fprintf(stdout, "%s：完成\n", t.Bin)
	}
	return nil
}

func runTools(args []string, root string, stdout, stderr io.Writer) int {
	for _, a := range args {
		switch a {
		case "-h", "--help":
			fmt.Fprintln(stdout, "用法：sumika-dev fetch tools\n  下载钉死版本与 SHA-256 的 rg、fd 到 vendor/bin/；已有则跳过，CI=true 时失败退出码 1")
			return 0
		default:
			fmt.Fprintf(stderr, "不认识的参数：%s\n用法：sumika-dev fetch tools\n", a)
			return 2
		}
	}
	return FetchTools(context.Background(), ToolsOptions{
		Root: root,
		CI:   os.Getenv("CI") == "true",
	}, stdout, stderr)
}
