package hook

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
	"sumika-native/internal/devtools/gitrun"
)

const (
	prePushFakeNumber = "8642097531"
	prePushZeros      = "0000000000000000000000000000000000000000"
	prePushFullMark   = "Go：没有 Go 改动"
	prePushPrivMark   = "只扫隐私"
	prePushScanned    = "推送前检查："
	prePushNoRemote   = "查不到远端"
)

type prePushFixture struct {
	tplRepo     string
	okRemote    string
	emptyRemote string
	goneRemote  string
	shaBase     string
	shaMain     string
	shaFeat     string
	shaBad      string
}

var (
	ppFixOnce sync.Once
	ppFix     prePushFixture
	ppFixErr  error
)

func ppGit(dir string, stdin []byte, args ...string) (string, error) {
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@users.noreply.github.com", "-c", "commit.gpgsign=false"}, args...)
	out, errOut, code, err := gitrun.RunStderr(dir, nil, stdin, full...)
	if err != nil || code != 0 {
		return "", fmt.Errorf("git %v 失败：code=%d err=%v stderr=%s", args, code, err, strings.TrimSpace(string(errOut)))
	}
	return strings.TrimSpace(string(out)), nil
}

func ppCommitOn(dir, branch, from, file string, content []byte) (string, error) {
	if _, err := ppGit(dir, nil, "checkout", "-q", "-B", branch, from); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(dir, "desktop"), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "desktop", file), content, 0o644); err != nil {
		return "", err
	}
	if _, err := ppGit(dir, nil, "add", "desktop/"+file); err != nil {
		return "", err
	}
	if _, err := ppGit(dir, nil, "commit", "-q", "-m", "改 "+file); err != nil {
		return "", err
	}
	return ppGit(dir, nil, "rev-parse", "HEAD")
}

func getPrePushFixture(t *testing.T) prePushFixture {
	t.Helper()
	ppFixOnce.Do(func() {
		baseTmp := filepath.Join(hookMainTmp, "prepush-tpl")
		fake := filepath.Join(baseTmp, "fake")
		okRemote := filepath.Join(baseTmp, "ok.git")
		emptyRemote := filepath.Join(baseTmp, "empty.git")
		goneRemote := filepath.Join(baseTmp, "no-such-remote")

		for _, d := range []string{
			filepath.Join(fake, "data/dev/human-replies"),
			filepath.Join(fake, "data/go/chat"),
			okRemote,
			emptyRemote,
		} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				ppFixErr = err
				return
			}
		}

		groupsBytes, _ := json.Marshal(map[string]string{"g": prePushFakeNumber})
		if err := os.WriteFile(filepath.Join(fake, "data/dev/human-replies/groups.json"), groupsBytes, 0o644); err != nil {
			ppFixErr = err
			return
		}
		privBytes, _ := json.Marshal([]string{"编造的私人字符串，仅测试"})
		if err := os.WriteFile(filepath.Join(fake, "data/dev/private-strings.json"), privBytes, 0o644); err != nil {
			ppFixErr = err
			return
		}
		db, err := sql.Open("sqlite", filepath.Join(fake, "data/go/chat/qq.db"))
		if err != nil {
			ppFixErr = err
			return
		}
		for _, stmt := range []string{
			"CREATE TABLE events(actor_kind TEXT, actor_id TEXT, conversation TEXT)",
			"CREATE TABLE qq_people(uid TEXT)",
			"CREATE TABLE qq_groups(gid TEXT, name TEXT)",
		} {
			if _, err := db.Exec(stmt); err != nil {
				db.Close()
				ppFixErr = err
				return
			}
		}
		if err := db.Close(); err != nil {
			ppFixErr = err
			return
		}

		if err := os.WriteFile(filepath.Join(fake, ".gitignore"), []byte("data/\nnative/\n"), 0o644); err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(fake, nil, "init", "-q", "-b", "main"); err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(fake, nil, "add", ".gitignore"); err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(fake, nil, "commit", "-q", "-m", "起点"); err != nil {
			ppFixErr = err
			return
		}
		shaBase, err := ppGit(fake, nil, "rev-parse", "HEAD")
		if err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(fake, nil, "update-ref", "refs/remotes/origin/main", shaBase); err != nil {
			ppFixErr = err
			return
		}
		shaMain, err := ppCommitOn(fake, "main", shaBase, "m.txt", []byte("干净\n"))
		if err != nil {
			ppFixErr = err
			return
		}
		shaFeat, err := ppCommitOn(fake, "feat", shaBase, "f.txt", []byte("干净\n"))
		if err != nil {
			ppFixErr = err
			return
		}
		shaBad, err := ppCommitOn(fake, "bad", shaBase, "b.txt", []byte("号 "+prePushFakeNumber+"\n"))
		if err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(okRemote, nil, "init", "-q", "--bare", "-b", "main"); err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(fake, nil, "push", "-q", okRemote, shaBase+":refs/heads/main"); err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(emptyRemote, nil, "init", "-q", "--bare", "-b", "main"); err != nil {
			ppFixErr = err
			return
		}
		if _, err := ppGit(fake, nil, "remote", "add", "dirremote", okRemote); err != nil {
			ppFixErr = err
			return
		}

		ppFix = prePushFixture{
			tplRepo:     fake,
			okRemote:    okRemote,
			emptyRemote: emptyRemote,
			goneRemote:  goneRemote,
			shaBase:     shaBase,
			shaMain:     shaMain,
			shaFeat:     shaFeat,
			shaBad:      shaBad,
		}
	})
	if ppFixErr != nil {
		t.Fatalf("准备 pre-push 测试夹具失败：%v", ppFixErr)
	}
	return ppFix
}

