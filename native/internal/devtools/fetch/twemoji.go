package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	twemojiRepo       = "jdecked/twemoji"
	twemojiMinFiles   = 3000
	twemojiUserAgent  = "sumika-update-twemoji"
	twemojiAPITimeout = 30 * time.Second
	twemojiDLTimeout  = 300 * time.Second
)

var (
	twemojiTagRe = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	twemojiSVGRe = regexp.MustCompile(`^[0-9a-f]+(-[0-9a-f]+)*\.svg$`)
)

// TwemojiOptions 控制 fetch twemoji 的行为，测试里可替换 API/下载地址与最小文件数。
type TwemojiOptions struct {
	Root            string
	Yes             bool
	Version         string
	OutDir          string
	TgzPath         string
	APIBaseURL      string
	DownloadBaseURL string
	Client          *http.Client
	MinFiles        int
}

func latestTwemojiTag(ctx context.Context, client *http.Client, apiBase string) (string, error) {
	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(apiBase, "/"), twemojiRepo)
	reqCtx, cancel := context.WithTimeout(ctx, twemojiAPITimeout)
	defer cancel()
	data, err := httpGet(reqCtx, client, url, twemojiUserAgent, "application/vnd.github+json")
	if err != nil {
		return "", fmt.Errorf("查最新发布失败：%w", err)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", fmt.Errorf("解析最新发布响应失败：%w", err)
	}
	if !twemojiTagRe.MatchString(payload.TagName) {
		return "", fmt.Errorf("最新发布的标签不对劲：%s", payload.TagName)
	}
	return payload.TagName, nil
}

// InstallTwemojiFromBytes 校验压缩包内的 Twemoji SVG 白名单、数量、1f44d.svg 与 LICENSE-GRAPHICS，
// 然后以 .new / .old 原子切换写入 outDir。校验失败不触碰旧目录。
func InstallTwemojiFromBytes(tgzData []byte, tag, outDir string, minFiles int, stdout io.Writer) error {
	if !twemojiTagRe.MatchString(tag) {
		return fmt.Errorf("发布标签格式不对：%s（应形如 v17.0.3）", tag)
	}
	if minFiles <= 0 {
		minFiles = twemojiMinFiles
	}
	files, err := readTarGzFiles(tgzData)
	if err != nil {
		return err
	}

	svgs := make(map[string][]byte, len(files))
	var license []byte
	for p, content := range files {
		parts := strings.Split(p, "/") // 第一段是 twemoji-17.0.3 这样的顶层目录
		if len(parts) == 4 && parts[1] == "assets" && parts[2] == "svg" && twemojiSVGRe.MatchString(parts[3]) {
			head := content
			if len(head) > 200 {
				head = head[:200]
			}
			if !bytes.Contains(head, []byte("<svg")) {
				return fmt.Errorf("%s 不像 SVG", p)
			}
			svgs[parts[3]] = content
		} else if len(parts) == 2 && parts[1] == "LICENSE-GRAPHICS" {
			license = content
		}
	}
	if len(svgs) < minFiles {
		return fmt.Errorf("只读到 %d 个 SVG（至少 %d），压缩包的目录结构可能变了，没动旧目录", len(svgs), minFiles)
	}
	if _, ok := svgs["1f44d.svg"]; !ok {
		return errors.New("里面没有 1f44d.svg（程序靠它判断目录有效），没动旧目录")
	}
	if len(license) == 0 {
		return errors.New("里面没有 LICENSE-GRAPHICS，没动旧目录")
	}

	fresh := outDir + ".new"
	old := outDir + ".old"
	_ = os.RemoveAll(fresh)
	if err := os.MkdirAll(fresh, 0o755); err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(fresh)
		}
	}()

	for name, content := range svgs {
		if err := os.WriteFile(filepath.Join(fresh, name), content, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(fresh, "LICENSE-GRAPHICS"), license, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(fresh, "VERSION"), []byte(tag+"\n"), 0o644); err != nil {
		return err
	}

	_ = os.RemoveAll(old)
	hadOld := false
	if _, err := os.Stat(outDir); err == nil {
		if err := os.Rename(outDir, old); err != nil {
			return err
		}
		hadOld = true
	}
	if err := os.Rename(fresh, outDir); err != nil {
		if hadOld {
			_ = os.Rename(old, outDir)
		}
		return err
	}
	ok = true
	_ = os.RemoveAll(old)
	fmt.Fprintf(stdout, "Twemoji %s：%d 个 SVG，写到 %s\n", tag, len(svgs), outDir)
	return nil
}

