package hook

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
	"sumika-native/internal/devtools/gitrun"
	"sumika-native/internal/devtools/selfbuild"
)

func findSh(t *testing.T) string {
	t.Helper()
	if p, err := exec.LookPath("sh"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		if out, _, code, err := gitrun.RunStderr(".", nil, nil, "--exec-path"); err == nil && code == 0 {
			gitRoot := filepath.Dir(filepath.Dir(filepath.Dir(strings.TrimSpace(string(out)))))
			for _, cand := range []string{
				filepath.Join(gitRoot, "bin", "sh.exe"),
				filepath.Join(gitRoot, "usr", "bin", "sh.exe"),
			} {
				if fileExists(cand) {
					return cand
				}
			}
		}
	}
	t.Skip("找不到 POSIX sh，跳过 .githooks shell 实跑守卫")
	return ""
}

func TestGitHooksScriptsFormatAndEnvStrip(t *testing.T) {
	t.Parallel()
	repoRoot, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pre-commit", "commit-msg", "pre-push"} {
		p := filepath.Join(repoRoot, ".githooks", name)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("缺少 .githooks/%s：%v", name, err)
		}
		if bytes.Contains(b, []byte("\r\n")) {
			t.Errorf(".githooks/%s 含有 CRLF，必须为 LF", name)
		}
		s := string(b)
		if !strings.HasPrefix(s, "#!/bin/sh\n") {
			t.Errorf(".githooks/%s 必须以 #!/bin/sh 开头", name)
		}
		for _, must := range []string{
			"-u SUMIKA_DEV_ROOT",
			"-u SUMIKA_DEV_NO_REBUILD",
			"-u SUMIKA_DEV_REEXEC_DONE",
			"-u SUMIKA_SCAN_DATA",
			"-u SUMIKA_SCAN_MAIBOT",
			"hook " + name,
		} {
			if !strings.Contains(s, must) {
				t.Errorf(".githooks/%s 缺少 %q", name, must)
			}
		}
	}
}

