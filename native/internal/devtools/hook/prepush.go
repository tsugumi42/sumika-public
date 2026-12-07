package hook

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"sumika-native/internal/devtools/affected"
	"sumika-native/internal/devtools/gitrun"
	"sumika-native/internal/devtools/private"
	"sumika-native/internal/devtools/verify"
)

const (
	// MainRef 是触发整套验证的远端分支名（按小写比对）。
	MainRef       = "refs/heads/main"
	maxRemoteTips = 150
)

var (
	hexHashRe  = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
	zeroHashRe = regexp.MustCompile(`^0+$`)
)

// PushMode 表示推送钩子对单行 ref 的检查档位（ADR-398）。
type PushMode string

const (
	ModeSkip    PushMode = "skip"
	ModePrivacy PushMode = "privacy"
	ModeFull    PushMode = "full"
	ModeBad     PushMode = "bad"
)

// PushLine 是 git pre-push 标准输入里的一行（四段：本地 ref、本地提交、远端 ref、远端提交）。
type PushLine struct {
	LocalRef  string
	Local     string
	RemoteRef string
	Remote    string
	Malformed bool
}

// ParsePush 解析 git pre-push 标准输入。
func ParsePush(input string) []PushLine {
	var out []PushLine
	for _, raw := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) != 4 {
			var l PushLine
			l.Malformed = true
			if len(fields) > 0 {
				l.LocalRef = fields[0]
			}
			if len(fields) > 1 {
				l.Local = fields[1]
			}
			if len(fields) > 2 {
				l.RemoteRef = fields[2]
			}
			if len(fields) > 3 {
				l.Remote = fields[3]
			}
			out = append(out, l)
			continue
		}
		out = append(out, PushLine{
			LocalRef:  fields[0],
			Local:     fields[1],
			RemoteRef: fields[2],
			Remote:    fields[3],
		})
	}
	return out
}

// CheckPushMode 判定单行推送的检查档位：格式不对一律 bad；删远端分支 skip；推 refs/heads/main（不分大小写）full；其余 privacy。
func CheckPushMode(l PushLine) PushMode {
	if l.Malformed || l.LocalRef == "" || l.RemoteRef == "" || l.Local == "" || l.Remote == "" ||
		!hexHashRe.MatchString(l.Local) || !hexHashRe.MatchString(l.Remote) {
		return ModeBad
	}
	if zeroHashRe.MatchString(l.Local) {
		return ModeSkip
	}
	if strings.ToLower(l.RemoteRef) == MainRef {
		return ModeFull
	}
	return ModePrivacy
}

// PushScope 是某次推送要扫描的提交范围。
type PushScope struct {
	Revs  []string
	Label string
	Base  string
}

func shortSHA(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

func withNoReplaceEnv(env []string) []string {
	if env == nil {
		env = gitrun.CleanEnv()
	} else {
		env = append([]string(nil), env...)
	}
	return append(env, "GIT_NO_REPLACE_OBJECTS=1")
}

func lookupEnv(env []string, key string) string {
	val := ""
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if (runtime.GOOS == "windows" && strings.EqualFold(k, key)) || k == key {
			val = v
		}
	}
	return val
}

