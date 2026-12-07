package affected

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"sumika-native/internal/devtools/gitrun"
)

func p(s string) string {
	if s == "根" {
		return Module
	}
	return Module + "/" + s
}

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func sampleGraph() Graph {
	pkgs := []string{
		p("internal/types"), p("internal/store"), p("internal/app"),
		p("internal/aud"), p("cmd/main"), p("internal/leaf"),
		p("internal/archcheck"), Module,
	}
	deps := map[string]map[string]bool{
		p("internal/types"):     set(),
		p("internal/store"):     set(p("internal/types"), p("internal/aud")),
		p("internal/app"):       set(p("internal/store"), p("internal/types"), p("internal/aud")),
		p("internal/aud"):       set(),
		p("cmd/main"):           set(p("internal/app"), p("internal/store"), p("internal/types"), p("internal/aud")),
		p("internal/leaf"):      set(),
		p("internal/archcheck"): set(),
		Module:                  set(p("internal/app")),
	}
	imports := map[string]map[string]bool{
		p("internal/types"):     set(),
		p("internal/store"):     set(p("internal/types"), p("internal/aud")),
		p("internal/app"):       set(p("internal/store"), p("internal/aud")),
		p("internal/aud"):       set(),
		p("cmd/main"):           set(p("internal/app")),
		p("internal/leaf"):      set(),
		p("internal/archcheck"): set(),
		Module:                  set(p("internal/app")),
	}
	return Graph{Pkgs: pkgs, Deps: deps, Imports: imports, Bare: set(p("internal/aud"))}
}

func shortNames(r Result) string {
	if r.Full {
		return "整套"
	}
	out := make([]string, 0, len(r.Pkgs))
	for _, x := range r.Pkgs {
		if x == Module {
			out = append(out, "根")
		} else {
			out = append(out, strings.TrimPrefix(x, Module+"/"))
		}
	}
	return strings.Join(out, " ")
}

func TestPickRules(t *testing.T) {
	t.Parallel()
	g := sampleGraph()

	cases := []struct {
		name  string
		files []string
		graph Graph
		want  string
	}{
		{"只改文档不测包", []string{"docs/x.md", "LESSONS.md"}, g, ""},
		{"改底层包带直接导入方和架构测试", []string{"native/internal/types/a.go"}, g, "internal/types internal/store internal/archcheck"},
		{"直接导入方只多一层不递归", []string{"native/internal/store/a.go"}, g, "internal/store internal/app internal/archcheck"},
		{"直接导入方不带根包", []string{"native/internal/app/a.go"}, g, "internal/app cmd/main internal/archcheck"},
		{"根包自己改了照旧测", []string{"native/internal/app/a.go", "native/main.go"}, g, "internal/app cmd/main 根 internal/archcheck"},
		{"只改 _test.go 不带导入方", []string{"native/internal/types/a_test.go"}, g, "internal/types internal/archcheck"},
		{"testdata 改了也带导入方", []string{"native/internal/types/testdata/x.json"}, g, "internal/types internal/store internal/archcheck"},
		{"子目录 testdata 也带导入方", []string{"native/internal/types/sub/testdata/x.json"}, g, "internal/types internal/store internal/archcheck"},
		{"测试和源码一起改带导入方", []string{"native/internal/types/a_test.go", "native/internal/types/a.go"}, g, "internal/types internal/store internal/archcheck"},
		{"没有测试文件的导入方不选", []string{"native/internal/app/a.go"}, Graph{Pkgs: g.Pkgs, Deps: g.Deps, Imports: g.Imports, Bare: set(p("internal/aud"), p("cmd/main"))}, "internal/app internal/archcheck"},
		{"穿透 bare 导入方选最近有测试的包", []string{"native/internal/types/a.go"}, Graph{Pkgs: g.Pkgs, Deps: g.Deps, Imports: g.Imports, Bare: set(p("internal/store"))}, "internal/types internal/app internal/archcheck"},
		{"连续多层 bare 穿透到 cmd/main", []string{"native/internal/types/a.go"}, Graph{Pkgs: g.Pkgs, Deps: g.Deps, Imports: g.Imports, Bare: set(p("internal/store"), p("internal/app"))}, "internal/types cmd/main internal/archcheck"},
		{"穿透尽头只有根包则不带根包", []string{"native/internal/store/a.go"}, Graph{Pkgs: g.Pkgs, Deps: g.Deps, Imports: g.Imports, Bare: set(p("internal/app"), p("cmd/main"))}, "internal/store internal/archcheck"},
		{"改了几个包测那几个", []string{"native/internal/leaf/a_test.go", "native/cmd/main/main.go"}, g, "cmd/main internal/leaf internal/archcheck"},
		{"bare 包改动带全部传递导入方含根包", []string{"native/internal/aud/aud.go"}, g, "internal/store internal/app internal/aud cmd/main internal/archcheck"},
		{"嵌入文件和 testdata 归属所属包", []string{"native/internal/store/migrations/0005.sql", "native/internal/leaf/testdata/a.json"}, g, "internal/store internal/app internal/leaf internal/archcheck"},
		{"已删子目录往上找包", []string{"native/internal/leaf/gone/x.go"}, g, "internal/leaf internal/archcheck"},
		{"模块根文件算根包", []string{"native/main.go"}, g, "根 internal/archcheck"},
		{"只改架构测试包不重复带", []string{"native/internal/archcheck/x_test.go"}, g, "internal/archcheck"},
		{"改 sumika.example.yml 只测读者不带导入方", []string{ExampleFile}, g, "internal/app 根 internal/archcheck"},
		{"sumika.example.yml 与其它改动合并", []string{"docs/x.md", ExampleFile, "native/internal/leaf/a_test.go"}, g, "internal/app internal/leaf 根 internal/archcheck"},
		{"devtools 测试文件不触发整套", []string{"native/internal/devtools/affected/affected_test.go"}, g, "根 internal/archcheck"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shortNames(Pick(c.files, c.graph)); got != c.want {
				t.Fatalf("got=%q want=%q", got, c.want)
			}
		})
	}

	// 模块根不是包时，不属于任何包的文件触发整套
	noRoot := Graph{Pkgs: slices.DeleteFunc(append([]string(nil), g.Pkgs...), func(x string) bool { return x == Module }), Deps: g.Deps, Imports: g.Imports, Bare: g.Bare}
	if !Pick([]string{"native/README.md"}, noRoot).Full {
		t.Fatal("模块根不是包时应触发整套")
	}

	// FULL 规则
	for _, f := range []string{
		"native/go.mod", "native/go.sum",
		"prompts/core.md", "characters/x/card.yml",
		"native/internal/devtools/affected/affected.go",
		"native/internal/devtools/verify/verify.go",
		"native/internal/devtools/runlow/runlow_windows.go",
		"native/internal/devtools/hook/prepush.go",
		".githooks/pre-push",
	} {
		if got := shortNames(Pick([]string{"docs/x.md", f}, g)); got != "整套" {
			t.Errorf("改 %s 应触发整套，实际 %q", f, got)
		}
	}
}

