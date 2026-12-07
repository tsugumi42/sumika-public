package fetch

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const ortDownloadTimeout = 300 * time.Second

// ORTSpec 描述钉死的官方 onnxruntime 发布包及内含动态库的双重 SHA-256。
// DLLSHA256 必须与 native/internal/localmodels/ort/known.go 中登记的一致。
type ORTSpec struct {
	Version   string
	GOOS      string
	GOARCH    string
	Asset     string
	URL       string
	ZipSHA256 string
	DLLSHA256 string
	SizeHint  string
}

// PinnedORT 钉死的官方 ONNX Runtime 1.24.4 发布包（windows/amd64）。
var PinnedORT = ORTSpec{
	Version:   "1.24.4",
	GOOS:      "windows",
	GOARCH:    "amd64",
	Asset:     "onnxruntime-win-x64-1.24.4.zip",
	URL:       "https://github.com/microsoft/onnxruntime/releases/download/v1.24.4/onnxruntime-win-x64-1.24.4.zip",
	ZipSHA256: "d2319fddfb6ea4db99ccc4b60c85c517bcd855721f5daa6a06d40d7cb2ee2357",
	DLLSHA256: "b95efb2113b603bbbf3f191061c5516a871ed546893c820e4f3b7b6c358dbf2a",
	SizeHint:  "约 71 MB",
}

// ORTOptions 控制 fetch ort 的行为，测试里可替换平台、规格和 HTTP 客户端。
type ORTOptions struct {
	Root   string
	Yes    bool
	GOOS   string
	GOARCH string
	Spec   *ORTSpec
	Client *http.Client
}

func findFileBySlashSuffix(dir, suffix string) (string, error) {
	var found string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(filepath.ToSlash(p), suffix) {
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

// FetchORT 执行 fetch ort：默认干跑（不联网、不写文件），传 Yes 才下载并双重校验 zip 与 dll 的 SHA-256。
func FetchORT(ctx context.Context, opt ORTOptions, stdout, stderr io.Writer) int {
	spec := PinnedORT
	if opt.Spec != nil {
		spec = *opt.Spec
	}
	if opt.GOOS == "" {
		opt.GOOS = runtime.GOOS
	}
	if opt.GOARCH == "" {
		opt.GOARCH = runtime.GOARCH
	}

	target := filepath.Join(opt.Root, "vendor", "ort", spec.Version, "onnxruntime.dll")
	fmt.Fprintf(stdout, "onnxruntime %s（%s/%s）\n", spec.Version, spec.GOOS, spec.GOARCH)
	fmt.Fprintf(stdout, "  地址：%s（%s）\n", spec.URL, spec.SizeHint)
	fmt.Fprintf(stdout, "  压缩包期望的 SHA-256：%s\n", spec.ZipSHA256)
	fmt.Fprintf(stdout, "  解出 lib/onnxruntime.dll，放到：%s\n", target)
	fmt.Fprintf(stdout, "  取回后核 lib/onnxruntime.dll 的 SHA-256：%s（也登记在 known.go 里）\n", spec.DLLSHA256)

	if !opt.Yes {
		fmt.Fprintln(stdout, "\n干跑：没有联网，没有写任何文件。要真下载，等主人明说\"下载\"，再加 --yes。")
		return 0
	}

	if err := downloadORT(ctx, opt, spec, target, stdout); err != nil {
		fmt.Fprintf(stderr, "出错：%v\n", err)
		return 1
	}
	return 0
}

func downloadORT(ctx context.Context, opt ORTOptions, spec ORTSpec, target string, stdout io.Writer) error {
	if opt.GOOS != spec.GOOS || opt.GOARCH != spec.GOARCH {
		return fmt.Errorf("这个平台（%s/%s）没有钉住的包；要用就在 PinnedORT 里补上官方发布文件的地址和 SHA-256", opt.GOOS, opt.GOARCH)
	}
	if _, err := os.Stat(target); err == nil {
		have, serr := sha256File(target)
		if serr != nil {
			return fmt.Errorf("读取已有文件失败：%w", serr)
		}
		if !strings.EqualFold(have, spec.DLLSHA256) {
			return fmt.Errorf("%s 已存在，但 SHA-256 和钉住的不一样（要 %s，现有 %s）：这不是钉住的那份，不拿来用也不覆盖；确认没用的话删掉它再重新下载", target, spec.DLLSHA256, have)
		}
		fmt.Fprintf(stdout, "已存在，不重复下载：%s（SHA-256 %s，和钉住的一致）\n", target, have)
		return nil
	}

	fmt.Fprintf(stdout, "下载 %s\n", spec.URL)
	dlCtx, cancel := context.WithTimeout(ctx, ortDownloadTimeout)
	defer cancel()
	zipBytes, err := httpGet(dlCtx, opt.Client, spec.URL, "sumika-dev-fetch", "")
	if err != nil {
		return err
	}
	gotZip := sha256Bytes(zipBytes)
	if !strings.EqualFold(gotZip, spec.ZipSHA256) {
		return fmt.Errorf("压缩包的 SHA-256 对不上，什么都没写（要 %s，下到的是 %s）", spec.ZipSHA256, gotZip)
	}

	tmp := filepath.Join(opt.Root, "vendor", "ort", ".tmp-"+spec.Version)
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if err := extractZipBytes(zipBytes, tmp); err != nil {
		return err
	}
	dll, err := findFileBySlashSuffix(tmp, "/lib/onnxruntime.dll")
	if err != nil {
		return err
	}
	if dll == "" {
		entries, _ := os.ReadDir(tmp)
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return fmt.Errorf("压缩包里没有 lib/onnxruntime.dll（解出了 %s 下的这些：%s）", filepath.Base(tmp), strings.Join(names, "、"))
	}
	dllSHA, err := sha256File(dll)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "  lib/onnxruntime.dll 的 SHA-256：%s\n", dllSHA)
	if !strings.EqualFold(dllSHA, spec.DLLSHA256) {
		return fmt.Errorf("dll 的 SHA-256 和钉住的不一样（要 %s），没有放到 %s：先查清楚再用；换了版本就同时改 known.go 的清单和这里的 DLLSHA256", spec.DLLSHA256, target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.Rename(dll, target); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "完成：%s\n", target)
	fmt.Fprintln(stdout, "  和钉住的、known.go 登记的一致。")
	fmt.Fprintln(stdout, "  没有执行它。")
	return nil
}

const ortUsage = `用法：sumika-dev fetch ort [--yes]
  不带参数：干跑，只打印要下载什么，不联网、不写文件
  --yes：真下载（要主人明说才跑）
`

func runORT(args []string, root string, stdout, stderr io.Writer) int {
	yes := false
	for _, a := range args {
		switch a {
		case "--yes":
			yes = true
		case "-h", "--help":
			fmt.Fprint(stdout, ortUsage)
			return 0
		default:
			fmt.Fprintf(stderr, "不认识的参数：%s\n%s", a, ortUsage)
			return 2
		}
	}
	return FetchORT(context.Background(), ORTOptions{
		Root: root,
		Yes:  yes,
	}, stdout, stderr)
}
