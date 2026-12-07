package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"sumika-native/internal/devtools/affected"
	"sumika-native/internal/devtools/gitrun"
)

func TestExampleOutOfFullButInWatch(t *testing.T) {
	t.Parallel()
	if affected.IsFull(affected.ExampleFile) {
		t.Fatalf("%s 不应在整套名单中", affected.ExampleFile)
	}
	if !slices.Contains(WatchPaths, affected.ExampleFile) {
		t.Fatalf("%s 必须在 WatchPaths 中", affected.ExampleFile)
	}
}

func TestParseArgs(t *testing.T) {
	t.Parallel()
	got, err := ParseArgs(nil)
	if err != nil || got != (Args{Full: false, Base: "main", By: "go-verify"}) {
		t.Fatalf("默认参数不对：%+v %v", got, err)
	}
	got, err = ParseArgs([]string{"--full"})
	if err != nil || got != (Args{Full: true, Base: "main", By: "go-verify"}) {
		t.Fatalf("--full 不对：%+v %v", got, err)
	}
	got, err = ParseArgs([]string{"--full", "--by", "nightly"})
	if err != nil || got != (Args{Full: true, Base: "main", By: "nightly"}) {
		t.Fatalf("--by 不对：%+v %v", got, err)
	}
	got, err = ParseArgs([]string{"--by=nightly", "feature"})
	if err != nil || got != (Args{Full: false, Base: "feature", By: "nightly"}) {
		t.Fatalf("--by= 不对：%+v %v", got, err)
	}
	if _, err := ParseArgs([]string{"--by"}); err == nil {
		t.Fatal("--by 缺值应报错")
	}
	if _, err := ParseArgs([]string{"--by="}); err == nil {
		t.Fatal("--by= 空值应报错")
	}
}

func rec(tree string, pkgs []string, goFP string) Verified {
	if goFP == "" {
		goFP = "go1|windows|amd64||0|"
	}
	return Verified{Tree: tree, Commit: "c", Pkgs: pkgs, Go: goFP, At: "2026-11-01T00:00:00Z", Seconds: 1, By: "test"}
}

func TestUncovered(t *testing.T) {
	t.Parallel()
	pkgs := []string{"m/a", "m/b", "m/c"}
	fp := "go1|windows|amd64||0|"

	if got := Uncovered([]Verified{rec("t1", pkgs, fp)}, "t1", fp, pkgs, false); len(got) != 0 {
		t.Fatalf("全部验过应为空：%v", got)
	}
	if got := Uncovered([]Verified{rec("t1", pkgs, fp)}, "t2", fp, pkgs, false); !reflect.DeepEqual(got, pkgs) {
		t.Fatalf("树不同应全跑：%v", got)
	}
	if got := Uncovered([]Verified{rec("t1", pkgs, fp)}, "t1", "go2|windows|amd64||0|", pkgs, false); !reflect.DeepEqual(got, pkgs) {
		t.Fatalf("go 不同应全跑：%v", got)
	}
	if got := Uncovered([]Verified{rec("t1", []string{"m/a"}, fp)}, "t1", fp, pkgs, false); !reflect.DeepEqual(got, []string{"m/b", "m/c"}) {
		t.Fatalf("部分验过应跑剩下的：%v", got)
	}
	if got := Uncovered([]Verified{rec("t1", []string{"m/a"}, fp), rec("t1", []string{"m/b", "m/c"}, fp)}, "t1", fp, pkgs, false); len(got) != 0 {
		t.Fatalf("多条合并应覆盖全部：%v", got)
	}
	if got := Uncovered([]Verified{rec("t2", []string{"m/a"}, fp), rec("t1", []string{"m/b"}, fp)}, "t1", fp, pkgs, false); !reflect.DeepEqual(got, []string{"m/a", "m/c"}) {
		t.Fatalf("别的树不算：%v", got)
	}
	if got := Uncovered(nil, "t1", fp, pkgs, false); !reflect.DeepEqual(got, pkgs) {
		t.Fatalf("无记录应全跑：%v", got)
	}

	shortRec := rec("t1", pkgs, fp)
	shortRec.Short = true
	if got := Uncovered([]Verified{shortRec}, "t1", fp, pkgs, false); len(got) != 0 {
		t.Fatalf("-short 记录平常应认：%v", got)
	}
	if got := Uncovered([]Verified{shortRec}, "t1", fp, pkgs, true); !reflect.DeepEqual(got, pkgs) {
		t.Fatalf("-short 记录整套不认：%v", got)
	}
	if got := Uncovered([]Verified{rec("t1", pkgs, fp)}, "t1", fp, pkgs, true); len(got) != 0 {
		t.Fatalf("非 short 记录整套应认：%v", got)
	}
}