// 守卫（原 scripts/sumika-dev.test.ts）：.githooks/pre-commit 必须清掉 SUMIKA_SCAN_DATA 等测试污染变量，
// 生产构建的 sumika-dev 见到未清的变量必须拒绝扫描（退出码 2），绝不读编造空目录而放行。
func TestGitHookPreCommitStripsScanEnvPollution(t *testing.T) {
	sh := findSh(t)
	nativeDir, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Dir(nativeDir)

	fake := t.TempDir()
	emptyData := t.TempDir()

	// 复制最小源码树并编译带正确源码摘要的生产版 sumika-dev，避免钩子里触发二次重编
	if err := os.MkdirAll(filepath.Join(fake, "native", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"go.mod", "go.sum"} {
		b, err := os.ReadFile(filepath.Join(nativeDir, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fake, "native", f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, sub := range selfbuild.SourceDirs {
		dst := filepath.Join(fake, "native", filepath.FromSlash(sub))
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		copyTree(t, filepath.Join(nativeDir, filepath.FromSlash(sub)), dst)
	}

	digest, err := selfbuild.Digest(filepath.Join(fake, "native"))
	if err != nil {
		t.Fatal(err)
	}
	exeName := "sumika-dev"
	if runtime.GOOS == "windows" {
		exeName = "sumika-dev.exe"
	}
	exePath := filepath.Join(fake, "native", "bin", exeName)
	buildCmd := exec.Command(goProgram(), "build", "-trimpath=false", "-ldflags", "-X sumika-native/internal/devtools/selfbuild.BuiltDigest="+digest, "-o", exePath, "./cmd/sumika-dev")
	buildCmd.Dir = nativeDir
	buildCmd.Env = gitrun.CleanEnv()
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("编译生产版 sumika-dev 失败：%v\n%s", err, out)
	}

	// 准备伪仓库数据目录与暂存带编造号码的文件
	if err := os.MkdirAll(filepath.Join(fake, "data/dev/human-replies"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fake, "data/go/chat"), 0o755); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(map[string]string{"g": prePushFakeNumber})
	if err := os.WriteFile(filepath.Join(fake, "data/dev/human-replies/groups.json"), gb, 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(fake, "data/go/chat/qq.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"CREATE TABLE events(actor_kind TEXT, actor_id TEXT, conversation TEXT)",
		"CREATE TABLE qq_people(uid TEXT)",
		"CREATE TABLE qq_groups(gid TEXT, name TEXT)",
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	_ = db.Close()

	put(t, fake, ".gitignore", "data/\nnative/\n")
	put(t, fake, "a.md", "号 "+prePushFakeNumber+"\n")
	git(t, fake, "init", "-q")
	git(t, fake, "add", ".gitignore", "a.md")

	hookBytes, err := os.ReadFile(filepath.Join(repoRoot, ".githooks", "pre-commit"))
	if err != nil {
		t.Fatal(err)
	}
	hookScript := filepath.Join(fake, "pre-commit.sh")
	if err := os.WriteFile(hookScript, hookBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	runHook := func(scriptPath string, extraEnv ...string) (int, string) {
		cmd := exec.Command(sh, scriptPath)
		cmd.Dir = fake
		cmd.Env = append(gitrun.CleanEnv(), extraEnv...)
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("执行 %s 失败：%v", scriptPath, err)
			}
		}
		return code, string(out)
	}

	polluted := []string{
		"SUMIKA_SCAN_DATA=" + emptyData,
		"SUMIKA_DEV_NO_REBUILD=1",
		"SUMIKA_DEV_ROOT=" + filepath.Join(emptyData, "nowhere"),
	}

	// 1) 正常钩子清掉污染变量，读真实伪仓库名单并拦下号码
	code, out := runHook(hookScript, polluted...)
	if code != 1 || !strings.Contains(out, "拦 号码") || strings.Contains(out, prePushFakeNumber) || strings.Contains(out, "SUMIKA_SCAN_DATA") {
		t.Fatalf("钩子应清掉污染变量并拦下号码：code=%d out=%s", code, out)
	}

	// 2) 改坏检查：删掉 -u SUMIKA_SCAN_DATA 后生产程序见到它必须拒绝扫描
	badScript := filepath.Join(fake, "pre-commit-bad.sh")
	sabotaged := strings.Replace(string(hookBytes), " -u SUMIKA_SCAN_DATA", "", 1)
	if err := os.WriteFile(badScript, []byte(sabotaged), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out = runHook(badScript, polluted...)
	if code != 1 || !strings.Contains(out, "拒绝扫描") || strings.Contains(out, "拦 号码") {
		t.Fatalf("漏清 SUMIKA_SCAN_DATA 必须触发拒绝扫描：code=%d out=%s", code, out)
	}

	// 3) 小写名变量同样绝不放行
	code, out = runHook(hookScript,
		"sumika_scan_data="+emptyData,
		"sumika_scan_maibot="+filepath.Join(emptyData, "x.db"),
		"SUMIKA_DEV_NO_REBUILD=1",
		"SUMIKA_DEV_ROOT="+filepath.Join(emptyData, "nowhere"),
	)
	if code != 1 || (!strings.Contains(out, "拦 号码") && !strings.Contains(out, "拒绝扫描")) || strings.Contains(out, "没发现") {
		t.Fatalf("小写名变量绝不能放行：code=%d out=%s", code, out)
	}

	// 4) 直接跑生产版 sumika-dev 带着 SUMIKA_SCAN_DATA / SUMIKA_SCAN_MAIBOT 退出码为 2 并拒绝扫描
	cases := []string{"SUMIKA_SCAN_DATA=" + emptyData, "SUMIKA_SCAN_MAIBOT=" + emptyData}
	if runtime.GOOS == "windows" {
		cases = append(cases, "sumika_scan_data="+emptyData)
	}
	for _, kv := range cases {
		cmd := exec.Command(exePath, "check", "private", "--staged")
		cmd.Dir = fake
		cmd.Env = append(gitrun.CleanEnv(), kv)
		b, err := cmd.CombinedOutput()
		c := 0
		if ee, ok := err.(*exec.ExitError); ok {
			c = ee.ExitCode()
		}
		if c != 2 || !strings.Contains(string(b), "拒绝扫描") {
			t.Fatalf("生产构建带 %s 应退 2 并拒绝扫描：code=%d out=%s", kv, c, string(b))
		}
	}
}
