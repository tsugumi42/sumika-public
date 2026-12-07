package fetch

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFetchToolsWindowsAndLinux(t *testing.T) {
	rgZip := makeZip(t, []zipEntry{
		{name: "ripgrep-15.2.0-x86_64-pc-windows-msvc/rg.exe", body: []byte("fake-rg-win"), mode: 0o755},
	})
	fdZip := makeZip(t, []zipEntry{
		{name: "fd-v10.5.0-x86_64-pc-windows-msvc/fd.exe", body: []byte("fake-fd-win"), mode: 0o755},
	})
	rgTgz := makeTarGz(t, []tarEntry{
		{name: "ripgrep-15.2.0-x86_64-unknown-linux-musl/rg", body: []byte("fake-rg-linux"), mode: 0o755},
	})
	fdTgz := makeTarGz(t, []tarEntry{
		{name: "fd-v10.5.0-x86_64-unknown-linux-musl/fd", body: []byte("fake-fd-linux"), mode: 0o755},
	})

	payloads := map[string][]byte{
		"/BurntSushi/ripgrep/releases/download/15.2.0/ripgrep-15.2.0-x86_64-pc-windows-msvc.zip":       rgZip,
		"/sharkdp/fd/releases/download/v10.5.0/fd-v10.5.0-x86_64-pc-windows-msvc.zip":                  fdZip,
		"/BurntSushi/ripgrep/releases/download/15.2.0/ripgrep-15.2.0-x86_64-unknown-linux-musl.tar.gz": rgTgz,
		"/sharkdp/fd/releases/download/v10.5.0/fd-v10.5.0-x86_64-unknown-linux-musl.tar.gz":            fdTgz,
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, ok := payloads[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	tools := []ToolSpec{
		{
			Bin: "rg", Repo: "BurntSushi/ripgrep", TagPrefix: "", Version: "15.2.0",
			Asset: PinnedTools[0].Asset,
			SHA256: map[string]string{
				"x86_64-pc-windows-msvc":    sha256Bytes(rgZip),
				"x86_64-unknown-linux-musl": sha256Bytes(rgTgz),
			},
		},
		{
			Bin: "fd", Repo: "sharkdp/fd", TagPrefix: "v", Version: "10.5.0",
			Asset: PinnedTools[1].Asset,
			SHA256: map[string]string{
				"x86_64-pc-windows-msvc":    sha256Bytes(fdZip),
				"x86_64-unknown-linux-musl": sha256Bytes(fdTgz),
			},
		},
	}

	// Windows zip：首次下载安装，二次运行命中跳过不发请求
	winRoot := t.TempDir()
	var out, errb bytes.Buffer
	code := FetchTools(context.Background(), ToolsOptions{
		Root:         winRoot,
		GOOS:         "windows",
		GOARCH:       "amd64",
		CI:           true,
		BaseURL:      srv.URL,
		Client:       srv.Client(),
		Tools:        tools,
		CheckVersion: func(exe string) string { return filepath.Base(exe) + " 1.0" },
	}, &out, &errb)
	if code != 0 || errb.Len() != 0 {
		t.Fatalf("Windows 安装应成功：code=%d stdout=%q stderr=%q", code, out.String(), errb.String())
	}
	if b, err := os.ReadFile(filepath.Join(winRoot, "vendor", "bin", "rg.exe")); err != nil || string(b) != "fake-rg-win" {
		t.Fatalf("rg.exe 不对：%q err=%v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(winRoot, "vendor", "bin", "fd.exe")); err != nil || string(b) != "fake-fd-win" {
		t.Fatalf("fd.exe 不对：%q err=%v", string(b), err)
	}
	if hits.Load() != 2 {
		t.Fatalf("首次应请求 2 次，实际 %d", hits.Load())
	}

	// 二次运行应全部跳过
	out.Reset()
	code = FetchTools(context.Background(), ToolsOptions{
		Root:         winRoot,
		GOOS:         "windows",
		GOARCH:       "amd64",
		CI:           true,
		BaseURL:      srv.URL,
		Client:       srv.Client(),
		Tools:        tools,
		CheckVersion: func(string) string { return "" },
	}, &out, &errb)
	if code != 0 || hits.Load() != 2 || !strings.Contains(out.String(), "已存在，跳过") {
		t.Fatalf("二次运行应跳过：code=%d hits=%d out=%q", code, hits.Load(), out.String())
	}

	// Linux tar.gz
	linRoot := t.TempDir()
	out.Reset()
	errb.Reset()
	code = FetchTools(context.Background(), ToolsOptions{
		Root:         linRoot,
		GOOS:         "linux",
		GOARCH:       "amd64",
		CI:           true,
		BaseURL:      srv.URL,
		Client:       srv.Client(),
		Tools:        tools,
		CheckVersion: func(exe string) string { return filepath.Base(exe) + " ok" },
	}, &out, &errb)
	if code != 0 || errb.Len() != 0 {
		t.Fatalf("Linux 安装应成功：code=%d stdout=%q stderr=%q", code, out.String(), errb.String())
	}
	if b, err := os.ReadFile(filepath.Join(linRoot, "vendor", "bin", "rg")); err != nil || string(b) != "fake-rg-linux" {
		t.Fatalf("linux rg 不对：%q err=%v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(linRoot, "vendor", "bin", "fd")); err != nil || string(b) != "fake-fd-linux" {
		t.Fatalf("linux fd 不对：%q err=%v", string(b), err)
	}
}

func TestFetchToolsSHA256MismatchAndCIMode(t *testing.T) {
	goodFd := makeZip(t, []zipEntry{{name: "fd-v10.5.0/fd.exe", body: []byte("ok-fd")}})
	badRg := makeZip(t, []zipEntry{{name: "rg-15.2.0/rg.exe", body: []byte("tampered")}})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "ripgrep") {
			_, _ = w.Write(badRg)
			return
		}
		_, _ = w.Write(goodFd)
	}))
	defer srv.Close()

	tools := []ToolSpec{
		{
			Bin: "rg", Repo: "BurntSushi/ripgrep", Version: "15.2.0",
			Asset:  PinnedTools[0].Asset,
			SHA256: map[string]string{"x86_64-pc-windows-msvc": strings.Repeat("0", 64)},
		},
		{
			Bin: "fd", Repo: "sharkdp/fd", TagPrefix: "v", Version: "10.5.0",
			Asset:  PinnedTools[1].Asset,
			SHA256: map[string]string{"x86_64-pc-windows-msvc": sha256Bytes(goodFd)},
		},
	}

	// 非 CI：rg 摘要错只警告、不装 rg，但继续装完 fd，退出码 0
	nonCIRoot := t.TempDir()
	var out, errb bytes.Buffer
	code := FetchTools(context.Background(), ToolsOptions{
		Root: nonCIRoot, GOOS: "windows", GOARCH: "amd64", CI: false,
		BaseURL: srv.URL, Client: srv.Client(), Tools: tools,
		CheckVersion: func(string) string { return "" },
	}, &out, &errb)
	if code != 0 {
		t.Fatalf("非 CI 应退出码 0，实际 %d", code)
	}
	if !strings.Contains(errb.String(), "摘要对不上") {
		t.Fatalf("应报告摘要不匹配，实际 stderr=%q", errb.String())
	}
	if _, err := os.Stat(filepath.Join(nonCIRoot, "vendor", "bin", "rg.exe")); err == nil {
		t.Fatal("摘要错的 rg 不得落盘")
	}
	if _, err := os.Stat(filepath.Join(nonCIRoot, "vendor", "bin", "fd.exe")); err != nil {
		t.Fatalf("rg 失败后仍应装完 fd：%v", err)
	}

	// CI=true：同样装完 fd，但退出码 1
	ciRoot := t.TempDir()
	out.Reset()
	errb.Reset()
	code = FetchTools(context.Background(), ToolsOptions{
		Root: ciRoot, GOOS: "windows", GOARCH: "amd64", CI: true,
		BaseURL: srv.URL, Client: srv.Client(), Tools: tools,
		CheckVersion: func(string) string { return "" },
	}, &out, &errb)
	if code != 1 {
		t.Fatalf("CI=true 下有工具失败应退出码 1，实际 %d", code)
	}
	if _, err := os.Stat(filepath.Join(ciRoot, "vendor", "bin", "fd.exe")); err != nil {
		t.Fatalf("CI 模式下仍应装完其余工具：%v", err)
	}
}

