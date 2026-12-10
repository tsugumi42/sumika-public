// Package verify 实现受影响 Go 包验证与结果复用记录（sumika-dev verify，ADR-223、ADR-225、ADR-362）。
// 合并前手动运行或推送钩子（hook pre-push）共用本包：在同一份 Go 相关代码树和同一套 Go 工具链上
// 验过的包记入 git 公共目录下的 sumika-go-verified.json，后续推送不再重复跑。
package verify

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sumika-native/internal/devtools/affected"
	"sumika-native/internal/devtools/gitrun"
	"sumika-native/internal/devtools/runlow"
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

// WatchPaths 是 Go 测试会读取或决定测试执行方式的路径集合：
// GoTree 对它们在某提交里的 ls-tree 对象号取哈希，Dirty 检查它们在工作区是否干净。
var WatchPaths = []string{
	"native",
	"prompts",
	"characters",
	affected.ExampleFile,
	".github/workflows/race.yml",
	"testdata/shared",
	".githooks/pre-push",
}

const (
	// KeepRecords 是验证记录保留的最近条数上限。
	KeepRecords = 200
	// PackageBudgetSeconds 是单个包测试耗时预算（规范-测试耗时），超出只提醒不判红。
	PackageBudgetSeconds = 60
)

// Verified 是一条包验证通过记录，对应 sumika-go-verified.json 的数组元素。
type Verified struct {
	Tree    string   `json:"tree"`
	Commit  string   `json:"commit"`
	Pkgs    []string `json:"pkgs"`
	Go      string   `json:"go"`
	At      string   `json:"at"`
	Seconds int      `json:"seconds"`
	By      string   `json:"by"`
	Short   bool     `json:"short,omitempty"`
}

// StepRecord 是一条步骤验证记录（如 mygo vet），对应 sumika-steps-verified.json。
type StepRecord struct {
	Tree string `json:"tree"`
	Bun  string `json:"bun"` // 历史字段名沿用，mygo vet 存入 Go 指纹
	Step string `json:"step"`
	At   string `json:"at"`
	By   string `json:"by"`
}

// RunResult 是单步检查的执行结果。
type RunResult struct {
	OK      bool
	Seconds float64
	Out     string
}

// VerifyResult 是 Verify（vet + test + 记录）的总结果。
type VerifyResult struct {
	OK       bool
	Recorded bool
	Passed   []string
	Vet      RunResult
	Test     RunResult
}

// Args 是 verify 子命令解析后的参数。
type Args struct {
	Full bool
	Base string
	By   string
}

// ParseArgs 解析 sumika-dev verify [--full] [--by <name>] [base]。
func ParseArgs(args []string) (Args, error) {
	out := Args{Base: "main", By: "go-verify"}
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--full":
			out.Full = true
		case a == "--by":
			i++
			if i >= len(args) || args[i] == "" || strings.HasPrefix(args[i], "--") {
				return Args{}, fmt.Errorf("--by 后面要跟名字")
			}
			out.By = args[i]
		case strings.HasPrefix(a, "--by="):
			v := strings.TrimPrefix(a, "--by=")
			if v == "" {
				return Args{}, fmt.Errorf("--by 后面要跟名字")
			}
			out.By = v
		case strings.HasPrefix(a, "--"):
			continue
		default:
			positional = append(positional, a)
		}
	}
	if len(positional) > 0 {
		out.Base = positional[0]
	}
	return out, nil
}

// GoTree 计算 commit 上 WatchPaths 的 git ls-tree 输出的 SHA-1 十六进制指纹。
func GoTree(root, commit string, env []string) (string, error) {
	args := append([]string{"ls-tree", commit, "--"}, WatchPaths...)
	out, errOut, code, err := gitrun.RunStderr(root, env, nil, args...)
	if err != nil {
		return "", fmt.Errorf("git ls-tree %s：%w", commit, err)
	}
	if code != 0 {
		return "", fmt.Errorf("git ls-tree %s：%s", commit, strings.TrimSpace(string(errOut)))
	}
	sum := sha1.Sum(out)
	return hex.EncodeToString(sum[:]), nil
}