func clonePrePushRepo(t *testing.T, f prePushFixture) string {
	t.Helper()
	dir := t.TempDir()
	copyTree(t, f.tplRepo, dir)
	return dir
}

func ppLine(localRef, local, remoteRef, remote string) string {
	return localRef + " " + local + " " + remoteRef + " " + remote
}

func runPrePush(t *testing.T, cwd string, args []string, lines ...string) (int, string) {
	t.Helper()
	var env []string
	for _, kv := range gitrun.CleanEnv() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "SUMIKA_PUSH_FULL") || strings.EqualFold(k, "SUMIKA_SCAN_DATA") || strings.EqualFold(k, "SUMIKA_SCAN_MAIBOT") {
			continue
		}
		env = append(env, kv)
	}
	in := strings.Join(lines, "\n")
	if len(lines) > 0 {
		in += "\n"
	}
	var out bytes.Buffer
	code := PrePushWithInput(args, cwd, env, strings.NewReader(in), &out, &out)
	s := out.String()
	if strings.Contains(s, prePushFakeNumber) {
		t.Fatalf("输出绝不能泄露原始号码：%s", s)
	}
	for i := 1; i < len(args); i++ {
		if len(args[i]) > 8 && strings.Contains(s, args[i]) {
			t.Fatalf("输出绝不能打印推送地址 %q：%s", args[i], s)
		}
	}
	return code, s
}

