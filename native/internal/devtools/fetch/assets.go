package fetch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const assetsDownloadTimeout = 300 * time.Second

// PinnedFont 钉住的文渊圆体发布地址与 SHA-256（OFL-1.1）。
// 升级：改版本号和摘要，单独一个提交；CI 缓存键按 fetch/*.go 哈希自动失效。
var PinnedFont = struct {
	URL    string
	SHA256 string
}{
	URL:    "https://github.com/takushun-wu/WenYuanFonts/releases/download/v1.100/WenYuanRoundedSCVF.ttf",
	SHA256: "8572e6512ca491cea70296e22604957d35046eb56cec139fd67a5ddd6e62c657",
}

// PinnedTwemoji 钉住的 Twemoji 标签与源码压缩包 SHA-256。
var PinnedTwemoji = struct {
	Version string
	URL     string
	SHA256  string
}{
	Version: "v17.0.3",
	URL:     "https://github.com/jdecked/twemoji/archive/refs/tags/v17.0.3.tar.gz",
	SHA256:  "a0855654b633045ae2337537e77f1bb4361162f7fcd910e613eaab1d6d9c5fca",
}

// AssetsOptions 控制 fetch assets 的配置，测试里可替换 URL、摘要、客户端与最小 SVG 数量。
type AssetsOptions struct {
	Root            string
	FontURL         string
	FontSHA256      string
	FontDest        string
	TwemojiVersion  string
	TwemojiURL      string
	TwemojiSHA256   string
	TwemojiDir      string
	TwemojiMinFiles int
	Client          *http.Client
}

// FetchAssets 拉取并校验测试素材（文渊圆体 + Twemoji），已有且匹配则跳过。
// 两项均会尝试执行，任一项失败向 stderr 输出 ::error:: 注解并返回退出码 1。
func FetchAssets(ctx context.Context, opt AssetsOptions, stdout, stderr io.Writer) int {
	if opt.FontURL == "" {
		opt.FontURL = PinnedFont.URL
	}
	if opt.FontSHA256 == "" {
		opt.FontSHA256 = PinnedFont.SHA256
	}
	if opt.FontDest == "" {
		opt.FontDest = filepath.Join(opt.Root, "native", "fonts", "WenYuanRoundedSCVF.ttf")
	}
	if opt.TwemojiVersion == "" {
		opt.TwemojiVersion = PinnedTwemoji.Version
	}
	if opt.TwemojiURL == "" {
		opt.TwemojiURL = PinnedTwemoji.URL
	}
	if opt.TwemojiSHA256 == "" {
		opt.TwemojiSHA256 = PinnedTwemoji.SHA256
	}
	if opt.TwemojiDir == "" {
		opt.TwemojiDir = filepath.Join(opt.Root, "native", "twemoji")
	}

	steps := []struct {
		name string
		fn   func() error
	}{
		{"文渊圆体", func() error { return fetchFont(ctx, opt, stdout) }},
		{"Twemoji", func() error { return fetchPinnedTwemoji(ctx, opt, stdout) }},
	}

	bad := false
	for _, s := range steps {
		if err := s.fn(); err != nil {
			fmt.Fprintf(stderr, "::error::%s：%v\n", s.name, err)
			bad = true
		}
	}
	if bad {
		return 1
	}
	return 0
}

func fetchFont(ctx context.Context, opt AssetsOptions, stdout io.Writer) error {
	if got, err := sha256File(opt.FontDest); err == nil && strings.EqualFold(got, opt.FontSHA256) {
		fmt.Fprintf(stdout, "文渊圆体：已在、摘要对得上，跳过（%s）\n", opt.FontDest)
		return nil
	}
	dlCtx, cancel := context.WithTimeout(ctx, assetsDownloadTimeout)
	defer cancel()
	data, err := downloadVerified(dlCtx, opt.Client, opt.FontURL, opt.FontSHA256, "sumika-dev-fetch")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(opt.FontDest), 0o755); err != nil {
		return err
	}
	part := opt.FontDest + ".part"
	if err := os.WriteFile(part, data, 0o644); err != nil {
		_ = os.Remove(part)
		return err
	}
	if err := os.Rename(part, opt.FontDest); err != nil {
		_ = os.Remove(part)
		return err
	}
	fmt.Fprintf(stdout, "文渊圆体：装好了（%.1f MB）\n", float64(len(data))/1048576.0)
	return nil
}

func fetchPinnedTwemoji(ctx context.Context, opt AssetsOptions, stdout io.Writer) error {
	verFile := filepath.Join(opt.TwemojiDir, "VERSION")
	if b, err := os.ReadFile(verFile); err == nil && strings.TrimSpace(string(b)) == opt.TwemojiVersion {
		fmt.Fprintf(stdout, "Twemoji：已在 %s，跳过\n", opt.TwemojiVersion)
		return nil
	}
	dlCtx, cancel := context.WithTimeout(ctx, assetsDownloadTimeout)
	defer cancel()
	data, err := downloadVerified(dlCtx, opt.Client, opt.TwemojiURL, opt.TwemojiSHA256, twemojiUserAgent)
	if err != nil {
		return err
	}
	return InstallTwemojiFromBytes(data, opt.TwemojiVersion, opt.TwemojiDir, opt.TwemojiMinFiles, stdout)
}

func runAssets(args []string, root string, stdout, stderr io.Writer) int {
	for _, a := range args {
		switch a {
		case "-h", "--help":
			fmt.Fprintln(stdout, "用法：sumika-dev fetch assets\n  下载并核验文渊圆体 v1.100 与 Twemoji v17.0.3 到 native/fonts/ 与 native/twemoji/")
			return 0
		default:
			fmt.Fprintf(stderr, "不认识的参数：%s\n用法：sumika-dev fetch assets\n", a)
			return 2
		}
	}
	return FetchAssets(context.Background(), AssetsOptions{Root: root}, stdout, stderr)
}