func gitQuery(root string, env []string, args ...string) (string, bool) {
	out, _, code, err := gitrun.RunStderr(root, env, nil, args...)
	if err != nil || code != 0 {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// ResolveTarget 从钩子参数（远端名、推送地址）解析用于 git ls-remote 的远端地址。
// 先按第一个参数问 git remote get-url --push，不是已配置远端再看第二个参数；参数多于两个且非已配置远端时返回空（失败关闭）。
func ResolveTarget(root string, env []string, args []string) string {
	if len(args) == 0 || args[0] == "" {
		return ""
	}
	name := args[0]
	if !strings.HasPrefix(name, "-") {
		if u, ok := gitQuery(root, env, "remote", "get-url", "--push", name); ok && u != "" {
			return u
		}
	}
	if len(args) == 1 {
		return name
	}
	if len(args) == 2 {
		return args[1]
	}
	return ""
}

// RemoteTips 用 git ls-remote + cat-file --batch-check 查询远端所有分支和标签指向且本地也存在的提交对象。
// 查不到、超 60 秒、或本地共有 tip 超过 maxRemoteTips 时返回 ok=false，调用方失败关闭扫描全部可达历史。
func RemoteTips(root string, env []string, target string) ([]string, bool) {
	if target == "" || strings.HasPrefix(target, "-") {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	lsEnv := append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")
	out, _, code, err := gitrun.RunContext(ctx, root, lsEnv, nil, "ls-remote", "--heads", "--tags", target)
	if err != nil || code != 0 {
		return nil, false
	}
	seenSHA := map[string]bool{}
	var shas []string
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || !hexHashRe.MatchString(f[0]) || seenSHA[f[0]] {
			continue
		}
		seenSHA[f[0]] = true
		shas = append(shas, f[0])
	}
	if len(shas) == 0 {
		return []string{}, true
	}
	var stdinBuf strings.Builder
	for _, s := range shas {
		stdinBuf.WriteString(s)
		stdinBuf.WriteString("^{commit}\n")
	}
	bout, _, bcode, berr := gitrun.RunStderr(root, env, []byte(stdinBuf.String()), "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if berr != nil || bcode != 0 {
		return nil, false
	}
	seenTip := map[string]bool{}
	var tips []string
	for _, line := range strings.Split(strings.ReplaceAll(string(bout), "\r\n", "\n"), "\n") {
		if !strings.HasSuffix(line, " commit") {
			continue
		}
		sha := strings.Fields(line)[0]
		if !seenTip[sha] {
			seenTip[sha] = true
			tips = append(tips, sha)
		}
	}
	if len(tips) > maxRemoteTips {
		return nil, false
	}
	return tips, true
}

// ScopeOf 计算某次推送需要扫描的提交范围。
func ScopeOf(root string, env []string, local, remote, target string) PushScope {
	short := shortSHA(local)
	if remote != "" && !zeroHashRe.MatchString(remote) {
		if _, ok := gitQuery(root, env, "cat-file", "-e", remote+"^{commit}"); ok {
			return PushScope{
				Revs:  []string{local, "--not", remote},
				Label: shortSHA(remote) + ".." + short,
				Base:  remote,
			}
		}
	}
	tips, ok := RemoteTips(root, env, target)
	if !ok {
		return PushScope{
			Revs:  []string{local},
			Label: "查不到远端上有什么，扫 " + short + " 的全部可达历史",
		}
	}
	if len(tips) > 0 {
		revs := make([]string, 0, len(tips)+2)
		revs = append(revs, local, "--not")
		revs = append(revs, tips...)
		return PushScope{
			Revs:  revs,
			Label: short + " 比远端多出来的提交",
		}
	}
	return PushScope{
		Revs:  []string{local},
		Label: short + " 比远端多出来的提交",
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(l); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// CheckLine 执行单行推送检查；返回 true 表示通过。
func CheckLine(root string, env []string, l PushLine, target string, stdout, stderr io.Writer) bool {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	gitEnv := withNoReplaceEnv(env)

	mode := CheckPushMode(l)
	if mode == ModeSkip {
		return true
	}
	if mode == ModeBad {
		fmt.Fprintln(stdout, "推送前检查：输入行格式不对（要四段：本地 ref、本地提交、远端 ref、远端提交），不放行")
		return false
	}

	local := l.Local
	if _, ok := gitQuery(root, gitEnv, "rev-parse", "--verify", "-q", local+"^{commit}"); !ok {
		typ, _ := gitQuery(root, gitEnv, "cat-file", "-t", local)
		if typ == "" {
			typ = "本地没有的对象"
		}
		fmt.Fprintf(stdout, "推送前检查：%s 是 %s，不是提交也剥不出提交，没法查，不放行\n", shortSHA(local), typ)
		return false
	}

	scope := ScopeOf(root, gitEnv, local, l.Remote, target)
	countArgs := append(append([]string{"rev-list", "--count"}, scope.Revs...), "--")
	nOut, nOK := gitQuery(root, gitEnv, countArgs...)
	if !nOK {
		fmt.Fprintf(stdout, "推送前检查：%s，git 数不出提交，没法查，不放行\n", scope.Label)
		return false
	}

	var files []string
	if scope.Base != "" {
		if diffOut, ok := gitQuery(root, gitEnv, "diff", "--name-only", "--no-renames", scope.Base, local); ok {
			files = nonEmptyLines(diffOut)
		}
	}
	fileNote := ""
	if scope.Base != "" {
		fileNote = fmt.Sprintf("、%d 个文件", len(files))
	}
	fmt.Fprintf(stdout, "推送前检查：%s，%s 个提交%s\n", scope.Label, nOut, fileNote)

	// 进程内直调 private.Run：同时把本地/远端 ref 名与带标注 tag 对象文本送去扫描（日志中绝不打印 --line 文本与 target 地址）
	privArgs := []string{"--line", l.LocalRef, "--line", l.RemoteRef}
	if typ, ok := gitQuery(root, gitEnv, "cat-file", "-t", local); ok && typ == "tag" {
		privArgs = append(privArgs, "--tag", local)
	}
	privArgs = append(privArgs, "--range")
	privArgs = append(privArgs, scope.Revs...)

	t0 := time.Now()
	privCode := private.Run(privArgs, root, stdout, stderr)
	state := "红"
	if privCode == 0 {
		state = "过"
	}
	fmt.Fprintf(stdout, "  %s（退出码 %d，%.1f 秒）：sumika-dev check private --range %s\n",
		state, privCode, time.Since(t0).Seconds(), strings.Join(scope.Revs, " "))
	ok := privCode == 0

	if mode == ModePrivacy {
		fmt.Fprintln(stdout, "远端 ref 不是 main：只扫隐私，Go 测试交给 GitHub 检查（ADR-398）")
		return ok
	}

	if scope.Base == "" {
		lsOut, lsOK := gitQuery(root, gitEnv, "ls-tree", "-r", "--name-only", local)
		if !lsOK {
			fmt.Fprintf(stdout, "%s 的文件清单读不出来，没法挑检查，不放行\n", shortSHA(local))
			return false
		}
		files = nonEmptyLines(lsOut)
		fmt.Fprintf(stdout, "没有可比的远端提交，挑检查的文件清单按整棵树（%d 个文件）\n", len(files))
	}

	pushFull := lookupEnv(gitEnv, "SUMIKA_PUSH_FULL") == "1"
	if !pushFull && !affected.HasGoImpact(files) {
		fmt.Fprintln(stdout, "Go：没有 Go 改动，跳过 vet、test、archcheck")
		return ok
	}

	goEnv := verify.GoEnv(root, gitrun.CleanEnv())
	graph, err := affected.ReadGraph(filepath.Join(root, "native"), goEnv)
	if err != nil {
		fmt.Fprintf(stdout, "推送前检查出错，不放行：%v\n", err)
		return false
	}
	all := graph.Pkgs
	var picked affected.Result
	var pkgs []string
	if pushFull {
		picked = affected.Result{Full: true}
		pkgs = all
		fmt.Fprintf(stdout, "Go：整套 %d 个包\n", len(pkgs))
	} else {
		picked = affected.Pick(files, graph)
		if picked.Full {
			pkgs = all
			fmt.Fprintf(stdout, "Go：整套 %d 个包\n", len(pkgs))
		} else {
			pkgs = picked.Pkgs
			fmt.Fprintf(stdout, "Go：%s，合计 %d 个包（共 %d 个）\n", affected.DescribePick(picked), len(pkgs), len(all))
		}
	}

	mygo := verify.VerifyMygo(root, files, goEnv, verify.MygoOptions{Commit: local, By: "pre-push"}, stdout, stderr)
	if mygo != nil && !mygo.OK {
		ok = false
	}
	if len(pkgs) > 0 && (mygo == nil || mygo.OK) {
		tree, err := verify.GoTree(root, local, gitEnv)
		if err != nil {
			fmt.Fprintf(stdout, "推送前检查出错，不放行：%v\n", err)
			return false
		}
		rp, err := verify.RecordPath(root, gitEnv)
		if err != nil {
			fmt.Fprintf(stdout, "推送前检查出错，不放行：%v\n", err)
			return false
		}
		records := verify.LoadVerified(rp)
		goFP, err := verify.GoFingerprint(filepath.Join(root, "native"), goEnv)
		if err != nil {
			fmt.Fprintf(stdout, "推送前检查出错，不放行：%v\n", err)
			return false
		}
		need := verify.Uncovered(records, tree, goFP, pkgs, pushFull)
		var seen []string
		for _, r := range records {
			if r.Tree == tree && r.Go == goFP && !(pushFull && r.Short) {
				tag := ""
				if r.Short {
					tag = "，-short"
				}
				seen = append(seen, fmt.Sprintf("%s %s%s", r.By, verify.When(r.At), tag))
			}
		}
		if len(need) == 0 {
			fmt.Fprintf(stdout, "  这 %d 个包已在同一份代码、同一套 go 上验过（%s），不再跑\n", len(pkgs), strings.Join(seen, "；"))
		} else {
			if len(need) < len(pkgs) {
				fmt.Fprintf(stdout, "  其中 %d 个已在同一份代码上验过（%s），跑剩下的 %d 个\n", len(pkgs)-len(need), strings.Join(seen, "；"), len(need))
			}
			vr := verify.Verify(root, need, tree, local, "pre-push", goEnv, !pushFull, mygo, verify.VerifyOptions{}, stdout, stderr)
			ok = vr.OK && ok
		}
	}
	return ok
}

// PrePushWithInput 执行完整的 pre-push 检查，输入流与环境变量显式注入便于并行单测。
func PrePushWithInput(args []string, root string, env []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	data, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "推送前检查读标准输入失败：%v\n", err)
		return 1
	}
	gitEnv := withNoReplaceEnv(env)
	target := ResolveTarget(root, gitEnv, args)
	ok := true
	for _, l := range ParsePush(string(data)) {
		if !CheckLine(root, gitEnv, l, target, stdout, stderr) {
			ok = false
		}
	}
	if !ok {
		fmt.Fprintln(stdout, "有检查红了，没推。改好再推，不用 --no-verify 绕过（规格-提交前检查 第四节）。")
		return 1
	}
	return 0
}

// PrePush 是 sumika-dev hook pre-push [remoteName] [remoteURL] 的 CLI 入口。
func PrePush(args []string, root string, stdout, stderr io.Writer) int {
	return PrePushWithInput(args, root, os.Environ(), os.Stdin, stdout, stderr)
}