// FetchTwemoji 执行 fetch twemoji（默认干跑，加 --yes 才真正下载和落盘）。
func FetchTwemoji(ctx context.Context, opt TwemojiOptions, stdout, stderr io.Writer) int {
	if opt.APIBaseURL == "" {
		opt.APIBaseURL = "https://api.github.com"
	}
	if opt.DownloadBaseURL == "" {
		opt.DownloadBaseURL = "https://github.com"
	}
	out := opt.OutDir
	if out == "" {
		out = filepath.Join(opt.Root, "native", "twemoji")
	}
	if abs, err := filepath.Abs(out); err == nil {
		out = abs
	}

	tag := opt.Version
	if tag == "" && opt.TgzPath == "" {
		var err error
		tag, err = latestTwemojiTag(ctx, opt.Client, opt.APIBaseURL)
		if err != nil {
			fmt.Fprintf(stderr, "出错：%v\n", err)
			return 1
		}
	}
	if tag == "" || !twemojiTagRe.MatchString(tag) {
		fmt.Fprintln(stderr, "出错：用 --tgz 时要用 --version vX.Y.Z 说明是哪个发布")
		return 1
	}

	url := fmt.Sprintf("%s/%s/archive/refs/tags/%s.tar.gz", strings.TrimRight(opt.DownloadBaseURL, "/"), twemojiRepo, tag)
	current := "（没有）"
	if b, err := os.ReadFile(filepath.Join(out, "VERSION")); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			current = s
		}
	}

	fmt.Fprintf(stdout, "目标目录：%s\n", out)
	if opt.TgzPath != "" {
		fmt.Fprintf(stdout, "现有版本：%s；要取的：%s（本地文件 %s）\n", current, tag, opt.TgzPath)
	} else {
		fmt.Fprintf(stdout, "现有版本：%s；要取的：%s（%s）\n", current, tag, url)
	}
	if !opt.Yes {
		fmt.Fprintln(stdout, "干跑，没下载也没写。确定要换就加 --yes。")
		return 0
	}

	var tgzData []byte
	var err error
	if opt.TgzPath != "" {
		tgzData, err = os.ReadFile(opt.TgzPath)
	} else {
		dlCtx, cancel := context.WithTimeout(ctx, twemojiDLTimeout)
		defer cancel()
		tgzData, err = httpGet(dlCtx, opt.Client, url, twemojiUserAgent, "")
	}
	if err != nil {
		fmt.Fprintf(stderr, "出错：%v\n", err)
		return 1
	}

	if err := InstallTwemojiFromBytes(tgzData, tag, out, opt.MinFiles, stdout); err != nil {
		fmt.Fprintf(stderr, "出错：%v\n", err)
		return 1
	}
	return 0
}

const twemojiUsage = `用法：sumika-dev fetch twemoji [--yes] [--version vX.Y.Z] [--tgz 文件.tgz] [--out 目录]
  不带 --yes：干跑，只打印目标版本与目录，不下载也不写磁盘
  --yes             真正下载并原子替换目标目录
  --version vX.Y.Z  指定发布标签（不带时查 GitHub 最新发布）
  --tgz 文件.tgz    用已下载的本地压缩包（须配合 --version）
  --out 目录        写入指定目录（默认 native/twemoji）
`

func runTwemoji(args []string, root string, stdout, stderr io.Writer) int {
	opt := TwemojiOptions{Root: root}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			fmt.Fprint(stdout, twemojiUsage)
			return 0
		case "--yes":
			opt.Yes = true
		case "--version":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "缺少 --version 的值\n%s", twemojiUsage)
				return 2
			}
			i++
			opt.Version = args[i]
		case "--tgz":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "缺少 --tgz 的值\n%s", twemojiUsage)
				return 2
			}
			i++
			opt.TgzPath = args[i]
		case "--out":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "缺少 --out 的值\n%s", twemojiUsage)
				return 2
			}
			i++
			opt.OutDir = args[i]
		default:
			fmt.Fprintf(stderr, "不认识的参数：%s\n%s", args[i], twemojiUsage)
			return 2
		}
	}
	return FetchTwemoji(context.Background(), opt, stdout, stderr)
}