func TestVerifiedPersistence(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "verified.json")
	for i := 0; i < 205; i++ {
		if !AddVerified(rec(fmt.Sprintf("t%d", i), []string{"m/a"}, ""), f, nil) {
			t.Fatalf("第 %d 次写入失败", i)
		}
	}
	all := LoadVerified(f)
	if len(all) != KeepRecords || all[0].Tree != "t5" || all[199].Tree != "t204" {
		t.Fatalf("应只留最近 200 条：len=%d first=%v last=%v", len(all), all[0].Tree, all[len(all)-1].Tree)
	}

	f2 := filepath.Join(t.TempDir(), "bad.json")
	if got := LoadVerified(f2); len(got) != 0 {
		t.Fatalf("不存在的文件应返回空：%v", got)
	}
	_ = os.WriteFile(f2, []byte("{半份"), 0o644)
	if got := LoadVerified(f2); len(got) != 0 {
		t.Fatalf("坏 JSON 应返回空：%v", got)
	}
	mixed, _ := json.Marshal([]any{map[string]any{"tree": "t1"}, rec("t2", []string{"m/a"}, "")})
	_ = os.WriteFile(f2, mixed, 0o644)
	got := LoadVerified(f2)
	if len(got) != 1 || got[0].Tree != "t2" {
		t.Fatalf("缺字段条目应跳过：%v", got)
	}
}

func TestPassedPkgsNeedsMygoSplitSlowOverBudget(t *testing.T) {
	t.Parallel()
	out := strings.Join([]string{
		"ok  \tm/a\t1.2s",
		"--- FAIL: TestX (0.1s)",
		"FAIL\tm/b\t3.0s",
		"?   \tm/c\t[no test files]",
		"ok  \tm/zzz\t0.1s",
		"ok  \tm/d\t0.5s [no tests to run]",
		"panic: test timed out after 10m0s",
	}, "\r\n")
	if got := PassedPkgs(out, []string{"m/a", "m/b", "m/c", "m/d", "m/e"}); !reflect.DeepEqual(got, []string{"m/a", "m/c", "m/d"}) {
		t.Fatalf("PassedPkgs=%v", got)
	}

	if !NeedsMygoVet([]string{"native/ui.go"}) || !NeedsMygoVet([]string{"native/go.mod"}) || !NeedsMygoVet([]string{"native/go.sum"}) {
		t.Fatal("根包非测试文件与 go.mod/go.sum 应触发 mygo vet")
	}
	if NeedsMygoVet([]string{"native/ui_test.go", "native/internal/app/app.go", "native/README.md"}) {
		t.Fatal("测试文件、内部包、文档不应触发 mygo vet")
	}

	slow, rest := SplitSlow([]string{
		"sumika-native", "sumika-native/internal/app", "sumika-native/internal/turn",
		"sumika-native/internal/llm", "sumika-native/cmd/sumika-ctl",
	})
	if !reflect.DeepEqual(slow, []string{"sumika-native", "sumika-native/internal/app"}) ||
		!reflect.DeepEqual(rest, []string{"sumika-native/internal/turn", "sumika-native/internal/llm", "sumika-native/cmd/sumika-ctl"}) {
		t.Fatalf("SplitSlow 不对：slow=%v rest=%v", slow, rest)
	}

	budgetOut := "ok  \tsumika-native/internal/a\t12.3s\nok  \tsumika-native/internal/b\t61.0s\nFAIL\tsumika-native/internal/c\t99.0s\nok  \tsumika-native/internal/d\t(cached)\n"
	if got := OverBudget(budgetOut); !reflect.DeepEqual(got, []string{"sumika-native/internal/b 61 秒"}) {
		t.Fatalf("OverBudget=%v", got)
	}
}

func cleanGitEnv(t *testing.T) []string {
	t.Helper()
	emptyCfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(emptyCfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	env := gitrun.CleanEnv()
	return append(env, "GIT_CONFIG_GLOBAL="+emptyCfg, "GIT_CONFIG_NOSYSTEM=1", "GOWORK=off")
}

func mustGit(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	all := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)
	out, errOut, code, err := gitrun.RunStderr(dir, env, nil, all...)
	if err != nil || code != 0 {
		t.Fatalf("git %v 失败：code=%d err=%v stderr=%s", args, code, err, errOut)
	}
	return strings.TrimSpace(string(out))
}