// Dirty 返回工作区中 WatchPaths 下的未提交改动（含未跟踪文件）。
func Dirty(root string, env []string) (string, error) {
	args := append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, WatchPaths...)
	out, errOut, code, err := gitrun.RunStderr(root, env, nil, args...)
	if err != nil {
		return "", fmt.Errorf("git status：%w", err)
	}
	if code != 0 {
		return "", fmt.Errorf("git status：%s", strings.TrimSpace(string(errOut)))
	}
	return strings.TrimSpace(string(out)), nil
}

// WorktreeIs 判断当前工作区在 WatchPaths 上是否与 tree 完全一致且无未提交改动。
func WorktreeIs(root, tree string, env []string) bool {
	headTree, err := GoTree(root, "HEAD", env)
	if err != nil || headTree != tree {
		return false
	}
	d, err := Dirty(root, env)
	return err == nil && d == ""
}

// GoEnv 去掉 git 调钩子时插到 PATH 最前面的 libexec/git-core，使钩子与终端看到同一份 PATH。
func GoEnv(root string, baseEnv []string) []string {
	if baseEnv == nil {
		baseEnv = gitrun.CleanEnv()
	} else {
		baseEnv = append([]string(nil), baseEnv...)
	}
	out, _, code, err := gitrun.RunStderr(root, baseEnv, nil, "--exec-path")
	if err != nil || code != 0 {
		return baseEnv
	}
	norm := func(p string) string {
		s := strings.ReplaceAll(p, `\`, "/")
		s = strings.TrimRight(s, "/")
		return strings.ToLower(s)
	}
	execPath := norm(strings.TrimSpace(string(out)))
	if execPath == "" {
		return baseEnv
	}
	sep := string(filepath.ListSeparator)
	for i, kv := range baseEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !strings.EqualFold(k, "PATH") {
			continue
		}
		parts := strings.Split(v, sep)
		for len(parts) > 1 && norm(parts[0]) == execPath {
			parts = parts[1:]
		}
		baseEnv[i] = k + "=" + strings.Join(parts, sep)
		break
	}
	return baseEnv
}

// GoFingerprint 读取会影响测试编译结果的一组 go env 字段并拼成指纹串。
func GoFingerprint(nativeDir string, env []string) (string, error) {
	if env == nil {
		env = gitrun.CleanEnv()
	}
	cmd := exec.Command(goProgram(), "env", "GOVERSION", "GOOS", "GOARCH", "GOFLAGS", "CGO_ENABLED", "GOEXPERIMENT")
	cmd.Dir = nativeDir
	cmd.Env = env
	var so, se bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &se
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("go env：%s", strings.TrimSpace(se.String()))
	}
	raw := strings.ReplaceAll(strings.TrimSpace(so.String()), "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	return strings.Join(lines, "|"), nil
}

func envLookup(env []string, key string) string {
	if env == nil {
		return os.Getenv(key)
	}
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

func gitCommonDir(root string, env []string) (string, error) {
	out, errOut, code, err := gitrun.RunStderr(root, env, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("git rev-parse --git-common-dir：%s", strings.TrimSpace(string(errOut)))
	}
	return strings.TrimSpace(string(out)), nil
}

// RecordPath 返回验证记录文件路径（优先 SUMIKA_GO_VERIFIED，默认 <git-common-dir>/sumika-go-verified.json）。
func RecordPath(root string, env []string) (string, error) {
	if v := envLookup(env, "SUMIKA_GO_VERIFIED"); v != "" {
		return v, nil
	}
	common, err := gitCommonDir(root, env)
	if err != nil {
		return "", err
	}
	return filepath.Join(common, "sumika-go-verified.json"), nil
}

// LoadVerified 读取验证记录；文件不存在或格式损坏时返回空切片（宁可多跑，绝不少跑）。
func LoadVerified(path string) []Verified {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil
	}
	var out []Verified
	for _, item := range raw {
		var r Verified
		if err := json.Unmarshal(item, &r); err != nil {
			continue
		}
		if r.Tree == "" || r.Go == "" || r.Pkgs == nil {
			continue
		}
		out = append(out, r)
	}
	return out
}

func writeJSONAtomic(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.%d.tmp", path, os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return err
	}
	var renameErr error
	for i := 1; i <= 8; i++ {
		renameErr = os.Rename(tmp, path)
		if renameErr == nil {
			return nil
		}
		time.Sleep(time.Duration(25*i) * time.Millisecond)
	}
	// Windows 上目标文件被安全软件短暂占用时退回直接写；写坏时读取端会按未验过处理
	_ = os.Remove(tmp)
	return os.WriteFile(path, body, 0o644)
}

// AddVerified 追加一条验证记录并截断保留最近 KeepRecords 条；失败仅提醒，返回 false。
func AddVerified(r Verified, path string, stdout io.Writer) bool {
	all := append(LoadVerified(path), r)
	if len(all) > KeepRecords {
		all = all[len(all)-KeepRecords:]
	}
	body, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		if stdout != nil {
			fmt.Fprintf(stdout, "  没记下验证记录（%v），下次会再跑一遍\n", err)
		}
		return false
	}
	if err := writeJSONAtomic(path, body); err != nil {
		if stdout != nil {
			fmt.Fprintf(stdout, "  没记下验证记录（%v），下次会再跑一遍\n", err)
		}
		return false
	}
	return true
}

// StepRecordPath 返回步骤记录路径（优先 SUMIKA_STEPS_VERIFIED，默认 <git-common-dir>/sumika-steps-verified.json）。
func StepRecordPath(root string, env []string) (string, error) {
	if v := envLookup(env, "SUMIKA_STEPS_VERIFIED"); v != "" {
		return v, nil
	}
	common, err := gitCommonDir(root, env)
	if err != nil {
		return "", err
	}
	return filepath.Join(common, "sumika-steps-verified.json"), nil
}

// LoadStepRecords 读取步骤记录。
func LoadStepRecords(path string) []StepRecord {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw []StepRecord
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil
	}
	var out []StepRecord
	for _, r := range raw {
		if r.Tree != "" && r.Step != "" && r.Bun != "" {
			out = append(out, r)
		}
	}
	return out
}

// AddStepRecord 写入步骤记录（去重同 tree+step+bun，最多留 KeepRecords 条）。
func AddStepRecord(r StepRecord, path string) {
	prev := LoadStepRecords(path)
	all := make([]StepRecord, 0, len(prev)+1)
	all = append(all, r)
	for _, x := range prev {
		if x.Tree == r.Tree && x.Step == r.Step && x.Bun == r.Bun {
			continue
		}
		all = append(all, x)
		if len(all) >= KeepRecords {
			break
		}
	}
	body, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		return
	}
	_ = writeJSONAtomic(path, body)
}

// CleanTree 在工作区恰好等于 commit 且已跟踪与受监控未跟踪路径都干净时返回 tree 对象号，否则返回空串。
func CleanTree(root, commit string, env []string) string {
	if commit == "" {
		commit = "HEAD"
	}
	tOut, _, tCode, tErr := gitrun.RunStderr(root, env, nil, "rev-parse", commit+"^{tree}")
	hOut, _, hCode, hErr := gitrun.RunStderr(root, env, nil, "rev-parse", "HEAD^{tree}")
	if tErr != nil || tCode != 0 || hErr != nil || hCode != 0 {
		return ""
	}
	tree := strings.TrimSpace(string(tOut))
	head := strings.TrimSpace(string(hOut))
	if tree == "" || tree != head {
		return ""
	}
	d1, _, c1, e1 := gitrun.RunStderr(root, env, nil, "status", "--porcelain", "--untracked-files=no")
	d2, _, c2, e2 := gitrun.RunStderr(root, env, nil, "ls-files", "--others", "--exclude-standard", "--", "native", "testdata/shared")
	if e1 != nil || c1 != 0 || e2 != nil || c2 != 0 {
		return ""
	}
	if strings.TrimSpace(string(d1)) != "" || strings.TrimSpace(string(d2)) != "" {
		return ""
	}
	return tree
}

// MygoScope 计算 mygo vet 关心的树作用域键（native/ 的树对象号）。
func MygoScope(root, tree string, env []string) string {
	if _, _, code, err := gitrun.RunStderr(root, env, nil, "rev-parse", "--verify", "-q", tree+"^{tree}"); err != nil || code != 0 {
		return tree
	}
	out, _, code, err := gitrun.RunStderr(root, env, nil, "rev-parse", "--verify", "-q", tree+":native")
	id := "-"
	if err == nil && code == 0 {
		id = strings.TrimSpace(string(out))
	}
	sum := sha1.Sum([]byte("mygo vet|native=" + id))
	return "scope:" + hex.EncodeToString(sum[:])
}

// When 将记录里的 UTC RFC3339 时间格式化为本机 MM-DD HH:MM。
func When(iso string) string {
	t, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		t, err = time.Parse(time.RFC3339, iso)
		if err != nil {
			return iso
		}
	}
	return t.Local().Format("01-02 15:04")
}

// Uncovered 返回 pkgs 中尚未在 (tree, goFP) 上验过的包；full=true 时不认 short=true 的记录。
func Uncovered(records []Verified, tree, goFP string, pkgs []string, full bool) []string {
	done := map[string]bool{}
	for _, r := range records {
		if r.Tree == tree && r.Go == goFP && !(full && r.Short) {
			for _, p := range r.Pkgs {
				done[p] = true
			}
		}
	}
	var out []string
	for _, p := range pkgs {
		if !done[p] {
			out = append(out, p)
		}
	}
	return out
}

var (
	passedLineRe = regexp.MustCompile(`^(?:ok|\?)\s+(\S+)`)
	overBudgetRe = regexp.MustCompile(`(?m)^ok\s+(\S+)\s+([\d.]+)s`)
	mygoRootGoRe = regexp.MustCompile(`^native/[^/]+\.go$`)
	goModSumRe   = regexp.MustCompile(`^native/go\.(mod|sum)$`)
	SlowPkgRe    = regexp.MustCompile(`(^|/)sumika-native(/internal/app)?$`)
)

// PassedPkgs 从 go test 标准输出中认出本次通过的包（ok 或 ? [no test files]），只保留 pkgs 里的。
func PassedPkgs(out string, pkgs []string) []string {
	ok := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if m := passedLineRe.FindStringSubmatch(line); m != nil {
			ok[m[1]] = true
		}
	}
	var res []string
	for _, p := range pkgs {
		if ok[p] {
			res = append(res, p)
		}
	}
	return res
}

// NeedsMygoVet 判断改动是否涉及根包原生界面非测试源码或 go.mod / go.sum。
func NeedsMygoVet(files []string) bool {
	for _, f := range files {
		if (mygoRootGoRe.MatchString(f) && !strings.HasSuffix(f, "_test.go")) || goModSumRe.MatchString(f) {
			return true
		}
	}
	return false
}

// SplitSlow 把最慢的根包与 internal/app 与其它包分开，避免高负载争抢。
func SplitSlow(pkgs []string) (slow, rest []string) {
	for _, p := range pkgs {
		if SlowPkgRe.MatchString(p) {
			slow = append(slow, p)
		} else {
			rest = append(rest, p)
		}
	}
	return slow, rest
}

// OverBudget 从 go test 输出里挑出超过单包耗时预算（PackageBudgetSeconds）的包。
func OverBudget(out string) []string {
	var res []string
	for _, m := range overBudgetRe.FindAllStringSubmatch(out, -1) {
		sec, err := strconv.ParseFloat(m[2], 64)
		if err == nil && sec > PackageBudgetSeconds {
			res = append(res, fmt.Sprintf("%s %.0f 秒", m[1], math.Round(sec)))
		}
	}
	return res
}

type syncWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// RunLow 在 native/ 下以 verify 档低优先级执行一条命令，返回结果与耗时。
func RunLow(root, label string, cmd []string, env []string, capture bool, stdout, stderr io.Writer) RunResult {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	start := time.Now()
	var buf bytes.Buffer
	outW := stdout
	errW := stderr
	if capture {
		if stdout == stderr {
			mu := &sync.Mutex{}
			shared := &syncWriter{mu: mu, w: stdout}
			outW = io.MultiWriter(shared, &buf)
			errW = shared
		} else {
			outW = io.MultiWriter(stdout, &buf)
		}
	}
	code := runlow.Exec(runlow.Options{
		Args:   cmd,
		Dir:    filepath.Join(root, "native"),
		Env:    env,
		Stdout: outW,
		Stderr: errW,
		Lane:   "verify",
	})
	sec := time.Since(start).Seconds()
	state := "红"
	if code == 0 {
		state = "过"
	}
	fmt.Fprintf(stdout, "  %s（退出码 %d，%.1f 秒）：%s\n", state, code, sec, label)
	return RunResult{OK: code == 0, Seconds: sec, Out: buf.String()}
}

// MygoOptions 是 VerifyMygo 的可选配置（Commit/By/Records/Run）。
type MygoOptions struct {
	Commit  string
	By      string
	Records string
	Run     func() RunResult
}

// VerifyMygo 在需要时执行 go tool mygo vet .，命中同树同 Go 指纹记录则跳过。
func VerifyMygo(root string, files []string, env []string, opt MygoOptions, stdout, stderr io.Writer) *RunResult {
	if !NeedsMygoVet(files) {
		return nil
	}
	if opt.Run == nil {
		if modBytes, err := os.ReadFile(filepath.Join(root, "native", "go.mod")); err == nil && !bytes.Contains(modBytes, []byte("github.com/egoist/mygo")) {
			return nil
		}
	}
	if stdout == nil {
		stdout = io.Discard
	}
	tree := ""
	if opt.Commit != "" && envLookup(env, "SUMIKA_PUSH_FULL") != "1" {
		tree = CleanTree(root, opt.Commit, env)
	}
	key := ""
	if tree != "" {
		key = MygoScope(root, tree, env)
	}
	goFP, err := GoFingerprint(filepath.Join(root, "native"), env)
	if err != nil {
		fmt.Fprintf(stderr, "mygo vet 读 Go 指纹失败：%v\n", err)
		return &RunResult{OK: false}
	}
	recPath := opt.Records
	if recPath == "" {
		recPath, _ = StepRecordPath(root, env)
	}
	if key != "" && recPath != "" {
		for _, r := range LoadStepRecords(recPath) {
			if r.Tree == key && r.Step == "mygo vet" && r.Bun == goFP {
				fmt.Fprintf(stdout, "  过（0.0 秒）：mygo vet：这份代码已验过（%s，%s），不再跑\n", r.By, When(r.At))
				return &RunResult{OK: true}
			}
		}
	}
	var r RunResult
	if opt.Run != nil {
		r = opt.Run()
	} else {
		r = RunLow(root, "mygo vet 原生界面寿命", []string{goProgram(), "tool", "mygo", "vet", "."}, env, false, stdout, stderr)
	}
	if r.OK && key != "" && recPath != "" {
		by := opt.By
		if by == "" {
			by = "?"
		}
		AddStepRecord(StepRecord{
			Tree: key,
			Bun:  goFP,
			Step: "mygo vet",
			At:   time.Now().UTC().Format(time.RFC3339),
			By:   by,
		}, recPath)
	}
	return &r
}

func runTests(root string, pkgs, flags []string, short bool, env []string, stdout, stderr io.Writer) RunResult {
	shortStr := ""
	if short {
		shortStr = "-short "
	}
	label := func(n int, what string) string {
		return fmt.Sprintf("go test %s-count=1 -timeout=20m %d 个包%s", shortStr, n, what)
	}
	var slow, rest []string
	if short {
		slow, rest = SplitSlow(pkgs)
	} else {
		rest = pkgs
	}
	first := RunResult{OK: true}
	if len(rest) > 0 {
		cmd := append(append([]string{goProgram(), "test"}, flags...), rest...)
		first = RunLow(root, label(len(rest), ""), cmd, env, true, stdout, stderr)
	}
	second := RunResult{OK: true}
	if len(slow) > 0 {
		// 最慢的包（根包、internal/app）与其它包隔离，按 -p 1 逐个跑，包内 t.Parallel 照常并行
		cmd := append(append([]string{goProgram(), "test"}, flags...), "-p", "1")
		cmd = append(cmd, slow...)
		second = RunLow(root, label(len(slow), "（最慢的几个，隔离单跑）"), cmd, env, true, stdout, stderr)
	}
	combined := first.Out + second.Out
	if over := OverBudget(combined); len(over) > 0 {
		fmt.Fprintf(stdout, "  提醒：这些包超过 %d 秒（规范-测试耗时）：%s\n", PackageBudgetSeconds, strings.Join(over, "，"))
	}
	return RunResult{
		OK:      first.OK && second.OK,
		Seconds: first.Seconds + second.Seconds,
		Out:     combined,
	}
}

// VerifyOptions 允许测试替换真实测试执行与记录写入。
type VerifyOptions struct {
	Test *RunResult
	Add  func(Verified) bool
}

// Verify 先 vet 整个模块再跑受影响包测试；vet 过了才记录通过的包，工作区全程未变才写入记录。
func Verify(root string, pkgs []string, tree, commit, by string, env []string, short bool, checkedVet *RunResult, opts VerifyOptions, stdout, stderr io.Writer) VerifyResult {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	goFP, err := GoFingerprint(filepath.Join(root, "native"), env)
	if err != nil {
		fmt.Fprintf(stderr, "错误：%v\n", err)
		return VerifyResult{OK: false}
	}
	before := WorktreeIs(root, tree, env)
	var vet RunResult
	if checkedVet != nil {
		vet = *checkedVet
	} else {
		vet = RunLow(root, "go vet 整个模块", []string{goProgram(), "vet", "./..."}, env, false, stdout, stderr)
	}
	var flags []string
	if short {
		flags = []string{"-short", "-count=1", "-timeout=20m", "-vet=off"}
	} else {
		flags = []string{"-count=1", "-timeout=20m", "-vet=off"}
	}
	var testRes RunResult
	if vet.OK {
		if opts.Test != nil {
			testRes = *opts.Test
		} else {
			testRes = runTests(root, pkgs, flags, short, env, stdout, stderr)
		}
	}
	var passed []string
	if vet.OK {
		if testRes.OK {
			passed = append([]string(nil), pkgs...)
		} else {
			passed = PassedPkgs(testRes.Out, pkgs)
		}
	}
	same := before && WorktreeIs(root, tree, env)
	recorded := false
	if len(passed) > 0 && same {
		rec := Verified{
			Tree:    tree,
			Commit:  commit,
			Pkgs:    passed,
			Go:      goFP,
			At:      time.Now().UTC().Format(time.RFC3339),
			Seconds: int(math.Round(vet.Seconds + testRes.Seconds)),
			By:      by,
			Short:   short,
		}
		if opts.Add != nil {
			recorded = opts.Add(rec)
		} else if rp, err := RecordPath(root, env); err == nil {
			recorded = AddVerified(rec, rp, stdout)
		}
	}
	if len(passed) > 0 && !same {
		fmt.Fprintln(stdout, "  没记：跑的时候工作区不是这份代码（或中途变过），下次会再跑")
	}
	return VerifyResult{
		OK:       vet.OK && testRes.OK,
		Recorded: recorded,
		Passed:   passed,
		Vet:      vet,
		Test:     testRes,
	}
}

// Run 是 sumika-dev verify [--full] [--by <name>] [base] 的 CLI 入口。
func Run(args []string, root string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "-h" || a == "-help" || a == "--help" {
			fmt.Fprintln(stdout, "用法：sumika-dev verify [--full] [--by <名字>] [基准分支，默认 main]")
			return 0
		}
	}
	opts, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintln(stdout, err.Error())
		return 2
	}
	env := GoEnv(root, gitrun.CleanEnv())
	commitOut, errOut, code, err := gitrun.RunStderr(root, env, nil, "rev-parse", "HEAD")
	if err != nil || code != 0 {
		fmt.Fprintf(stderr, "错误：读 HEAD 失败：%v %s\n", err, strings.TrimSpace(string(errOut)))
		return 2
	}
	commit := strings.TrimSpace(string(commitOut))

	dirty, err := Dirty(root, env)
	if err != nil {
		fmt.Fprintln(stderr, "错误：", err)
		return 2
	}
	if dirty != "" {
		fmt.Fprintf(stdout, "工作区里有 Go 测试会读到、还没提交的改动，测出来的不是 HEAD 的代码。先提交再跑：\n%s\n", dirty)
		return 2
	}

	tree, err := GoTree(root, "HEAD", env)
	if err != nil {
		fmt.Fprintln(stderr, "错误：", err)
		return 2
	}

	var files []string
	if opts.Full {
		files = []string{"native/go.mod"}
	} else {
		mbOut, _, mbCode, mbErr := gitrun.RunStderr(root, env, nil, "merge-base", opts.Base, "HEAD")
		mb := strings.TrimSpace(string(mbOut))
		if mbErr != nil || mbCode != 0 || mb == "" {
			fmt.Fprintf(stdout, "找不到 %s 和 HEAD 的共同祖先\n", opts.Base)
			return 2
		}
		diffOut, _, dCode, dErr := gitrun.RunStderr(root, env, nil, "diff", "--name-only", "--no-renames", mb, "HEAD")
		if dErr != nil || dCode != 0 {
			fmt.Fprintln(stderr, "错误：读取改动文件列表失败")
			return 2
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(diffOut), "\r\n", "\n"), "\n") {
			if s := strings.TrimSpace(line); s != "" {
				files = append(files, s)
			}
		}
	}

	if !opts.Full && !affected.HasGoImpact(files) {
		fmt.Fprintln(stdout, "合并说明可以写：没有 Go 改动，跳过 Go 的 vet、test、archcheck")
		return 0
	}

	graph, err := affected.ReadGraph(filepath.Join(root, "native"), env)
	if err != nil {
		fmt.Fprintln(stderr, "错误：", err)
		return 1
	}
	all := graph.Pkgs
	pkgs := all
	why := "整套的 "
	chosen := "整套"
	if !opts.Full {
		r := affected.Pick(files, graph)
		chosen = affected.DescribePick(r)
		if !r.Full {
			pkgs = r.Pkgs
			why = fmt.Sprintf("%s 以来 %d 个文件，%s，合计 ", opts.Base, len(files), chosen)
		} else {
			why = fmt.Sprintf("整套（%s 以来改了会被很多测试读到的文件）的 ", opts.Base)
		}
	}

	mygo := VerifyMygo(root, files, env, MygoOptions{Commit: commit, By: opts.By}, stdout, stderr)
	if mygo != nil && !mygo.OK {
		return 1
	}

	if len(pkgs) == 0 {
		fmt.Fprintln(stdout, "合并说明可以写：没有要测的 Go 包")
		return 0
	}

	rp, err := RecordPath(root, env)
	if err != nil {
		fmt.Fprintln(stderr, "错误：", err)
		return 1
	}
	goFP, err := GoFingerprint(filepath.Join(root, "native"), env)
	if err != nil {
		fmt.Fprintln(stderr, "错误：", err)
		return 1
	}
	need := Uncovered(LoadVerified(rp), tree, goFP, pkgs, opts.Full)
	shortHead := commit
	if len(shortHead) > 8 {
		shortHead = shortHead[:8]
	}
	reuseNote := ""
	if len(need) < len(pkgs) {
		reuseNote = fmt.Sprintf("，其中 %d 个已在这份代码上验过，跑剩下的 %d 个", len(pkgs)-len(need), len(need))
	}
	fmt.Fprintf(stdout, "Go 验证：%s，%s%d 个包（共 %d 个）%s\n", shortHead, why, len(pkgs), len(all), reuseNote)

	shortFlag := "-short "
	if opts.Full {
		shortFlag = ""
	}
	if len(need) == 0 {
		fmt.Fprintf(stdout, "都验过了。合并说明可以写：go vet、go test %s-count=1 %d 个包都过（%s 的记录；挑包：%s）\n", shortFlag, len(pkgs), opts.By, chosen)
		return 0
	}

	r := Verify(root, need, tree, commit, opts.By, env, !opts.Full, mygo, VerifyOptions{}, stdout, stderr)
	var failed []string
	for _, p := range need {
		if !slices.Contains(r.Passed, p) {
			failed = append(failed, strings.TrimPrefix(p, affected.Module+"/"))
		}
	}
	if r.OK {
		lead := "没记下。"
		if r.Recorded {
			lead = "记下了。"
		}
		prevNote := ""
		if len(need) < len(pkgs) {
			prevNote = fmt.Sprintf("；另 %d 个包之前已验过", len(pkgs)-len(need))
		}
		fmt.Fprintf(stdout, "%s合并说明可以写：go vet 整个模块退出码 0（%.0f 秒），go test %s-count=1 %d 个包退出码 0（%.0f 秒）%s；挑包：%s\n",
			lead, r.Vet.Seconds, shortFlag, len(need), r.Test.Seconds, prevNote, chosen)
		return 0
	}
	passNote := ""
	if len(r.Passed) > 0 {
		recWord := "没记下"
		if r.Recorded {
			recWord = "已记下"
		}
		passNote = fmt.Sprintf("过了的 %d 个%s，", len(r.Passed), recWord)
	}
	fmt.Fprintf(stdout, "有检查红了。%s没过的 %d 个：%s。改好或机器闲下来再跑一遍，只会跑没过的\n", passNote, len(failed), strings.Join(failed, "、"))
	return 1
}
