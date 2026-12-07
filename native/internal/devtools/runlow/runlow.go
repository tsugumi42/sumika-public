// Package runlow 提供 sumika-dev run-low 与 sumika-dev slot：
// 全机两档测试名额（dev / verify）、最低优先级拉起、Windows 作业对象内存上限与级联强杀、
// 防孤儿父进程监听，以及 go test 未显式指定 -p / -parallel 时的并发乘积调优。
package runlow

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

const (
	// DefaultProcMemGB 是单进程默认提交内存上限（GB）。
	DefaultProcMemGB = 8.0
	// DefaultJobMemGB 是整串作业默认提交内存上限（GB）。
	DefaultJobMemGB = 24.0
)

const usage = `用法：
  sumika-dev run-low [--] <命令> [参数…]
  sumika-dev slot [--] <命令> [参数…]

说明：
  以最低优先级（Windows Idle）运行命令、透传退出码；在 Windows 上用作业对象防孤儿并限制内存，
  运行 go test 时按 SUMIKA_TEST_LANE（dev | verify，默认 dev）抢全机名额并自动调优 -p / -parallel。

环境变量：
  SUMIKA_TEST_LANE=dev|verify          名额档位（默认 dev）
  SUMIKA_TEST_PROC_MEM_GB=<数|0>       单进程内存上限 GB（默认 8，0 不设）
  SUMIKA_TEST_JOB_MEM_GB=<数|0>        整串作业内存上限 GB（默认 24，0 不设）
  SUMIKA_MEM_GB=<数|0>                 单进程内存上限简写（未设 SUMIKA_TEST_PROC_MEM_GB 时生效）
  SUMIKA_SLOT_HELD=<档位列表>          已持有的名额（逗号分隔），子进程不再重抢
  SUMIKA_SLOT_NS=<后缀>                测试隔离名额命名空间（仅字母数字横线，1～40 字符）
`

var slotNSRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,40}$`)

// Options 是进程内调用 runlow 的参数。
type Options struct {
	Args      []string  // 命令与参数（可选以 "--" 开头）
	Dir       string    // 工作目录；空表示继承当前目录
	Env       []string  // 环境变量；nil 表示继承 os.Environ()
	Stdin     io.Reader // 标准输入
	Stdout    io.Writer // 标准输出
	Stderr    io.Writer // 标准错误
	Lane      string    // 可选覆盖 SUMIKA_TEST_LANE（如 verify）；空则读环境或默认 dev
	NumCPU    int       // 可选覆盖 CPU 核数（测试用）；<=0 用 runtime.NumCPU()
	ForceSlot bool      // 测试用：对非 go test 命令也强制走名额互斥锁
}

// Run 是 sumika-dev run-low 的 CLI 入口。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return Exec(Options{Args: args, Stdin: stdin, Stdout: stdout, Stderr: stderr})
}

// RunSlot 是 sumika-dev slot 的 CLI 入口（与 run-low 同源，默认 dev 档）。
func RunSlot(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return Exec(Options{Args: args, Stdin: stdin, Stdout: stdout, Stderr: stderr})
}

// Exec 按 Options 校验参数、抢名额、注入 go test 并发参数并低优先级执行子进程，返回真实退出码。
func Exec(opts Options) int {
	stdout := opts.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}

	args := stripDashDash(opts.Args)
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	env := cloneEnv(opts.Env)

	procGB, jobGB, err := ParseMemLimits(env)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 2
	}

	lane := strings.TrimSpace(opts.Lane)
	if lane == "" {
		lane = strings.TrimSpace(getEnv(env, "SUMIKA_TEST_LANE"))
	}
	if lane == "" {
		lane = "dev"
	}
	if lane != "dev" && lane != "verify" {
		fmt.Fprintf(stderr, "run-low：SUMIKA_TEST_LANE 只认 verify 或 dev，收到 %q\n", lane)
		return 2
	}

	goTest := IsGoTest(args)
	if goTest {
		args = TuneGoTestArgs(args, lane, opts.NumCPU)
	}

	if goTest || opts.ForceSlot {
		held := parseHeld(getEnv(env, "SUMIKA_SLOT_HELD"))
		if !containsString(held, lane) {
			ns := getEnv(env, "SUMIKA_SLOT_NS")
			release, err := acquireSlot(lane, ns, stderr)
			if err != nil {
				fmt.Fprintf(stderr, "run-low：获取 %s 档名额失败：%v\n", lane, err)
				return 1
			}
			defer release()
			nextHeld := append(append([]string(nil), held...), lane)
			env = setEnv(env, "SUMIKA_SLOT_HELD", strings.Join(nextHeld, ","))
		}
	}

	return runProcess(processConfig{
		Args:      args,
		Dir:       opts.Dir,
		Env:       env,
		Stdin:     opts.Stdin,
		Stdout:    stdout,
		Stderr:    stderr,
		ProcGB:    procGB,
		JobGB:     jobGB,
		ProcLimit: gbToBytes(procGB),
		JobLimit:  gbToBytes(jobGB),
	})
}

type processConfig struct {
	Args      []string
	Dir       string
	Env       []string
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
	ProcGB    float64
	JobGB     float64
	ProcLimit uint64
	JobLimit  uint64
}

func stripDashDash(args []string) []string {
	if len(args) > 0 && args[0] == "--" {
		return args[1:]
	}
	return args
}

// ParseMemLimits 从 env 严格校验并解析单进程与整串内存上限（GB，0 表示不设）。
func ParseMemLimits(env []string) (procGB, jobGB float64, err error) {
	procGB = DefaultProcMemGB
	jobGB = DefaultJobMemGB

	memVal, hasMem, err := readMemGB(env, "SUMIKA_MEM_GB")
	if err != nil {
		return 0, 0, err
	}
	procVal, hasProc, err := readMemGB(env, "SUMIKA_TEST_PROC_MEM_GB")
	if err != nil {
		return 0, 0, err
	}
	jobVal, hasJob, err := readMemGB(env, "SUMIKA_TEST_JOB_MEM_GB")
	if err != nil {
		return 0, 0, err
	}

	if hasMem {
		procGB = memVal
		if !hasJob {
			if memVal == 0 {
				jobGB = 0
			} else if memVal > jobGB {
				jobGB = memVal
			}
		}
	}
	if hasProc {
		procGB = procVal
	}
	if hasJob {
		jobGB = jobVal
	}
	return procGB, jobGB, nil
}

func readMemGB(env []string, name string) (float64, bool, error) {
	raw := strings.TrimSpace(getEnv(env, name))
	if raw == "" {
		return 0, false, nil
	}
	d, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(d) || math.IsInf(d, 0) || (d != 0 && (d < 0.1 || d > 4096)) {
		return 0, false, fmt.Errorf("run-low：%s 要是 0（不设）或 0.1～4096 之间的数（GB），收到 %q", name, raw)
	}
	return d, true, nil
}

func gbToBytes(gb float64) uint64 {
	if gb <= 0 {
		return 0
	}
	return uint64(gb * float64(1<<30))
}

func bytesToGB(b uint64) float64 {
	return float64(b) / float64(1<<30)
}

// IsGoTest 判断命令是否是 go test（支持 go、go.exe 或完整路径）。
func IsGoTest(args []string) bool {
	if len(args) < 2 || args[1] != "test" {
		return false
	}
	base := filepath.Base(args[0])
	ext := filepath.Ext(base)
	tool := strings.ToLower(strings.TrimSuffix(base, ext))
	return tool == "go"
}

// GoTestConcurrency 计算给定档位与逻辑核数下的建议 (-p, -parallel) 上限，避免包级与用例级并发相乘过度争抢 NTFS 与 CPU。
func GoTestConcurrency(lane string, numCPU int) (p, parallel int) {
	if numCPU <= 0 {
		numCPU = runtime.NumCPU()
	}
	switch lane {
	case "verify":
		p = clampInt(numCPU/2, 1, 6)
		parallel = clampInt(numCPU/3, 1, 4)
	default:
		p = clampInt(numCPU/3, 1, 4)
		parallel = clampInt(numCPU/3, 1, 4)
	}
	return p, parallel
}

// TuneGoTestArgs 在执行 go test 且未显式指定 -p / -parallel 时注入建议值；显式指定的参数绝不覆盖。
func TuneGoTestArgs(args []string, lane string, numCPU int) []string {
	if !IsGoTest(args) {
		return append([]string(nil), args...)
	}
	hasP := false
	hasParallel := false
	for _, a := range args[2:] {
		if a == "--" || a == "-args" {
			break
		}
		if a == "-h" || a == "-help" || a == "--help" {
			return append([]string(nil), args...)
		}
		if a == "-p" || a == "--p" || strings.HasPrefix(a, "-p=") || strings.HasPrefix(a, "--p=") {
			hasP = true
		}
		if a == "-parallel" || a == "--parallel" || a == "-test.parallel" || a == "--test.parallel" ||
			strings.HasPrefix(a, "-parallel=") || strings.HasPrefix(a, "--parallel=") ||
			strings.HasPrefix(a, "-test.parallel=") || strings.HasPrefix(a, "--test.parallel=") {
			hasParallel = true
		}
	}
	if hasP && hasParallel {
		return append([]string(nil), args...)
	}
	p, par := GoTestConcurrency(lane, numCPU)
	out := make([]string, 0, len(args)+4)
	out = append(out, args[0], args[1])
	if !hasP {
		out = append(out, "-p", strconv.Itoa(p))
	}
	if !hasParallel {
		out = append(out, "-parallel", strconv.Itoa(par))
	}
	out = append(out, args[2:]...)
	return out
}

// SlotName 返回跨进程互斥名额的名字（与原 run-low.ps1 一致）。
func SlotName(lane, ns string) string {
	suffix := ""
	if slotNSRe.MatchString(ns) {
		suffix = "-" + ns
	}
	return "sumika-go-test-" + lane + suffix
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func parseHeld(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func cloneEnv(env []string) []string {
	if env == nil {
		return os.Environ()
	}
	return append([]string(nil), env...)
}

func envKeyEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func getEnv(env []string, key string) string {
	val := ""
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && envKeyEqual(k, key) {
			val = v
		}
	}
	return val
}

func setEnv(env []string, key, val string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && envKeyEqual(k, key) {
			continue
		}
		out = append(out, kv)
	}
	out = append(out, key+"="+val)
	return out
}
