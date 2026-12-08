package archcheck

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// 桌面界面已经切换为纯 Go 托盘 + 本地回环 PWA 控制台（internal/traywin + internal/webctl）。
// 本文件守住两条棘轮：
//  1. 全仓禁止再引入 MewTypeUI / CrychicUI / mygo-m3e 等已退役组件库；
//  2. 全仓禁止再引入 mygo 桌面窗口框架（github.com/egoist/mygo 根包及窗口/传输子包）；
//     github.com/egoist/mygo/ui 仅临时放行给后端离屏链接卡片渲染（internal/linkcard 及配套素材包），待 Phase 4 彻底替换。

type uiKit struct{ name, module string }

var retiredUIKits = []uiKit{
	{"MewTypeUI", "github.com/tsugumi42/MewTypeUI"},
	{"CrychicUI", "github.com/ELY-Open-Source/CrychicUI"},
	{"mygo-m3e", "github.com/tsugumi42/mygo-m3e"},
}

const mygoModule = "github.com/egoist/mygo"

// mygoUIAllowedDirs 是 Phase 4 替换离屏卡片渲染前临时允许 import github.com/egoist/mygo/ui 的目录。
var mygoUIAllowedDirs = map[string]bool{
	"internal/linkcard":     true,
	"internal/assets/emoji": true,
	"internal/assets/icons": true,
}

func kitOf(importPath string) string {
	for _, k := range retiredUIKits {
		if importPath == k.module || strings.HasPrefix(importPath, k.module+"/") {
			return k.name
		}
	}
	return ""
}

func isMygoImport(importPath string) bool {
	return importPath == mygoModule || strings.HasPrefix(importPath, mygoModule+"/")
}

func moduleNameOf(dir string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), true
		}
	}
	return "", true
}

type importScan struct {
	byFile  map[string][]string
	goFiles int
}

func scanAllGoImports(root string) (importScan, []string) {
	scan := importScan{byFile: map[string][]string{}}
	var errs []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules" {
				return filepath.SkipDir
			}
			if mod, has := moduleNameOf(p); has && kitOf(mod) != "" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		scan.goFiles++
		f, perr := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if perr != nil {
			errs = append(errs, "解析 "+rel+" 失败："+perr.Error())
			return nil
		}
		for _, imp := range f.Imports {
			u, uerr := strconv.Unquote(imp.Path.Value)
			if uerr != nil {
				errs = append(errs, rel+" import 语法不对："+uerr.Error())
				continue
			}
			scan.byFile[rel] = append(scan.byFile[rel], u)
		}
		return nil
	})
	if err != nil {
		errs = append(errs, "遍历目录失败："+err.Error())
	}
	return scan, errs
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const minGoFiles = 400

func TestNoLegacyUIKitsAndMygoDesktop(t *testing.T) {
	root := moduleRoot(t)
	scan, errs := scanAllGoImports(root)
	for _, e := range errs {
		t.Error(e)
	}
	if scan.goFiles < minGoFiles {
		t.Fatalf("只扫到 %d 个 .go 文件（预期 >= %d）：扫描器或根目录异常", scan.goFiles, minGoFiles)
	}
	files := make([]string, 0, len(scan.byFile))
	for f := range scan.byFile {
		files = append(files, f)
	}
	sort.Strings(files)

	for _, f := range files {
		dir := path.Dir(f)
		for _, imp := range scan.byFile[f] {
			if k := kitOf(imp); k != "" {
				t.Errorf("%s import 了已退役组件库 %s（%s）", f, k, imp)
			}
			if isMygoImport(imp) {
				if imp == mygoModule+"/ui" && mygoUIAllowedDirs[dir] {
					continue
				}
				t.Errorf("%s import 了 %s：mygo 桌面界面已移除，仅 Phase 4 前的离屏卡片渲染包（internal/linkcard、internal/assets/emoji、internal/assets/icons）临时允许 import mygo/ui", f, imp)
			}
		}
	}
}
