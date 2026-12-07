// Package affected 实现受影响 Go 包挑选规则（sumika-dev affected，ADR-225、ADR-362）。
// go-verify 与 hook pre-push 共同调用 Pick()，全仓只维护这一份挑包口径。
package affected

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"sumika-native/internal/devtools/gitrun"
)

const (
	// Module 是主 Go 模块路径。
	Module = "sumika-native"
	// ArchPkg 是架构守卫测试包，只要挑到任何 Go 包就一并带上。
	ArchPkg = Module + "/internal/archcheck"
	// ExampleFile 是示例配置文件路径。
	ExampleFile = "sumika.example.yml"
)

// GoProgram 是 go 程序名，由 cmd/sumika-dev/main.go 注入（archcheck 外部程序规则）。
var GoProgram = "go"

var goRoot = runtime.GOROOT

func goProgram() string {
	if r := goRoot(); r != "" {
		name := "go"
		if runtime.GOOS == "windows" {
			name = "go.exe"
		}
		p := filepath.Join(r, "bin", name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return GoProgram
}

// ExampleReaders 是测试会读取 sumika.example.yml 的 Go 包（"" 表示根包）。
var ExampleReaders = []string{"internal/config", "internal/desktopread", "internal/app", ""}

// FileReaders 是 native/ 之外、由特定 Go 包测试按路径读取的单文件映射（连带读取，不往外带导入方）。
var FileReaders = map[string][]string{
	ExampleFile:                  ExampleReaders,
	".github/workflows/race.yml": {"internal/turn"},
}

// SharedReaders 是 testdata/shared/<目录> 到读取它的 Go 包映射。新目录未登记时触发整套。
var SharedReaders = map[string][]string{
	"backfill":      {"internal/app"},
	"turn":          {"internal/turn"},
	"qq-frames":     {"internal/channel/snowluma"},
	"qq-intake":     {"internal/channel"},
	"qq-send":       {"internal/channel"},
	"memory-recall": {"internal/memory"},
	"memory-write":  {"internal/memory"},
}

// FullPatterns 是改动后必须跑整套 Go 测试的路径规则。
var FullPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^native/go\.(mod|sum)$`),
	regexp.MustCompile(`^prompts/`),
	regexp.MustCompile(`^characters/`),
	regexp.MustCompile(`^native/internal/devtools/(affected|verify|runlow)/[^/]+\.go$`),
	regexp.MustCompile(`^native/internal/devtools/hook/prepush\.go$`),
	regexp.MustCompile(`^\.githooks/pre-push$`),
}

// IsFull 判断路径 f 是否触发整套 Go 测试（测试运行器目录内的 *_test.go 不触发整套）。
func IsFull(f string) bool {
	if strings.HasSuffix(f, "_test.go") && strings.HasPrefix(f, "native/internal/devtools/") {
		return false
	}
	for _, re := range FullPatterns {
		if re.MatchString(f) {
			return true
		}
	}
	return false
}

// ReadsGo 判断 native/ 之外的文件是否会被 Go 测试读取（整套名单或 FileReaders）。
func ReadsGo(f string) bool {
	if IsFull(f) {
		return true
	}
	_, ok := FileReaders[f]
	return ok
}

// HasGoImpact 判断改动文件清单是否可能影响任何 Go 测试（用于免去无 Go 改动时的 go list）。
func HasGoImpact(files []string) bool {
	for _, f := range files {
		if strings.HasPrefix(f, "native/") || strings.HasPrefix(f, "testdata/") || ReadsGo(f) {
			return true
		}
	}
	return false
}

// Graph 是模块内 Go 包的依赖图。
type Graph struct {
	Pkgs    []string
	Deps    map[string]map[string]bool
	Imports map[string]map[string]bool
	Bare    map[string]bool
}

// Result 是挑包结果。
type Result struct {
	Full      bool
	Pkgs      []string
	Changed   []string
	Importers []string
}

func isSource(rel string) bool {
	return !strings.HasSuffix(rel, "_test.go")
}

// Pick 按 ADR-225 / ADR-362 规则计算受影响的 Go 包列表。
func Pick(files []string, g Graph) Result {
	for _, f := range files {
		if IsFull(f) {
			return Result{Full: true}
		}
	}
	all := make(map[string]bool, len(g.Pkgs))
	for _, p := range g.Pkgs {
		all[p] = true
	}
	changed := map[string]bool{}
	edited := map[string]bool{}

	for _, f := range files {
		if strings.HasPrefix(f, "testdata/shared/") {
			parts := strings.Split(f, "/")
			dir := ""
			if len(parts) > 2 {
				dir = parts[2]
			}
			readers, ok := SharedReaders[dir]
			if !ok {
				if len(parts) > 3 {
					return Result{Full: true}
				}
				continue
			}
			for _, r := range readers {
				p := Module + "/" + r
				if all[p] {
					changed[p] = true
				}
			}
			continue
		}
		if readers, ok := FileReaders[f]; ok {
			for _, r := range readers {
				p := Module
				if r != "" {
					p = Module + "/" + r
				}
				if all[p] {
					changed[p] = true
				}
			}
			continue
		}
		if !strings.HasPrefix(f, "native/") {
			continue
		}
		rel := strings.TrimPrefix(f, "native/")
		d := path.Dir(rel)
		if d == "." {
			d = ""
		}
		for {
			p := Module
			if d != "" {
				p = Module + "/" + d
			}
			if all[p] {
				changed[p] = true
				if isSource(rel) {
					edited[p] = true
				}
				break
			}
			if d == "" {
				return Result{Full: true}
			}
			if idx := strings.LastIndexByte(d, '/'); idx >= 0 {
				d = d[:idx]
			} else {
				d = ""
			}
		}
	}

	var bareChanged []string
	for p := range changed {
		if g.Bare[p] {
			bareChanged = append(bareChanged, p)
		}
	}

	// 直接导入方（ADR-362）：只对源码改了的包求一层，排除根包；穿透没有测试文件的 bare 包。
	direct := map[string]bool{}
	seen := make(map[string]bool, len(edited))
	frontier := make([]string, 0, len(edited))
	for p := range edited {
		seen[p] = true
		frontier = append(frontier, p)
	}
	for len(frontier) > 0 {
		var next []string
		for _, p := range g.Pkgs {
			if p == Module || seen[p] {
				continue
			}
			imp := g.Imports[p]
			if imp == nil {
				continue
			}
			hit := false
			for _, e := range frontier {
				if imp[e] {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			seen[p] = true
			if g.Bare[p] {
				next = append(next, p)
			} else {
				direct[p] = true
			}
		}
		frontier = next
	}

	var out, changedOut, importers []string
	hasArch := false
	for _, p := range g.Pkgs {
		include := changed[p] || direct[p]
		if !include && len(bareChanged) > 0 {
			dep := g.Deps[p]
			for _, b := range bareChanged {
				if dep[b] {
					include = true
					break
				}
			}
		}
		if !include {
			continue
		}
		out = append(out, p)
		if p == ArchPkg {
			hasArch = true
		}
		if changed[p] {
			changedOut = append(changedOut, p)
		} else if p != ArchPkg {
			importers = append(importers, p)
		}
	}
	if len(out) > 0 && all[ArchPkg] && !hasArch {
		out = append(out, ArchPkg)
	}
	return Result{
		Full:      false,
		Pkgs:      out,
		Changed:   changedOut,
		Importers: importers,
	}
}

// DescribePick 返回给人看的挑包说明。
func DescribePick(r Result) string {
	if r.Full {
		return "整套"
	}
	if len(r.Pkgs) == 0 {
		return "没有要测的包"
	}
	hasArchInPkgs := false
	for _, p := range r.Pkgs {
		if p == ArchPkg {
			hasArchInPkgs = true
			break
		}
	}
	hasArchInChanged := false
	for _, p := range r.Changed {
		if p == ArchPkg {
			hasArchInChanged = true
			break
		}
	}
	arch := ""
	if hasArchInPkgs && !hasArchInChanged {
		arch = " + archcheck"
	}
	return fmt.Sprintf("改到的 %d 个包 + 导入方 %d 个%s", len(r.Changed), len(r.Importers), arch)
}

// NormalizePath 把 Windows 反斜杠和开头的 ./ 归一成 git diff --name-only 风格路径。
func NormalizePath(f string) string {
	s := strings.ReplaceAll(f, `\`, "/")
	for strings.HasPrefix(s, "./") {
		s = strings.TrimPrefix(s, "./")
	}
	return s
}

func inModule(d string) bool {
	return d == Module || strings.HasPrefix(d, Module+"/")
}

// ReadGraph 调用一次 go list -test 读取模块内全部包的直接导入、传递依赖与 bare 状态。
func ReadGraph(nativeDir string, env []string) (Graph, error) {
	if env == nil {
		env = gitrun.CleanEnv()
	}
	cmd := exec.Command(goProgram(), "list", "-test", "-f", `{{.ImportPath}}|{{.ForTest}}|{{len .TestGoFiles}}|{{len .XTestGoFiles}}|{{join .Deps " "}}|{{join .Imports " "}}`, "./...")
	cmd.Dir = nativeDir
	cmd.Env = env
	var so, se bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &se
	if err := cmd.Run(); err != nil {
		return Graph{}, fmt.Errorf("go list -test ./... 失败：%s", strings.TrimSpace(se.String()))
	}

	g := Graph{
		Deps:    map[string]map[string]bool{},
		Imports: map[string]map[string]bool{},
		Bare:    map[string]bool{},
	}

	for _, raw := range strings.Split(so.String(), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 6)
		if len(parts) != 6 {
			return Graph{}, fmt.Errorf("go list 输出格式异常：%q", line)
		}
		id, forTest, nTest, nXTest, ds, is := parts[0], parts[1], parts[2], parts[3], parts[4], parts[5]

		// 主包行（非 ForTest 变体、非合成 *.test 包）与 go list ./... 顺序完全一致
		if forTest == "" && !strings.HasSuffix(id, ".test") {
			g.Pkgs = append(g.Pkgs, id)
			if nTest == "0" && nXTest == "0" {
				g.Bare[id] = true
			}
		}

		name := id
		if i := strings.Index(name, " ["); i >= 0 {
			name = name[:i]
		}
		name = strings.TrimSuffix(name, ".test")
		name = strings.TrimSuffix(name, "_test")

		depSet := g.Deps[name]
		if depSet == nil {
			depSet = map[string]bool{}
			g.Deps[name] = depSet
		}
		for _, d := range strings.Fields(ds) {
			if inModule(d) {
				depSet[d] = true
			}
		}

		impSet := g.Imports[name]
		if impSet == nil {
			impSet = map[string]bool{}
			g.Imports[name] = impSet
		}
		for _, d := range strings.Fields(is) {
			if inModule(d) && strings.TrimSuffix(d, "_test") != name {
				impSet[d] = true
			}
		}
	}

	return g, nil
}

// Run 是 sumika-dev affected <文件...> 的 CLI 入口。
func Run(args []string, root string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "-h" || a == "-help" || a == "--help" {
			fmt.Fprintln(stdout, "用法：sumika-dev affected <文件…>（路径相对仓库根）")
			return 0
		}
	}
	files := make([]string, 0, len(args))
	for _, a := range args {
		files = append(files, NormalizePath(a))
	}
	g, err := ReadGraph(filepath.Join(root, "native"), nil)
	if err != nil {
		fmt.Fprintln(stderr, "错误：", err)
		return 1
	}
	r := Pick(files, g)
	switch {
	case r.Full:
		fmt.Fprintln(stdout, "整套")
	case len(r.Pkgs) == 0:
		fmt.Fprintln(stdout, "（没有要测的包）")
	default:
		for _, p := range r.Pkgs {
			fmt.Fprintln(stdout, p)
		}
		fmt.Fprintf(stdout, "—— %s，共 %d 个包\n", DescribePick(r), len(r.Pkgs))
	}
	return 0
}