func ppOldHistory(t *testing.T, cwd, base string) (o3, topic string) {
	t.Helper()
	o1, err := ppCommitOn(cwd, "old", base, "old1.txt", []byte("干净\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ppCommitOn(cwd, "old", o1, "old2.txt", []byte("号 "+prePushFakeNumber+"\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := ppGit(cwd, nil, "rm", "-q", "desktop/old2.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := ppGit(cwd, nil, "commit", "-q", "-m", "删掉"); err != nil {
		t.Fatal(err)
	}
	o3, err = ppGit(cwd, nil, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	topic, err = ppCommitOn(cwd, "topic", o3, "t1.txt", []byte("干净\n"))
	if err != nil {
		t.Fatal(err)
	}
	return o3, topic
}

func TestPushMode(t *testing.T) {
	t.Parallel()
	a := strings.Repeat("a", 40)
	b := strings.Repeat("b", 40)
	check := func(remoteRef, local string, want PushMode) {
		t.Helper()
		if got := CheckPushMode(PushLine{LocalRef: "x", Local: local, RemoteRef: remoteRef, Remote: b}); got != want {
			t.Errorf("CheckPushMode(%q, %q) = %q，应为 %q", remoteRef, local, got, want)
		}
	}
	check("refs/heads/main", a, ModeFull)
	check("refs/heads/Main", a, ModeFull)
	check("refs/heads/MAIN", a, ModeFull)
	check("refs/heads/feat/x", a, ModePrivacy)
	check("refs/heads/try/x", a, ModePrivacy)
	check("refs/heads/mainline", a, ModePrivacy)
	check("refs/heads/main2", a, ModePrivacy)
	check("refs/heads/main/x", a, ModePrivacy)
	check("main", a, ModePrivacy)
	check("refs/tags/v1", a, ModePrivacy)
	check("", a, ModeBad)
	check("refs/heads/main", prePushZeros, ModeSkip)
	check("refs/heads/feat", prePushZeros, ModeSkip)
	check("refs/heads/main", "", ModeBad)
	check("refs/heads/main", strings.Repeat("zz", 20), ModeBad)
	if got := CheckPushMode(PushLine{LocalRef: "x", Local: a, RemoteRef: "refs/heads/main"}); got != ModeBad {
		t.Errorf("缺远端提交应为 bad，实际 %q", got)
	}
}

func TestPrePushMainAndFeatureModes(t *testing.T) {
	t.Parallel()
	f := getPrePushFixture(t)

	t.Run("main-only", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		code, out := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/main", f.shaMain, "refs/heads/main", f.shaBase))
		if code != 0 || !strings.Contains(out, prePushScanned) || !strings.Contains(out, prePushFullMark) || strings.Contains(out, prePushPrivMark) {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})

	t.Run("feat-only", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		code, out := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", f.shaBase))
		if code != 0 || !strings.Contains(out, prePushScanned) || !strings.Contains(out, prePushPrivMark) || strings.Contains(out, prePushFullMark) {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})

	t.Run("feat-bad-blocked", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		code, out := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/bad", f.shaBad, "refs/heads/bad", f.shaBase))
		if code != 1 || !strings.Contains(out, "拦 号码") || strings.Contains(out, prePushFullMark) || !strings.Contains(out, "没推") {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})

	t.Run("try-branch", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		code, out := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/try/x", f.shaFeat, "refs/heads/try/x", f.shaBase))
		if code != 0 || !strings.Contains(out, prePushPrivMark) || strings.Contains(out, prePushFullMark) {
			t.Fatalf("code=%d out=%s", code, out)
		}
		code, out = runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/try/x", f.shaBad, "refs/heads/try/x", f.shaBase))
		if code != 1 || !strings.Contains(out, "拦 号码") {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})

	t.Run("multi-lines-both-checked", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		code, out := runPrePush(t, cwd, []string{"origin", f.okRemote},
			ppLine("refs/heads/main", f.shaMain, "refs/heads/main", f.shaBase),
			ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", prePushZeros),
		)
		if code != 0 || strings.Count(out, prePushScanned) != 2 || strings.Count(out, prePushFullMark) != 1 || strings.Count(out, prePushPrivMark) != 1 {
			t.Fatalf("code=%d out=%s", code, out)
		}
		// 不管先后顺序，带号码的功能分支必拦，main 仍走整套
		for _, lines := range [][]string{
			{ppLine("refs/heads/main", f.shaMain, "refs/heads/main", f.shaBase), ppLine("refs/heads/bad", f.shaBad, "refs/heads/bad", f.shaBase)},
			{ppLine("refs/heads/bad", f.shaBad, "refs/heads/bad", f.shaBase), ppLine("refs/heads/main", f.shaMain, "refs/heads/main", f.shaBase)},
		} {
			c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, lines...)
			if c != 1 || !strings.Contains(o, "拦 号码") || !strings.Contains(o, prePushFullMark) {
				t.Fatalf("code=%d out=%s", c, o)
			}
		}
	})

	t.Run("new-branch-and-delete-and-case-and-tag-and-empty", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		// 新建分支
		c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", prePushZeros))
		if c != 0 || !strings.Contains(o, "1 个提交") || !strings.Contains(o, prePushPrivMark) {
			t.Fatalf("code=%d out=%s", c, o)
		}
		// 删除分支不查
		for _, ref := range []string{"refs/heads/feat", "refs/heads/main"} {
			dc, do := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("(delete)", prePushZeros, ref, f.shaBase))
			if dc != 0 || do != "" {
				t.Fatalf("删除 %s 不应有输出：code=%d out=%q", ref, dc, do)
			}
		}
		// feat:main 和 refs/heads/Main 都走整套
		c, o = runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/main", f.shaBase))
		if c != 0 || !strings.Contains(o, prePushFullMark) {
			t.Fatalf("feat:main 应整套：code=%d out=%s", c, o)
		}
		c, o = runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/main", f.shaMain, "refs/heads/Main", f.shaBase))
		if c != 0 || !strings.Contains(o, prePushFullMark) {
			t.Fatalf("refs/heads/Main 应整套：code=%d out=%s", c, o)
		}
		// mainline、main2 不是 main
		for _, ref := range []string{"refs/heads/mainline", "refs/heads/main2"} {
			mc, mo := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/main", f.shaMain, ref, f.shaBase))
			if mc != 0 || !strings.Contains(mo, prePushPrivMark) || strings.Contains(mo, prePushFullMark) {
				t.Fatalf("%s 应只扫隐私：code=%d out=%s", ref, mc, mo)
			}
		}
		// tag
		tc, to := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/tags/v1", f.shaFeat, "refs/tags/v1", prePushZeros))
		if tc != 0 || !strings.Contains(to, prePushPrivMark) {
			t.Fatalf("tag 干净应过：code=%d out=%s", tc, to)
		}
		tc, _ = runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/tags/v2", f.shaBad, "refs/tags/v2", prePushZeros))
		if tc != 1 {
			t.Fatalf("tag 带号应拦：%d", tc)
		}
		// 空输入
		ec, eo := runPrePush(t, cwd, []string{"origin", f.okRemote})
		if ec != 0 || eo != "" {
			t.Fatalf("空输入应退 0 无输出：code=%d out=%q", ec, eo)
		}
		// 本地提交远端已有：0 个提交
		sc, so := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/same", f.shaBase, "refs/heads/same", prePushZeros))
		if sc != 0 || !strings.Contains(so, "0 个提交") {
			t.Fatalf("code=%d out=%s", sc, so)
		}
		// 远端提交本地找不到（强推）
		ghost := strings.Repeat("1", 40)
		gc, goOut := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", ghost))
		if gc != 0 || !strings.Contains(goOut, "1 个提交") {
			t.Fatalf("code=%d out=%s", gc, goOut)
		}
		gc, _ = runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/bad", f.shaBad, "refs/heads/bad", ghost))
		if gc != 1 {
			t.Fatalf("ghost 带号应拦：%d", gc)
		}
		// 新远端还没有 main：整棵树 + 整套
		nc, no := runPrePush(t, cwd, []string{"origin", f.emptyRemote}, ppLine("refs/heads/bad", f.shaBad, "refs/heads/main", prePushZeros))
		if nc != 1 || !strings.Contains(no, "拦 号码") || !strings.Contains(no, "整棵树") || !strings.Contains(no, prePushFullMark) {
			t.Fatalf("code=%d out=%s", nc, no)
		}
	})
}