func TestFetchToolsRejectsUnpinnedPlatformAndSlipArchive(t *testing.T) {
	slipZip := makeZip(t, []zipEntry{{name: "../../escape.exe", body: []byte("bad")}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(slipZip)
	}))
	defer srv.Close()

	// 未钉住平台
	var out, errb bytes.Buffer
	code := FetchTools(context.Background(), ToolsOptions{
		Root: t.TempDir(), GOOS: "darwin", GOARCH: "arm64", CI: true,
		BaseURL: srv.URL, Client: srv.Client(),
	}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "没有钉住的摘要") {
		t.Fatalf("未钉住平台应报错退 1：code=%d stderr=%q", code, errb.String())
	}

	// ZipSlip 即使 SHA-256 对上也拦截
	root := t.TempDir()
	out.Reset()
	errb.Reset()
	code = FetchTools(context.Background(), ToolsOptions{
		Root: root, GOOS: "windows", GOARCH: "amd64", CI: true,
		BaseURL: srv.URL, Client: srv.Client(),
		Tools: []ToolSpec{{
			Bin: "rg", Repo: "BurntSushi/ripgrep", Version: "15.2.0",
			Asset:  PinnedTools[0].Asset,
			SHA256: map[string]string{"x86_64-pc-windows-msvc": sha256Bytes(slipZip)},
		}},
	}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "不安全的路径") {
		t.Fatalf("ZipSlip 压缩包应被拦截退 1：code=%d stderr=%q", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(root, "escape.exe")); err == nil {
		t.Fatal("逃逸文件不应存在")
	}
}

