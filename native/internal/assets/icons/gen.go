//go:build ignore

// 生成 MingCute 全套图标的 Go 源（icons_gen.go）。
// 来源是作者官方 npm 包 mingcute_icon（Apache-2.0）：在内存里按 tar+gzip 格式读出 svg/ 下的文件解析，
// 不解压到磁盘、不执行包里的任何东西；下载后用 registry 给的 sha1 核对。
//
// 用法（在 native/internal/assets/icons/ 或经 go generate ./internal/assets/icons）：
//
//	go run gen.go                    取最新版（registry 的 latest 标签）
//	go run gen.go --version 2.9.72   指定版本
//	go run gen.go --tgz 文件.tgz     用已经下好的 tgz（不联网；sha1 仍对 registry，联不上就只提示）
//	go run gen.go --cache 目录       下载缓存目录（默认仓库根 data/dev/mingcute-cache）
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const registryBase = "https://registry.npmjs.org/mingcute_icon"

type registryResp struct {
	Version string `json:"version"`
	Dist    struct {
		Shasum  string `json:"shasum"`
		Tarball string `json:"tarball"`
	} `json:"dist"`
}

type tgzMeta struct {
	version  string
	sha1Hex  string
	verified bool
}

var httpClient = &http.Client{Timeout: 60 * time.Second}

func fetchRegistryMeta(version string) (*registryResp, error) {
	resp, err := httpClient.Get(registryBase + "/" + version)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m registryResp
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func readTgz(data []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		name := strings.ReplaceAll(hdr.Name, `\`, "/")
		if strings.HasPrefix(name, "/") {
			continue
		}
		bad := false
		for _, seg := range strings.Split(name, "/") {
			if seg == ".." {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		files[name] = body
	}
	return files, nil
}

func loadTgz(localPath, version, cacheDir string) ([]byte, tgzMeta, error) {
	if localPath != "" {
		data, err := os.ReadFile(localPath)
		if err != nil {
			return nil, tgzMeta{}, err
		}
		sum := sha1Hex(data)
		files, err := readTgz(data)
		if err != nil {
			return nil, tgzMeta{}, err
		}
		var pkg struct {
			Version string `json:"version"`
		}
		_ = json.Unmarshal(files["package/package.json"], &pkg)
		verified := false
		if m, err := fetchRegistryMeta(pkg.Version); err == nil && m != nil {
			if m.Dist.Shasum != sum {
				return nil, tgzMeta{}, fmt.Errorf("sha1 对不上：文件 %s，registry %s", sum, m.Dist.Shasum)
			}
			verified = true
		} else {
			fmt.Fprintln(os.Stderr, "联不上 registry，没法核对 sha1")
		}
		return data, tgzMeta{version: pkg.Version, sha1Hex: sum, verified: verified}, nil
	}

	if version == "" {
		version = "latest"
	}
	m, err := fetchRegistryMeta(version)
	if err != nil || m == nil {
		return nil, tgzMeta{}, fmt.Errorf("registry 查不到 mingcute_icon@%s：%v", version, err)
	}
	if cacheDir == "" {
		cacheDir = filepath.Join("..", "..", "..", "..", "data", "dev", "mingcute-cache")
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, tgzMeta{}, err
	}
	file := filepath.Join(cacheDir, fmt.Sprintf("mingcute_icon-%s.tgz", m.Version))
	var data []byte
	if b, err := os.ReadFile(file); err == nil {
		data = b
	} else {
		resp, err := httpClient.Get(m.Dist.Tarball)
		if err != nil {
			return nil, tgzMeta{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, tgzMeta{}, fmt.Errorf("下载失败：%d %s", resp.StatusCode, m.Dist.Tarball)
		}
		data, err = io.ReadAll(resp.Body)
		if err != nil {
			return nil, tgzMeta{}, err
		}
	}
	sum := sha1Hex(data)
	if sum != m.Dist.Shasum {
		return nil, tgzMeta{}, fmt.Errorf("sha1 对不上：下载得到 %s，registry %s", sum, m.Dist.Shasum)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return nil, tgzMeta{}, err
	}
	return data, tgzMeta{version: m.Version, sha1Hex: sum, verified: true}, nil
}

var (
	forbiddenTagRe = regexp.MustCompile(`<(defs|image|pattern|use|linearGradient|radialGradient|clipPath|mask|filter|script|style|text)\b`)
	groupRe        = regexp.MustCompile(`(?s)<g\b([^>]*)>(.*?)</g>`)
	fillNoneRe     = regexp.MustCompile(`\sfill="none"`)
	fillRuleRe     = regexp.MustCompile(`fill-rule="(evenodd|nonzero)"`)
	pathTagRe      = regexp.MustCompile(`<path\b([^>]*?)/>`)
	pathDRe        = regexp.MustCompile(`\sd="([^"]*)"`)
	pathFillRe     = regexp.MustCompile(`\sfill="([^"]*)"`)
	pathOpacityRe  = regexp.MustCompile(`\sopacity="([0-9.]+)"`)
	pathDataRe     = regexp.MustCompile(`^[MmLlHhVvCcSsQqTtAaZz0-9eE\s,.+-]+$`)
	svgNameRe      = regexp.MustCompile(`^package/svg/[a-z_]+/(.+)_(line|fill)\.svg$`)
)