func TestNormalizePathAndDescribePick(t *testing.T) {
	t.Parallel()
	if got := NormalizePath(`native\internal\linkreader\reader.go`); got != "native/internal/linkreader/reader.go" {
		t.Fatalf("got=%q", got)
	}
	if got := NormalizePath(`./native/internal/linkreader/reader.go`); got != "native/internal/linkreader/reader.go" {
		t.Fatalf("got=%q", got)
	}
	if got := NormalizePath(`.\native\main.go`); got != "native/main.go" {
		t.Fatalf("got=%q", got)
	}

	g := sampleGraph()
	if got := DescribePick(Pick([]string{"native/internal/types/a.go"}, g)); got != "改到的 1 个包 + 导入方 1 个 + archcheck" {
		t.Fatalf("got=%q", got)
	}
	if got := DescribePick(Pick([]string{"native/internal/types/a_test.go", "native/internal/leaf/a_test.go"}, g)); got != "改到的 2 个包 + 导入方 0 个 + archcheck" {
		t.Fatalf("got=%q", got)
	}
	if got := DescribePick(Pick([]string{"native/internal/archcheck/x_test.go"}, g)); got != "改到的 1 个包 + 导入方 0 个" {
		t.Fatalf("got=%q", got)
	}
	if got := DescribePick(Pick([]string{"docs/x.md"}, g)); got != "没有要测的包" {
		t.Fatalf("got=%q", got)
	}
	if got := DescribePick(Pick([]string{"native/go.mod"}, g)); got != "整套" {
		t.Fatalf("got=%q", got)
	}
}