func makeTwemojiArchive(t *testing.T, count int, includeThumbsUp, includeLicense, badSVG bool) []byte {
	t.Helper()
	entries := make([]tarEntry, 0, count+3)
	if includeThumbsUp && count > 0 {
		entries = append(entries, tarEntry{
			name: "twemoji-17.0.3/assets/svg/1f44d.svg",
			body: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		})
		count--
	}
	for i := 0; i < count; i++ {
		body := []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
		if badSVG && i == 0 {
			body = []byte("not an svg at all")
		}
		entries = append(entries, tarEntry{
			name: fmt.Sprintf("twemoji-17.0.3/assets/svg/%x.svg", 0x20000+i),
			body: body,
		})
	}
	// 非码位文件名应被白名单忽略
	entries = append(entries, tarEntry{
		name: "twemoji-17.0.3/assets/svg/NOT_HEX.svg",
		body: []byte(`<svg></svg>`),
	})
	if includeLicense {
		entries = append(entries, tarEntry{
			name: "twemoji-17.0.3/LICENSE-GRAPHICS",
			body: []byte("CC-BY 4.0"),
		})
	}
	return makeTarGz(t, entries)
}

func TestFetchTwemojiDryRunValidationAndAtomicSwap(t *testing.T) {
	if twemojiMinFiles != 3000 {
		t.Fatalf("默认 twemojiMinFiles 必须为 3000，实际 %d", twemojiMinFiles)
	}
	var apiHits, dlHits atomic.Int32
	const testMin = 5
	goodArchive := makeTwemojiArchive(t, testMin, true, true, false)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases/latest") {
			apiHits.Add(1)
			_, _ = w.Write([]byte(`{"tag_name":"v17.0.3"}`))
			return
		}
		dlHits.Add(1)
		_, _ = w.Write(goodArchive)
	}))
	defer srv.Close()

	// 1. 干跑（指定 --version）：完全不发 HTTP 请求、不建目录
	root := t.TempDir()
	outDir := filepath.Join(root, "native", "twemoji")
	var out, errb bytes.Buffer
	code := FetchTwemoji(context.Background(), TwemojiOptions{
		Root: root, Yes: false, Version: "v17.0.3", OutDir: outDir,
		APIBaseURL: srv.URL, DownloadBaseURL: srv.URL, Client: srv.Client(), MinFiles: testMin,
	}, &out, &errb)
	if code != 0 || apiHits.Load() != 0 || dlHits.Load() != 0 {
		t.Fatalf("指定 --version 干跑不应联网：code=%d api=%d dl=%d out=%q err=%q", code, apiHits.Load(), dlHits.Load(), out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "干跑，没下载也没写") {
		t.Fatalf("干跑输出缺少提示：%q", out.String())
	}
	if _, err := os.Stat(outDir); err == nil {
		t.Fatal("干跑不得创建输出目录")
	}

	// 2. 干跑（不指定 --version）：只查 API，不下载压缩包
	out.Reset()
	code = FetchTwemoji(context.Background(), TwemojiOptions{
		Root: root, Yes: false, OutDir: outDir,
		APIBaseURL: srv.URL, DownloadBaseURL: srv.URL, Client: srv.Client(), MinFiles: testMin,
	}, &out, &errb)
	if code != 0 || apiHits.Load() != 1 || dlHits.Load() != 0 {
		t.Fatalf("自动查版本干跑应只请求 API 一次不下载：code=%d api=%d dl=%d", code, apiHits.Load(), dlHits.Load())
	}

	// 3. --tgz 不带 --version 必须拒绝
	errb.Reset()
	code = FetchTwemoji(context.Background(), TwemojiOptions{
		Root: root, Yes: true, TgzPath: "a.tgz", OutDir: outDir,
	}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "--version") {
		t.Fatalf("--tgz 缺 --version 应失败：code=%d err=%q", code, errb.String())
	}

	// 4. 先放一个旧目录，测试各种校验失败（含默认 3000 阈值）都不会破坏旧目录
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "VERSION"), []byte("v16.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "keep.txt"), []byte("old-intact"), 0o644); err != nil {
		t.Fatal(err)
	}

	failCases := []struct {
		name    string
		archive []byte
		min     int
		wantErr string
	}{
		{"默认阈值3000拦住少文件", makeTwemojiArchive(t, 10, true, true, false), 0, "至少 3000"},
		{"数量不足", makeTwemojiArchive(t, testMin-1, true, true, false), testMin, "至少 5"},
		{"缺1f44d", makeTwemojiArchive(t, testMin, false, true, false), testMin, "1f44d.svg"},
		{"缺LICENSE", makeTwemojiArchive(t, testMin, true, false, false), testMin, "LICENSE-GRAPHICS"},
		{"假SVG内容", makeTwemojiArchive(t, testMin, true, true, true), testMin, "不像 SVG"},
	}
	for _, tc := range failCases {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			err := InstallTwemojiFromBytes(tc.archive, "v17.0.3", outDir, tc.min, &b)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("期望报错含 %q，实际：%v", tc.wantErr, err)
			}
			// 旧目录必须完好无损
			if got, rerr := os.ReadFile(filepath.Join(outDir, "keep.txt")); rerr != nil || string(got) != "old-intact" {
				t.Fatalf("校验失败动了旧目录：%q err=%v", string(got), rerr)
			}
		})
	}

	// 5. 真下载 + 原子替换（验证旧目录被完整替换、非白名单文件被跳过、.new/.old 已清理）
	out.Reset()
	errb.Reset()
	code = FetchTwemoji(context.Background(), TwemojiOptions{
		Root: root, Yes: true, Version: "v17.0.3", OutDir: outDir,
		APIBaseURL: srv.URL, DownloadBaseURL: srv.URL, Client: srv.Client(), MinFiles: testMin,
	}, &out, &errb)
	if code != 0 || dlHits.Load() != 1 {
		t.Fatalf("真安装应成功：code=%d dl=%d out=%q err=%q", code, dlHits.Load(), out.String(), errb.String())
	}
	if got, err := os.ReadFile(filepath.Join(outDir, "VERSION")); err != nil || strings.TrimSpace(string(got)) != "v17.0.3" {
		t.Fatalf("VERSION 不对：%q err=%v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "1f44d.svg")); err != nil {
		t.Fatalf("缺少 1f44d.svg：%v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "LICENSE-GRAPHICS")); err != nil {
		t.Fatalf("缺少 LICENSE-GRAPHICS：%v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "NOT_HEX.svg")); err == nil {
		t.Fatal("非码位白名单文件不应被写入")
	}
	if _, err := os.Stat(filepath.Join(outDir, "keep.txt")); err == nil {
		t.Fatal("旧目录文件应被原子替换掉")
	}
	if _, err := os.Stat(outDir + ".new"); err == nil {
		t.Fatal(".new 临时目录应已清理")
	}
	if _, err := os.Stat(outDir + ".old"); err == nil {
		t.Fatal(".old 备份目录应已清理")
	}

	// 6. --tgz 本地文件模式安装
	tgzPath := filepath.Join(root, "local.tgz")
	if err := os.WriteFile(tgzPath, goodArchive, 0o644); err != nil {
		t.Fatal(err)
	}
	localOut := filepath.Join(root, "twemoji-local")
	out.Reset()
	errb.Reset()
	code = FetchTwemoji(context.Background(), TwemojiOptions{
		Root: root, Yes: true, Version: "v17.0.3", TgzPath: tgzPath, OutDir: localOut, MinFiles: testMin,
	}, &out, &errb)
	if code != 0 || dlHits.Load() != 1 {
		t.Fatalf("--tgz 安装应成功且不联网：code=%d dl=%d err=%q", code, dlHits.Load(), errb.String())
	}
	if _, err := os.Stat(filepath.Join(localOut, "1f44d.svg")); err != nil {
		t.Fatalf("--tgz 安装缺少 1f44d.svg：%v", err)
	}
}

func TestFetchAssetsDownloadSkipAndFailure(t *testing.T) {
	fontBody := []byte("fake-wenyuan-ttf-bytes")
	twemojiBody := makeTwemojiArchive(t, 10, true, true, false)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/font.ttf":
			_, _ = w.Write(fontBody)
		case "/twemoji.tar.gz":
			_, _ = w.Write(twemojiBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	opt := AssetsOptions{
		Root:            root,
		FontURL:         srv.URL + "/font.ttf",
		FontSHA256:      sha256Bytes(fontBody),
		TwemojiVersion:  "v17.0.3",
		TwemojiURL:      srv.URL + "/twemoji.tar.gz",
		TwemojiSHA256:   sha256Bytes(twemojiBody),
		TwemojiMinFiles: 10,
		Client:          srv.Client(),
	}

	// 首次下载安装
	var out, errb bytes.Buffer
	code := FetchAssets(context.Background(), opt, &out, &errb)
	if code != 0 || errb.Len() != 0 {
		t.Fatalf("首次 fetch assets 应成功：code=%d out=%q err=%q", code, out.String(), errb.String())
	}
	if hits.Load() != 2 {
		t.Fatalf("首次应下载 2 次，实际 %d", hits.Load())
	}

	// 二次运行跳过且不再请求网络
	out.Reset()
	code = FetchAssets(context.Background(), opt, &out, &errb)
	if code != 0 || hits.Load() != 2 {
		t.Fatalf("二次应跳过不请求网络：code=%d hits=%d out=%q", code, hits.Load(), out.String())
	}
	if !strings.Contains(out.String(), "文渊圆体：已在、摘要对得上，跳过") || !strings.Contains(out.String(), "Twemoji：已在 v17.0.3，跳过") {
		t.Fatalf("跳过输出不对：%q", out.String())
	}

	// 字体摘要不匹配：报 ::error:: 且不留文件，同时仍跑完 Twemoji，退出码 1
	badRoot := t.TempDir()
	badOpt := opt
	badOpt.Root = badRoot
	badOpt.FontSHA256 = strings.Repeat("a", 64)
	out.Reset()
	errb.Reset()
	code = FetchAssets(context.Background(), badOpt, &out, &errb)
	if code != 1 {
		t.Fatalf("字体摘要错应退 1，实际 %d", code)
	}
	if !strings.Contains(errb.String(), "::error::文渊圆体：") || !strings.Contains(errb.String(), "摘要对不上") {
		t.Fatalf("stderr 应含 ::error:: 注解和摘要报错：%q", errb.String())
	}
	if _, err := os.Stat(filepath.Join(badRoot, "native", "fonts", "WenYuanRoundedSCVF.ttf")); err == nil {
		t.Fatal("摘要不对的字体不应落盘")
	}
	if _, err := os.Stat(filepath.Join(badRoot, "native", "twemoji", "1f44d.svg")); err != nil {
		t.Fatalf("字体失败时仍应完成 Twemoji 安装：%v", err)
	}
}

func TestFetchORTDryRunDoubleSHAAndKnownSync(t *testing.T) {
	// 1. 与 native/internal/localmodels/ort/known.go 防漂移核对
	knownBytes, err := os.ReadFile(filepath.Join("..", "..", "localmodels", "ort", "known.go"))
	if err != nil {
		t.Fatalf("读取 known.go 失败：%v", err)
	}
	knownText := string(knownBytes)
	for _, want := range []string{PinnedORT.Version, PinnedORT.DLLSHA256, PinnedORT.ZipSHA256} {
		if !strings.Contains(knownText, want) {
			t.Errorf("PinnedORT 的 %q 未出现在 internal/localmodels/ort/known.go 中，两处必须保持一致", want)
		}
	}

	// 2. 默认干跑：不联网、不建 vendor/ort，退出码 0
	var hits atomic.Int32
	dllBytes := []byte("fake-onnxruntime-dll-payload")
	goodZip := makeZip(t, []zipEntry{
		{name: "onnxruntime-win-x64-1.24.4/lib/onnxruntime.dll", body: dllBytes},
	})
	badDLLZip := makeZip(t, []zipEntry{
		{name: "onnxruntime-win-x64-1.24.4/lib/onnxruntime.dll", body: []byte("wrong-dll-bytes")},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/good.zip":
			_, _ = w.Write(goodZip)
		case "/baddll.zip":
			_, _ = w.Write(badDLLZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	spec := ORTSpec{
		Version:   "1.24.4",
		GOOS:      "windows",
		GOARCH:    "amd64",
		Asset:     "onnxruntime-win-x64-1.24.4.zip",
		URL:       srv.URL + "/good.zip",
		ZipSHA256: sha256Bytes(goodZip),
		DLLSHA256: sha256Bytes(dllBytes),
		SizeHint:  "约 1 KB",
	}

	dryRoot := t.TempDir()
	var out, errb bytes.Buffer
	code := FetchORT(context.Background(), ORTOptions{
		Root: dryRoot, Yes: false, GOOS: "windows", GOARCH: "amd64", Spec: &spec, Client: srv.Client(),
	}, &out, &errb)
	if code != 0 || hits.Load() != 0 {
		t.Fatalf("干跑应退 0 且不联网：code=%d hits=%d", code, hits.Load())
	}
	if !strings.Contains(out.String(), spec.URL) || !strings.Contains(out.String(), spec.ZipSHA256) || !strings.Contains(out.String(), "干跑：没有联网，没有写任何文件") {
		t.Fatalf("干跑输出缺少关键信息：%q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dryRoot, "vendor", "ort")); err == nil {
		t.Fatal("干跑不得创建 vendor/ort")
	}

	// 3. 未知参数退出码 2
	out.Reset()
	errb.Reset()
	if c := runORT([]string{"--download"}, dryRoot, &out, &errb); c != 2 {
		t.Fatalf("未知参数应退出码 2，实际 %d", c)
	}

	// 4. --yes 正常下载 + 双重 SHA-256 校验通过；二次运行已存在且匹配跳过不联网
	okRoot := t.TempDir()
	out.Reset()
	errb.Reset()
	code = FetchORT(context.Background(), ORTOptions{
		Root: okRoot, Yes: true, GOOS: "windows", GOARCH: "amd64", Spec: &spec, Client: srv.Client(),
	}, &out, &errb)
	if code != 0 || hits.Load() != 1 {
		t.Fatalf("真下载应成功：code=%d hits=%d out=%q err=%q", code, hits.Load(), out.String(), errb.String())
	}
	target := filepath.Join(okRoot, "vendor", "ort", "1.24.4", "onnxruntime.dll")
	if b, err := os.ReadFile(target); err != nil || !bytes.Equal(b, dllBytes) {
		t.Fatalf("落盘 dll 内容不对：%v", err)
	}
	out.Reset()
	code = FetchORT(context.Background(), ORTOptions{
		Root: okRoot, Yes: true, GOOS: "windows", GOARCH: "amd64", Spec: &spec, Client: srv.Client(),
	}, &out, &errb)
	if code != 0 || hits.Load() != 1 || !strings.Contains(out.String(), "已存在，不重复下载") {
		t.Fatalf("已有且匹配应跳过不联网：code=%d hits=%d out=%q", code, hits.Load(), out.String())
	}

	// 5. 已有文件但哈希不匹配：退 1，不覆盖、不联网
	if err := os.WriteFile(target, []byte("not the pinned dll"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errb.Reset()
	code = FetchORT(context.Background(), ORTOptions{
		Root: okRoot, Yes: true, GOOS: "windows", GOARCH: "amd64", Spec: &spec, Client: srv.Client(),
	}, &out, &errb)
	if code != 1 || hits.Load() != 1 || !strings.Contains(errb.String(), "和钉住的不一样") || !strings.Contains(errb.String(), "重新下载") {
		t.Fatalf("已有文件哈希错应报错退 1 不联网：code=%d hits=%d err=%q", code, hits.Load(), errb.String())
	}
	if b, _ := os.ReadFile(target); string(b) != "not the pinned dll" {
		t.Fatal("已有文件哈希错时不该覆盖原文件")
	}

	// 6. zip SHA-256 错：退 1，不写任何文件
	badZipRoot := t.TempDir()
	badZipSpec := spec
	badZipSpec.ZipSHA256 = strings.Repeat("f", 64)
	out.Reset()
	errb.Reset()
	code = FetchORT(context.Background(), ORTOptions{
		Root: badZipRoot, Yes: true, GOOS: "windows", GOARCH: "amd64", Spec: &badZipSpec, Client: srv.Client(),
	}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "压缩包的 SHA-256 对不上") {
		t.Fatalf("zip 摘要错应退 1：code=%d err=%q", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(badZipRoot, "vendor", "ort")); err == nil {
		t.Fatal("zip 摘要错不应建目录")
	}

	// 7. zip SHA-256 对但内含 dll SHA-256 错：退 1，不落盘目标文件，临时目录已清理
	badDLLRoot := t.TempDir()
	badDLLSpec := spec
	badDLLSpec.URL = srv.URL + "/baddll.zip"
	badDLLSpec.ZipSHA256 = sha256Bytes(badDLLZip)
	out.Reset()
	errb.Reset()
	code = FetchORT(context.Background(), ORTOptions{
		Root: badDLLRoot, Yes: true, GOOS: "windows", GOARCH: "amd64", Spec: &badDLLSpec, Client: srv.Client(),
	}, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "dll 的 SHA-256 和钉住的不一样") {
		t.Fatalf("dll 摘要错应退 1：code=%d err=%q", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(badDLLRoot, "vendor", "ort", "1.24.4", "onnxruntime.dll")); err == nil {
		t.Fatal("dll 摘要错不应放到目标位置")
	}
	if _, err := os.Stat(filepath.Join(badDLLRoot, "vendor", "ort", ".tmp-1.24.4")); err == nil {
		t.Fatal("临时目录应已清理")
	}

	// 8. 平台不匹配：退 1，不联网
	beforeHits := hits.Load()
	out.Reset()
	errb.Reset()
	code = FetchORT(context.Background(), ORTOptions{
		Root: t.TempDir(), Yes: true, GOOS: "linux", GOARCH: "amd64", Spec: &spec, Client: srv.Client(),
	}, &out, &errb)
	if code != 1 || hits.Load() != beforeHits || !strings.Contains(errb.String(), "没有钉住的包") {
		t.Fatalf("非 Windows 平台应退 1 不联网：code=%d err=%q", code, errb.String())
	}
}

func TestFetchDispatch(t *testing.T) {
	var out, errb bytes.Buffer
	if c := Run(nil, t.TempDir(), &out, &errb); c != 2 || !strings.Contains(errb.String(), "tools") {
		t.Fatalf("缺目标应退 2 并列出目标：c=%d err=%q", c, errb.String())
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"--help"}, t.TempDir(), &out, &errb); c != 0 || !strings.Contains(out.String(), "twemoji") {
		t.Fatalf("help 应退 0：c=%d out=%q", c, out.String())
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"nope"}, t.TempDir(), &out, &errb); c != 2 {
		t.Fatalf("未知目标应退 2，实际 %d", c)
	}
}