func extractBody(svg string) (string, bool) {
	if forbiddenTagRe.MatchString(svg) {
		return "", false
	}
	g := groupRe.FindStringSubmatch(svg)
	if g == nil || !fillNoneRe.MatchString(g[1]) {
		return "", false
	}
	gRule := ""
	if m := fillRuleRe.FindStringSubmatch(g[1]); m != nil {
		gRule = m[1]
	}
	var out []string
	for _, m := range pathTagRe.FindAllStringSubmatch(g[2], -1) {
		attrs := m[1]
		dm := pathDRe.FindStringSubmatch(attrs)
		if dm == nil || !pathDataRe.MatchString(dm[1]) {
			return "", false
		}
		if !pathFillRe.MatchString(attrs) {
			continue
		}
		rule := gRule
		if rm := fillRuleRe.FindStringSubmatch(attrs); rm != nil {
			rule = rm[1]
		}
		var sb strings.Builder
		sb.WriteString(`<path fill="currentColor"`)
		if rule == "evenodd" {
			sb.WriteString(` fill-rule="evenodd"`)
		}
		if om := pathOpacityRe.FindStringSubmatch(attrs); om != nil {
			sb.WriteString(` opacity="`)
			sb.WriteString(om[1])
			sb.WriteByte('"')
		}
		sb.WriteString(` d="`)
		sb.WriteString(dm[1])
		sb.WriteString(`"/>`)
		out = append(out, sb.String())
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, ""), true
}

func main() {
	version := flag.String("version", "latest", "mingcute_icon 版本号")
	tgzPath := flag.String("tgz", "", "本地 .tgz 文件路径")
	cacheDir := flag.String("cache", "", "下载缓存目录")
	flag.Parse()

	data, meta, err := loadTgz(*tgzPath, *version, *cacheDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
	files, err := readTgz(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
	license, ok := files["package/LICENSE"]
	if !ok {
		fmt.Fprintln(os.Stderr, "错误：包里没有 LICENSE")
		os.Exit(1)
	}

	type pair struct{ line, fill string }
	icons := map[string]*pair{}
	var skipped []string
	for p, b := range files {
		m := svgNameRe.FindStringSubmatch(p)
		if m == nil {
			continue
		}
		name, style := m[1], m[2]
		body, ok := extractBody(string(b))
		if !ok {
			skipped = append(skipped, name+"_"+style)
			continue
		}
		if strings.Contains(body, "`") {
			fmt.Fprintf(os.Stderr, "错误：%s 路径里有反引号\n", p)
			os.Exit(1)
		}
		e := icons[name]
		if e == nil {
			e = &pair{}
			icons[name] = e
		}
		if style == "line" {
			if e.line != "" {
				fmt.Fprintf(os.Stderr, "错误：%s_line 在包里出现了两次\n", name)
				os.Exit(1)
			}
			e.line = body
		} else {
			if e.fill != "" {
				fmt.Fprintf(os.Stderr, "错误：%s_fill 在包里出现了两次\n", name)
				os.Exit(1)
			}
			e.fill = body
		}
	}

	names := make([]string, 0, len(icons))
	for n := range icons {
		names = append(names, n)
	}
	sort.Strings(names)
	sort.Strings(skipped)

	var buf bytes.Buffer
	buf.WriteString("// Code generated by go generate (native/internal/assets/icons/gen.go); DO NOT EDIT.\n")
	fmt.Fprintf(&buf, "// 来源：npm 包 mingcute_icon@%s（MingCute Icon，Apache-2.0，https://github.com/Richard9394/MingCute，https://mingcute.com），许可证原文在同目录 LICENSE-MingCute。\n", meta.version)
	verMark := "（没核对）"
	if meta.verified {
		verMark = "（已和 registry 核对）"
	}
	fmt.Fprintf(&buf, "// 压缩包 sha1 %s%s。共 %d 个图标，每个 line 线性、fill 实心两种，24×24，颜色 currentColor。\n", meta.sha1Hex, verMark, len(names))
	if len(skipped) > 0 {
		fmt.Fprintf(&buf, "// 没收的（含 mygo 画不了的内嵌位图等）：%s。\n", strings.Join(skipped, "、"))
	}
	buf.WriteString("\npackage icons\n\n")
	fmt.Fprintf(&buf, "const sourceVersion = %q\n\n", meta.version)
	buf.WriteString("// table 按名字排序，查找用二分。line、fill 是 <svg> 里面的路径；某种样式不存在时为空串。\n")
	buf.WriteString("var table = [...]entry{\n")
	for _, n := range names {
		e := icons[n]
		fmt.Fprintf(&buf, "\t{%q, `%s`, `%s`},\n", n, e.line, e.fill)
	}
	buf.WriteString("}\n")

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		fmt.Fprintln(os.Stderr, "gofmt 失败：", err)
		os.Exit(1)
	}
	if err := os.WriteFile("icons_gen.go", formatted, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "写 icons_gen.go 失败：", err)
		os.Exit(1)
	}
	if err := os.WriteFile("LICENSE-MingCute", license, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "写 LICENSE-MingCute 失败：", err)
		os.Exit(1)
	}
	fmt.Printf("mingcute_icon@%s：%d 个图标，跳过 %d 个\n", meta.version, len(names), len(skipped))
}