func TestVerifyMygoReuseAndInvalidation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env := cleanGitEnv(t)
	mustGit(t, dir, env, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, "native"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "native", "go.mod"), []byte("module sumika-native\n\ngo 1.21\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "native", "ui.go"), []byte("package main\n"), 0o644)
	mustGit(t, dir, env, "add", "-A")
	mustGit(t, dir, env, "commit", "-q", "-m", "一")

	recFile := filepath.Join(dir, "records.json")
	runs := 0
	runOK := func() RunResult { runs++; return RunResult{OK: true, Seconds: 1} }
	files := []string{"native/ui.go"}
	var out, errb bytes.Buffer

	VerifyMygo(dir, files, env, MygoOptions{Commit: "HEAD", Records: recFile, Run: runOK}, &out, &errb)
	if runs != 1 {
		t.Fatalf("首次应执行 1 次，实际 %d", runs)
	}
	VerifyMygo(dir, files, env, MygoOptions{Commit: "HEAD", Records: recFile, Run: runOK}, &out, &errb)
	if runs != 1 {
		t.Fatalf("同树应复用记录不再执行，实际 %d", runs)
	}
	VerifyMygo(dir, files, append(append([]string(nil), env...), "SUMIKA_PUSH_FULL=1"), MygoOptions{Commit: "HEAD", Records: recFile, Run: runOK}, &out, &errb)
	if runs != 2 {
		t.Fatalf("SUMIKA_PUSH_FULL=1 应照跑，实际 %d", runs)
	}
	VerifyMygo(dir, files, env, MygoOptions{Records: recFile, Run: runOK}, &out, &errb)
	if runs != 3 {
		t.Fatalf("没给 Commit 不应复用，实际 %d", runs)
	}

	_ = os.WriteFile(filepath.Join(dir, "native", "ui.go"), []byte("package main\n\nvar x = 1\n"), 0o644)
	mustGit(t, dir, env, "commit", "-qam", "改")
	VerifyMygo(dir, files, env, MygoOptions{Commit: "HEAD", Records: recFile, Run: runOK}, &out, &errb)
	if runs != 4 {
		t.Fatalf("native/ 变动后应重跑，实际 %d", runs)
	}

	runRed := func() RunResult { runs++; return RunResult{OK: false, Seconds: 1} }
	_ = os.WriteFile(filepath.Join(dir, "native", "ui.go"), []byte("package main\n\nvar x = 2\n"), 0o644)
	mustGit(t, dir, env, "commit", "-qam", "再改")
	if r := VerifyMygo(dir, files, env, MygoOptions{Commit: "HEAD", Records: recFile, Run: runRed}, &out, &errb); r == nil || r.OK {
		t.Fatal("红灯应返回 OK=false")
	}
	VerifyMygo(dir, files, env, MygoOptions{Commit: "HEAD", Records: recFile, Run: runOK}, &out, &errb)
	if runs != 6 {
		t.Fatalf("红灯不记，下次应照跑，实际 %d", runs)
	}
	if r := VerifyMygo(dir, []string{"docs/a.md"}, env, MygoOptions{Commit: "HEAD", Records: recFile, Run: runOK}, &out, &errb); r != nil {
		t.Fatal("根包没改不应运行 mygo vet")
	}
}

func TestVerifyRecordsByAndGoTreeInvalidatesOnRunnerChange(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env := cleanGitEnv(t)
	mustGit(t, dir, env, "init", "-q", "-b", "main")
	for _, rel := range []string{
		"native/go.mod",
		"native/internal/devtools/verify/verify.go",
		".githooks/pre-push",
		"docs/x.md",
	} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		content := "// 一\n"
		if rel == "native/go.mod" {
			content = "module sumika-native\n\ngo 1.21\n"
		}
		_ = os.WriteFile(full, []byte(content), 0o644)
	}
	mustGit(t, dir, env, "add", "-A")
	mustGit(t, dir, env, "commit", "-q", "-m", "一")

	t1, err := GoTree(dir, "HEAD", env)
	if err != nil {
		t.Fatal(err)
	}
	// 改文档不改变 GoTree
	_ = os.WriteFile(filepath.Join(dir, "docs", "x.md"), []byte("// 二\n"), 0o644)
	mustGit(t, dir, env, "commit", "-qam", "改文档")
	t2, err := GoTree(dir, "HEAD", env)
	if err != nil || t2 != t1 {
		t.Fatalf("改文档不应改变 GoTree：t1=%s t2=%s err=%v", t1, t2, err)
	}
	// 改 .githooks/pre-push 与 native/internal/devtools/verify/verify.go 都会让 GoTree 变且触发整套
	for _, rel := range []string{".githooks/pre-push", "native/internal/devtools/verify/verify.go"} {
		_ = os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte("// 改 "+rel+"\n"), 0o644)
		mustGit(t, dir, env, "commit", "-qam", rel)
		tNext, err := GoTree(dir, "HEAD", env)
		if err != nil || tNext == t2 {
			t.Fatalf("改 %s 应使 GoTree 变化", rel)
		}
		t2 = tNext
		if !affected.Pick([]string{rel}, affected.Graph{}).Full {
			t.Fatalf("改 %s 应触发整套", rel)
		}
	}

	// Verify 写入 --by nightly 与非 short 标记
	var recorded *Verified
	var out, errb bytes.Buffer
	res := Verify(dir, []string{"m/a"}, t2, "HEAD", "nightly", env, false, &RunResult{OK: true}, VerifyOptions{
		Test: &RunResult{OK: true, Seconds: 1, Out: "ok  \tm/a\t0.1s\n"},
		Add:  func(v Verified) bool { cp := v; recorded = &cp; return true },
	}, &out, &errb)
	if !res.OK || !res.Recorded || recorded == nil || recorded.By != "nightly" || recorded.Short || !reflect.DeepEqual(recorded.Pkgs, []string{"m/a"}) {
		t.Fatalf("Verify 记录结果不对：res=%+v recorded=%+v", res, recorded)
	}
}