func TestPrePushRemoteHistoryAndFailClosed(t *testing.T) {
	t.Parallel()
	f := getPrePushFixture(t)

	t.Run("stale-origin-main-to-empty-remote", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		o3, topic := ppOldHistory(t, cwd, f.shaBase)
		if _, err := ppGit(cwd, nil, "update-ref", "refs/remotes/origin/main", o3); err != nil {
			t.Fatal(err)
		}
		code, out := runPrePush(t, cwd, []string{"origin", f.emptyRemote}, ppLine("refs/heads/topic", topic, "refs/heads/topic", prePushZeros))
		if code != 1 || !strings.Contains(out, "拦 号码") || !strings.Contains(out, "多出来的提交") || strings.Contains(out, prePushFullMark) {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})

	t.Run("commit-message-number-blocked", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		if _, err := ppGit(cwd, nil, "checkout", "-q", "-B", "msg", f.shaBase); err != nil {
			t.Fatal(err)
		}
		if _, err := ppGit(cwd, nil, "commit", "-q", "--allow-empty", "-m", "号 "+prePushFakeNumber); err != nil {
			t.Fatal(err)
		}
		head, err := ppGit(cwd, nil, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		code, out := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/msg", head, "refs/heads/msg", prePushZeros))
		if code != 1 || !strings.Contains(out, "提交说明") {
			t.Fatalf("code=%d out=%s", code, out)
		}
	})

	t.Run("unreachable-or-missing-remote-scans-all-history", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		_, topic := ppOldHistory(t, cwd, f.shaBase)
		for _, args := range [][]string{{"origin", f.goneRemote}, nil} {
			c, o := runPrePush(t, cwd, args, ppLine("refs/heads/topic", topic, "refs/heads/topic", prePushZeros))
			if c != 1 || !strings.Contains(o, prePushNoRemote) {
				t.Fatalf("args=%v code=%d out=%s", args, c, o)
			}
			c, o = runPrePush(t, cwd, args, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", prePushZeros))
			if c != 0 || !strings.Contains(o, prePushNoRemote) {
				t.Fatalf("args=%v code=%d out=%s", args, c, o)
			}
		}
	})

	t.Run("url-resolution-and-split-args", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		// 远端名乱写、地址正确：按地址查
		c, o := runPrePush(t, cwd, []string{"whatever", f.okRemote}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", prePushZeros))
		if c != 0 || !strings.Contains(o, "1 个提交") || strings.Contains(o, prePushNoRemote) {
			t.Fatalf("code=%d out=%s", c, o)
		}
		// 已配置远端名优先于被劈开的地址参数
		c, o = runPrePush(t, cwd, []string{"dirremote", "C:/Program", "Files/x.git"}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/feat", prePushZeros))
		if c != 0 || !strings.Contains(o, "1 个提交") || strings.Contains(o, prePushNoRemote) {
			t.Fatalf("code=%d out=%s", c, o)
		}
		// 非已配置远端且多于两参：失败关闭
		c, o = runPrePush(t, cwd, []string{"origin", "C:/Program", "Files/x.git"}, ppLine("refs/heads/bad", f.shaBad, "refs/heads/bad", prePushZeros))
		if c != 1 || !strings.Contains(o, prePushNoRemote) {
			t.Fatalf("code=%d out=%s", c, o)
		}
	})

	t.Run("over-150-remote-tips-fails-closed", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		var stream strings.Builder
		for i := 0; i < 160; i++ {
			fmt.Fprintf(&stream, "commit refs/heads/many/%d\ncommitter t <t@users.noreply.github.com> %d +0000\ndata 2\nm\nM 100644 inline f.txt\ndata 2\nx\n\n", i, 1700000000+i)
		}
		if _, err := ppGit(cwd, []byte(stream.String()), "fast-import", "--quiet"); err != nil {
			t.Fatal(err)
		}
		_, topic := ppOldHistory(t, cwd, f.shaBase)
		many := t.TempDir()
		if _, err := ppGit(many, nil, "init", "-q", "--bare", "-b", "main"); err != nil {
			t.Fatal(err)
		}
		if _, err := ppGit(cwd, nil, "push", "-q", many, "refs/heads/many/*:refs/heads/many/*", "refs/heads/old:refs/heads/old"); err != nil {
			t.Fatal(err)
		}
		c, o := runPrePush(t, cwd, []string{"origin", many}, ppLine("refs/heads/topic", topic, "refs/heads/topic", prePushZeros))
		if c != 1 || !strings.Contains(o, prePushNoRemote) || !strings.Contains(o, "拦 号码") {
			t.Fatalf("code=%d out=%s", c, o)
		}
	})
}