func TestSharedAndFileReaders(t *testing.T) {
	t.Parallel()
	ps := []string{p("internal/memory"), p("internal/turn"), p("internal/store"), p("internal/app"), p("internal/archcheck")}
	imp := map[string]map[string]bool{
		p("internal/app"): set(p("internal/memory"), p("internal/turn"), p("internal/store")),
	}
	g := Graph{Pkgs: ps, Deps: map[string]map[string]bool{}, Imports: imp, Bare: map[string]bool{}}

	if got := Pick([]string{"testdata/shared/turn/x.json"}, g); got.Full || !reflect.DeepEqual(got.Pkgs, []string{p("internal/turn"), p("internal/archcheck")}) {
		t.Fatalf("shared/turn 映射不对：%+v", got)
	}
	if got := Pick([]string{"testdata/shared/新目录/x.json"}, g); !got.Full {
		t.Fatalf("未知 shared 目录应整套：%+v", got)
	}
	if got := Pick([]string{"testdata/shared/README.md"}, g); got.Full || len(got.Pkgs) != 0 {
		t.Fatalf("shared/README.md 不应触发：%+v", got)
	}
	if got := Pick([]string{"testdata/shared/memory-recall/q.json"}, g); got.Full || !reflect.DeepEqual(got.Pkgs, []string{p("internal/memory"), p("internal/archcheck")}) {
		t.Fatalf("shared/memory-recall 映射不对：%+v", got)
	}
	if got := Pick([]string{"testdata/shared/memory-write/w.json"}, g); got.Full || !reflect.DeepEqual(got.Pkgs, []string{p("internal/memory"), p("internal/archcheck")}) {
		t.Fatalf("shared/memory-write 映射不对：%+v", got)
	}
	if got := Pick([]string{".github/workflows/race.yml"}, g); got.Full || !reflect.DeepEqual(got.Pkgs, []string{p("internal/turn"), p("internal/archcheck")}) {
		t.Fatalf("race.yml 映射不对：%+v", got)
	}
	if got := Pick([]string{".github/workflows/other.yml"}, g); got.Full || len(got.Pkgs) != 0 {
		t.Fatalf("other.yml 不应触发：%+v", got)
	}
	if !ReadsGo(".github/workflows/race.yml") || ReadsGo(".github/workflows/other.yml") || ReadsGo("constructor") {
		t.Fatal("ReadsGo 判断不对")
	}
	if !Pick([]string{"testdata/shared/constructor/x.json"}, g).Full {
		t.Fatal("未登记目录名 constructor 应整套")
	}
}

// 守卫：真实仓库里提到 sumika.example.yml 的 Go 测试所在的包都在 ExampleReaders 里。
func TestExampleReadersGuard(t *testing.T) {
	t.Parallel()
	nativeDir, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	err = filepath.WalkDir(nativeDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "vendor" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(nativeDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		// 跳过本测试文件自己（本测试文件引用 ExampleFile 常量名，不直接读该文件）
		if rel == "internal/devtools/affected/affected_test.go" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), ExampleFile) {
			dir := filepath.ToSlash(filepath.Dir(rel))
			if dir == "." {
				dir = ""
			}
			found[dir] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("未扫到任何提及 sumika.example.yml 的测试文件，扫描路径可能不对")
	}
	var missing []string
	for pkg := range found {
		if !slices.Contains(ExampleReaders, pkg) {
			missing = append(missing, pkg)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("以下包的测试提到 %s 但未登记在 ExampleReaders：%v", ExampleFile, missing)
	}
}

func isolatedGoEnv() []string {
	env := gitrun.CleanEnv()
	return append(env, "GOWORK=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local", "GOPROXY=off")
}

func tempModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	w := func(rel, body string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tf := func(pkg, name, extra string) string {
		if extra != "" {
			extra = "\n\t" + extra + "\n"
		}
		return "package " + pkg + "\n\nimport (\n\t\"testing\"\n" + extra + ")\n\nfunc Test" + name + "(t *testing.T) {}\n"
	}
	w("go.mod", "module "+Module+"\n\ngo 1.21\n")
	w("main.go", "package main\n\nimport \""+Module+"/a\"\n\nfunc main() { _ = a.A }\n")
	w("main_test.go", tf("main", "Main", ""))
	w("u/u.go", "package u\n\nvar U = 1\n")
	w("a/a.go", "package a\n\nimport \""+Module+"/u\"\n\nvar A = u.U\n")
	w("a/a_test.go", tf("a", "A", ""))
	w("b/b.go", "package b\n\nimport \""+Module+"/a\"\n\nvar B = a.A\n")
	w("b/b_test.go", tf("b", "B", ""))
	w("c/c.go", "package c\n\nimport \""+Module+"/b\"\n\nvar C = b.B\n")
	w("c/c_test.go", tf("c", "C", ""))
	w("t/t_test.go", tf("t", "T", ""))
	w("x/x.go", "package x\n")
	w("x/x_test.go", tf("x", "X", `_ "`+Module+`/a"`))
	w("y/y.go", "package y\n")
	w("y/y_test.go", tf("y_test", "Y", `_ "`+Module+`/a"`))
	w("v/v.go", "package v\n\nimport \""+Module+"/a\"\n\nvar V = a.A\n")
	w("w/w.go", "package w\n\nimport \""+Module+"/v\"\n\nvar W = v.V\n")
	w("w/w_test.go", tf("w", "W", ""))
	return dir
}

func sortedShort(r Result) string {
	if r.Full {
		return "整套"
	}
	out := make([]string, 0, len(r.Pkgs))
	for _, x := range r.Pkgs {
		if x == Module {
			out = append(out, "根")
		} else {
			out = append(out, strings.TrimPrefix(x, Module+"/"))
		}
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func TestReadGraphTempModule(t *testing.T) {
	t.Parallel()
	dir := tempModule(t)
	gr, err := ReadGraph(dir, isolatedGoEnv())
	if err != nil {
		t.Fatalf("ReadGraph 失败：%v", err)
	}
	if !gr.Bare[Module+"/u"] || !gr.Bare[Module+"/v"] {
		t.Fatalf("u、v 应为 bare 包：%v", gr.Bare)
	}
	if !gr.Imports[Module+"/x"][Module+"/a"] || !gr.Imports[Module+"/y"][Module+"/a"] {
		t.Fatalf("测试文件导入应计入 Imports：x=%v y=%v", gr.Imports[Module+"/x"], gr.Imports[Module+"/y"])
	}
	at := func(fs ...string) string { return sortedShort(Pick(fs, gr)) }
	checks := [][2]string{
		{at("native/a/a.go"), "a b w x y"},
		{at("native/b/b.go"), "b c"},
		{at("native/c/c.go"), "c"},
		{at("native/main.go"), "根"},
		{at("native/a/a_test.go"), "a"},
		{at("native/a/testdata/x.json"), "a b w x y"},
		{at("native/t/t_test.go"), "t"},
		{at("native/u/u.go"), "a b c u v w x y 根"},
		{at("native/go.mod"), "整套"},
		{at("docs/x.md"), ""},
		{at("native/gone/dir/f.go"), "根"},
	}
	for _, c := range checks {
		if c[0] != c[1] {
			t.Errorf("got=%q want=%q", c[0], c[1])
		}
	}
}

func TestReadGraphFailsOnImportCycle(t *testing.T) {
	t.Parallel()
	dir := tempModule(t)
	if err := os.WriteFile(filepath.Join(dir, "u", "u.go"), []byte("package u\n\nimport \""+Module+"/c\"\n\nvar U = c.C\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGraph(dir, isolatedGoEnv()); err == nil || !strings.Contains(err.Error(), "import cycle") {
		t.Fatalf("导入环应报错，实际 %v", err)
	}
}

var (
	realGraphOnce sync.Once
	realGraphVal  Graph
	realGraphErr  error
)

func loadRealGraph(t *testing.T) Graph {
	t.Helper()
	realGraphOnce.Do(func() {
		nativeDir, err := filepath.Abs("../../..")
		if err != nil {
			realGraphErr = err
			return
		}
		realGraphVal, realGraphErr = ReadGraph(nativeDir, nil)
	})
	if realGraphErr != nil {
		t.Fatalf("读真实模块图失败：%v", realGraphErr)
	}
	return realGraphVal
}

func TestRealGraphLinkreaderAndBare(t *testing.T) {
	t.Parallel()
	real := loadRealGraph(t)
	if !slices.Contains(real.Pkgs, Module+"/internal/turn") {
		t.Fatal("真实依赖图缺少 internal/turn")
	}

	// 改 linkreader 必须带上直接导入方 linkexpand，不带根包
	r := Pick([]string{"native/internal/linkreader/reader.go"}, real)
	if r.Full {
		t.Fatal("改 linkreader 不应整套")
	}
	if !slices.Contains(r.Pkgs, Module+"/internal/linkreader") || !slices.Contains(r.Pkgs, Module+"/internal/linkexpand") {
		t.Fatalf("改 linkreader 应包含 linkreader 与 linkexpand：%v", r.Pkgs)
	}
	if slices.Contains(r.Pkgs, Module) {
		t.Fatalf("改 linkreader 不应带根包：%v", r.Pkgs)
	}
	if real.Bare[Module+"/internal/segview"] {
		if !slices.Contains(r.Pkgs, Module+"/internal/chatui") || slices.Contains(r.Pkgs, Module+"/internal/segview") {
			t.Fatalf("应穿透 bare segview 带上 chatui：%v", r.Pkgs)
		}
	}
	tr := Pick([]string{"native/internal/linkreader/reader_test.go"}, real)
	if tr.Full || !reflect.DeepEqual(tr.Pkgs, []string{Module + "/internal/linkreader", ArchPkg}) {
		t.Fatalf("只改 reader_test.go 应只测自身和 archcheck：%+v", tr)
	}
}