func TestPrePushMalformedObjectsRefsTagsNulAndHostileConfig(t *testing.T) {
	t.Parallel()
	f := getPrePushFixture(t)

	t.Run("malformed-lines-and-non-commit-objects", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		for _, line := range []string{
			"garbage",
			"refs/heads/feat " + f.shaFeat + " refs/heads/feat",
			"refs/heads/feat zzzz refs/heads/feat " + f.shaBase,
			"refs/heads/feat " + f.shaFeat + " refs/heads/feat nothex",
		} {
			c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, line)
			if c != 1 || !strings.Contains(o, "格式不对") {
				t.Fatalf("line=%q code=%d out=%s", line, c, o)
			}
		}
		blob, err := ppGit(cwd, nil, "rev-parse", f.shaBase+":.gitignore")
		if err != nil {
			t.Fatal(err)
		}
		tree, err := ppGit(cwd, nil, "rev-parse", f.shaBase+"^{tree}")
		if err != nil {
			t.Fatal(err)
		}
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine(blob, blob, "refs/tags/x", prePushZeros)); c != 1 || !strings.Contains(o, "是 blob") {
			t.Fatalf("blob 应红：code=%d out=%s", c, o)
		}
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine(tree, tree, "refs/tags/x", prePushZeros)); c != 1 || !strings.Contains(o, "是 tree") {
			t.Fatalf("tree 应红：code=%d out=%s", c, o)
		}
		if c, _ := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/x", strings.Repeat("2", 40), "refs/heads/x", prePushZeros)); c != 1 {
			t.Fatalf("本地不存在的对象应红：%d", c)
		}
	})

	t.Run("nul-file-and-ref-names-and-annotated-tag", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		nulContent := append([]byte("号 "+prePushFakeNumber), 0, '\n')
		nul, err := ppCommitOn(cwd, "with-nul", f.shaBase, "n.txt", nulContent)
		if err != nil {
			t.Fatal(err)
		}
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/with-nul", nul, "refs/heads/with-nul", prePushZeros)); c != 1 || !strings.Contains(o, "拦 号码") {
			t.Fatalf("含 NUL 文本应拦：code=%d out=%s", c, o)
		}
		// 分支名与 tag 名里的号码
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/feat", f.shaFeat, "refs/heads/qq_"+prePushFakeNumber, prePushZeros)); c != 1 || !strings.Contains(o, "分支名或标签名") {
			t.Fatalf("远端分支名带号应拦：code=%d out=%s", c, o)
		}
		if c, _ := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/tags/qq_"+prePushFakeNumber, f.shaFeat, "refs/tags/v9", prePushZeros)); c != 1 {
			t.Fatalf("本地 tag 名带号应拦：%d", c)
		}
		// 带标注 tag 说明里的号码
		if _, err := ppGit(cwd, nil, "tag", "-a", "-f", "tg", "-m", "号 "+prePushFakeNumber, f.shaFeat); err != nil {
			t.Fatal(err)
		}
		obj, err := ppGit(cwd, nil, "rev-parse", "tg")
		if err != nil {
			t.Fatal(err)
		}
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/tags/tg", obj, "refs/tags/tg", prePushZeros)); c != 1 || !strings.Contains(o, "标签对象") {
			t.Fatalf("带标注 tag 应拦：code=%d out=%s", c, o)
		}
	})

	t.Run("hostile-git-config-cannot-bypass", func(t *testing.T) {
		t.Parallel()
		cwd := clonePrePushRepo(t, f)
		for _, kv := range [][2]string{
			{"diff.noprefix", "true"},
			{"diff.mnemonicPrefix", "true"},
			{"log.showRoot", "false"},
			{"diff.evil.textconv", "git hash-object"},
		} {
			if _, err := ppGit(cwd, nil, "config", kv[0], kv[1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(cwd, ".git/info/attributes"), []byte("*.txt diff=evil\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ppGit(cwd, nil, "replace", f.shaBad, f.shaFeat); err != nil {
			t.Fatal(err)
		}
		emptyFileCommit, err := ppCommitOn(cwd, "emptyname", f.shaBase, "qq_"+prePushFakeNumber+".md", nil)
		if err != nil {
			t.Fatal(err)
		}
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/bad", f.shaBad, "refs/heads/bad", prePushZeros)); c != 1 || !strings.Contains(o, "拦 号码") {
			t.Fatalf("敌对配置下带号分支必须照拦：code=%d out=%s", c, o)
		}
		if c, o := runPrePush(t, cwd, []string{"origin", f.okRemote}, ppLine("refs/heads/emptyname", emptyFileCommit, "refs/heads/emptyname", prePushZeros)); c != 1 || !strings.Contains(o, "拦 号码") {
			t.Fatalf("敌对配置下空文件名带号必须照拦：code=%d out=%s", c, o)
		}
	})
}
