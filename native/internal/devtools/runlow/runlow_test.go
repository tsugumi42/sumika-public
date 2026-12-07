package runlow

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("RUNLOW_TEST_HELPER"); mode != "" {
		os.Exit(runTestHelper(mode))
	}
	os.Exit(m.Run())
}

func runTestHelper(mode string) int {
	switch mode {
	case "exit":
		n, _ := strconv.Atoi(os.Getenv("RUNLOW_TEST_EXIT"))
		return n
	case "echo_args":
		// 跳过 helper 自己的参数，打印 "--" 之后传入的真实参数
		args := os.Args[1:]
		for i, a := range args {
			if a == "--" {
				args = args[i+1:]
				break
			}
		}
		fmt.Print(strings.Join(args, "|"))
		return 0
	case "print_held":
		fmt.Print(os.Getenv("SUMIKA_SLOT_HELD"))
		return 0
	case "hold":
		dir := os.Getenv("RUNLOW_TEST_DIR")
		name := os.Getenv("RUNLOW_TEST_NAME")
		_ = os.WriteFile(filepath.Join(dir, "started-"+name), nil, 0o644)
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(dir, "release-"+name)); err == nil {
				n, _ := strconv.Atoi(os.Getenv("RUNLOW_TEST_EXIT"))
				return n
			}
			time.Sleep(20 * time.Millisecond)
		}
		return 99
	default:
		return runPlatformTestHelper(mode)
	}
}

func helperEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		u := strings.ToUpper(k)
		if strings.HasPrefix(u, "GIT_") || u == "SUMIKA_SLOT_HELD" || u == "SUMIKA_TEST_LANE" ||
			u == "SUMIKA_SLOT_NS" || u == "SUMIKA_TEST_PROC_MEM_GB" || u == "SUMIKA_TEST_JOB_MEM_GB" || u == "SUMIKA_MEM_GB" {
			continue
		}
		env = append(env, kv)
	}
	return append(env, extra...)
}

func waitForFile(t *testing.T, p string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(p); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("等待文件超时：%s", p)
}

func TestParseMemLimits(t *testing.T) {
	t.Parallel()
	p, j, err := ParseMemLimits(nil)
	if err != nil || p != DefaultProcMemGB || j != DefaultJobMemGB {
		t.Fatalf("默认值不对：p=%v j=%v err=%v", p, j, err)
	}
	p, j, err = ParseMemLimits([]string{"SUMIKA_TEST_PROC_MEM_GB=0", "SUMIKA_TEST_JOB_MEM_GB=0"})
	if err != nil || p != 0 || j != 0 {
		t.Fatalf("0 应表示不设：p=%v j=%v err=%v", p, j, err)
	}
	p, j, err = ParseMemLimits([]string{"SUMIKA_MEM_GB=0.5"})
	if err != nil || p != 0.5 || j != DefaultJobMemGB {
		t.Fatalf("SUMIKA_MEM_GB 简写不对：p=%v j=%v err=%v", p, j, err)
	}
	p, j, err = ParseMemLimits([]string{"SUMIKA_MEM_GB=32"})
	if err != nil || p != 32 || j != 32 {
		t.Fatalf("SUMIKA_MEM_GB 超出默认整串上限时应同步抬高整串上限：p=%v j=%v err=%v", p, j, err)
	}
	p, j, err = ParseMemLimits([]string{"SUMIKA_MEM_GB=0"})
	if err != nil || p != 0 || j != 0 {
		t.Fatalf("SUMIKA_MEM_GB=0 应关闭两项上限：p=%v j=%v err=%v", p, j, err)
	}
	p, j, err = ParseMemLimits([]string{"SUMIKA_MEM_GB=0.5", "SUMIKA_TEST_PROC_MEM_GB=2", "SUMIKA_TEST_JOB_MEM_GB=10"})
	if err != nil || p != 2 || j != 10 {
		t.Fatalf("显式 PROC/JOB 应优先于 SUMIKA_MEM_GB：p=%v j=%v err=%v", p, j, err)
	}
	for _, key := range []string{"SUMIKA_TEST_PROC_MEM_GB", "SUMIKA_TEST_JOB_MEM_GB", "SUMIKA_MEM_GB"} {
		for _, bad := range []string{"八个G", "NaN", "Infinity", "-Inf", "1e30", "0.01", "-1", "4097"} {
			if _, _, err := ParseMemLimits([]string{key + "=" + bad}); err == nil {
				t.Errorf("%s=%q 应报错，实际未报错", key, bad)
			}
		}
	}
}

func TestInvalidEnvReturnsExitTwo(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"八个G", "NaN", "Infinity", "1e30", "0.01", "-1"} {
		var out, errb bytes.Buffer
		code := Exec(Options{
			Args:   []string{os.Args[0]},
			Env:    helperEnv("RUNLOW_TEST_HELPER=exit", "SUMIKA_TEST_PROC_MEM_GB="+bad),
			Stdout: &out,
			Stderr: &errb,
		})
		if code != 2 {
			t.Errorf("SUMIKA_TEST_PROC_MEM_GB=%q 应退 2，实际 %d（stderr=%q）", bad, code, errb.String())
		}
	}
	for _, bad := range []string{"bad", "fast", "DEV"} {
		var out, errb bytes.Buffer
		code := Exec(Options{
			Args:   []string{os.Args[0]},
			Env:    helperEnv("RUNLOW_TEST_HELPER=exit", "SUMIKA_TEST_LANE="+bad),
			Stdout: &out,
			Stderr: &errb,
		})
		if code != 2 || !strings.Contains(errb.String(), "SUMIKA_TEST_LANE") {
			t.Errorf("SUMIKA_TEST_LANE=%q 应退 2，实际 %d（stderr=%q）", bad, code, errb.String())
		}
	}
	var out, errb bytes.Buffer
	if code := Exec(Options{Args: nil, Stdout: &out, Stderr: &errb}); code != 2 {
		t.Fatalf("无命令应退 2，实际 %d", code)
	}
	if code := Exec(Options{Args: []string{"--"}, Stdout: &out, Stderr: &errb}); code != 2 {
		t.Fatalf("仅 -- 应退 2，实际 %d", code)
	}
}

func TestTuneGoTestArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		args   []string
		lane   string
		numCPU int
		want   []string
	}{
		{
			name:   "12线程 dev 档注入 -p 4 -parallel 4",
			args:   []string{"go", "test", "-short", "./..."},
			lane:   "dev",
			numCPU: 12,
			want:   []string{"go", "test", "-p", "4", "-parallel", "4", "-short", "./..."},
		},
		{
			name:   "12线程 verify 档注入 -p 6 -parallel 4",
			args:   []string{"go.exe", "test", "-count=1", "./..."},
			lane:   "verify",
			numCPU: 12,
			want:   []string{"go.exe", "test", "-p", "6", "-parallel", "4", "-count=1", "./..."},
		},
		{
			name:   "低核数下限为 1",
			args:   []string{"go", "test", "./..."},
			lane:   "dev",
			numCPU: 2,
			want:   []string{"go", "test", "-p", "1", "-parallel", "1", "./..."},
		},
		{
			name:   "已有 -p 绝不覆盖，只补 -parallel",
			args:   []string{"go", "test", "-p", "1", "./..."},
			lane:   "dev",
			numCPU: 12,
			want:   []string{"go", "test", "-parallel", "4", "-p", "1", "./..."},
		},
		{
			name:   "已有 -p=2 和 -parallel=3 均不覆盖",
			args:   []string{"go", "test", "-p=2", "-parallel=3", "./..."},
			lane:   "verify",
			numCPU: 12,
			want:   []string{"go", "test", "-p=2", "-parallel=3", "./..."},
		},
		{
			name:   "已有 -test.parallel=2 视为已指定 parallel",
			args:   []string{"go", "test", "-test.parallel=2", "./..."},
			lane:   "dev",
			numCPU: 12,
			want:   []string{"go", "test", "-p", "4", "-test.parallel=2", "./..."},
		},
		{
			name:   "非 go test 不修改",
			args:   []string{"go", "vet", "./..."},
			lane:   "dev",
			numCPU: 12,
			want:   []string{"go", "vet", "./..."},
		},
		{
			name:   "-args 之后的 -p 不算 go test 的 -p",
			args:   []string{"go", "test", "./...", "-args", "-p", "9"},
			lane:   "dev",
			numCPU: 12,
			want:   []string{"go", "test", "-p", "4", "-parallel", "4", "./...", "-args", "-p", "9"},
		},
		{
			name:   "-help 不注入",
			args:   []string{"go", "test", "-help"},
			lane:   "dev",
			numCPU: 12,
			want:   []string{"go", "test", "-help"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := TuneGoTestArgs(c.args, c.lane, c.numCPU)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got=%v want=%v", got, c.want)
			}
		})
	}
}

func TestSlotNameValidation(t *testing.T) {
	t.Parallel()
	if got := SlotName("dev", "ns-123"); got != "sumika-go-test-dev-ns-123" {
		t.Fatalf("got=%q", got)
	}
	if got := SlotName("verify", `bad\name`); got != "sumika-go-test-verify" {
		t.Fatalf("非法命名空间应忽略，实际 %q", got)
	}
	if got := SlotName("dev", strings.Repeat("a", 41)); got != "sumika-go-test-dev" {
		t.Fatalf("超长命名空间应忽略，实际 %q", got)
	}
}

func TestExecPassesExitCodeAndSpaceArgs(t *testing.T) {
	t.Parallel()
	for _, want := range []int{0, 1, 7} {
		var out, errb bytes.Buffer
		code := Exec(Options{
			Args:   []string{"--", os.Args[0]},
			Env:    helperEnv("RUNLOW_TEST_HELPER=exit", fmt.Sprintf("RUNLOW_TEST_EXIT=%d", want)),
			Stdout: &out,
			Stderr: &errb,
		})
		if code != want {
			t.Fatalf("期望退出码 %d，实际 %d（stderr=%q）", want, code, errb.String())
		}
	}

	var out, errb bytes.Buffer
	code := Exec(Options{
		Args:   []string{"--", os.Args[0], "--", "hello world", `a "quoted" arg`, "plain"},
		Env:    helperEnv("RUNLOW_TEST_HELPER=echo_args"),
		Stdout: &out,
		Stderr: &errb,
	})
	if code != 0 || out.String() != `hello world|a "quoted" arg|plain` {
		t.Fatalf("带空格与引号的参数透传失败：code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}

func TestSlotMutualExclusionAndHeldReentrancy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ns := fmt.Sprintf("rl-%d-%d", os.Getpid(), time.Now().UnixNano()%1_000_000)

	// A 拿到名额后写 started-a，等 release-a 才退出
	doneA := make(chan int, 1)
	go func() {
		var out, errb bytes.Buffer
		doneA <- Exec(Options{
			Args:      []string{os.Args[0]},
			Env:       helperEnv("RUNLOW_TEST_HELPER=hold", "RUNLOW_TEST_DIR="+dir, "RUNLOW_TEST_NAME=a", "SUMIKA_TEST_LANE=dev", "SUMIKA_SLOT_NS="+ns),
			Stdout:    &out,
			Stderr:    &errb,
			ForceSlot: true,
		})
	}()
	waitForFile(t, filepath.Join(dir, "started-a"), 15*time.Second)

	// B 抢同一个名额：A 未放行前 B 不应启动
	doneB := make(chan int, 1)
	go func() {
		var out, errb bytes.Buffer
		doneB <- Exec(Options{
			Args:      []string{os.Args[0]},
			Env:       helperEnv("RUNLOW_TEST_HELPER=hold", "RUNLOW_TEST_DIR="+dir, "RUNLOW_TEST_NAME=b", "SUMIKA_TEST_LANE=dev", "SUMIKA_SLOT_NS="+ns),
			Stdout:    &out,
			Stderr:    &errb,
			ForceSlot: true,
		})
	}()

	// C 已标明 SUMIKA_SLOT_HELD=dev：不排队，A 拿着名额时 C 立刻启动并完成
	doneC := make(chan int, 1)
	go func() {
		var out, errb bytes.Buffer
		doneC <- Exec(Options{
			Args:      []string{os.Args[0]},
			Env:       helperEnv("RUNLOW_TEST_HELPER=hold", "RUNLOW_TEST_DIR="+dir, "RUNLOW_TEST_NAME=c", "SUMIKA_TEST_LANE=dev", "SUMIKA_SLOT_NS="+ns, "SUMIKA_SLOT_HELD=dev"),
			Stdout:    &out,
			Stderr:    &errb,
			ForceSlot: true,
		})
	}()
	waitForFile(t, filepath.Join(dir, "started-c"), 15*time.Second)
	_ = os.WriteFile(filepath.Join(dir, "release-c"), nil, 0o644)
	if code := <-doneC; code != 0 {
		t.Fatalf("C 应直接运行成功，实际退出码 %d", code)
	}

	// 再留一点窗口确认 B 确实仍被锁挡住
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "started-b")); err == nil {
		t.Fatal("A 仍持有名额时 B 不应提前启动")
	}

	// 放行 A，B 应随后启动
	_ = os.WriteFile(filepath.Join(dir, "release-a"), nil, 0o644)
	if code := <-doneA; code != 0 {
		t.Fatalf("A 应退出 0，实际 %d", code)
	}
	waitForFile(t, filepath.Join(dir, "started-b"), 15*time.Second)
	_ = os.WriteFile(filepath.Join(dir, "release-b"), nil, 0o644)
	if code := <-doneB; code != 0 {
		t.Fatalf("B 应退出 0，实际 %d", code)
	}
}

func TestSlotPropagatesHeldToChild(t *testing.T) {
	t.Parallel()
	ns := fmt.Sprintf("rl-prop-%d-%d", os.Getpid(), time.Now().UnixNano()%1_000_000)
	var out, errb bytes.Buffer
	code := Exec(Options{
		Args:      []string{os.Args[0]},
		Env:       helperEnv("RUNLOW_TEST_HELPER=print_held", "SUMIKA_TEST_LANE=verify", "SUMIKA_SLOT_NS="+ns, "SUMIKA_SLOT_HELD=dev"),
		Stdout:    &out,
		Stderr:    &errb,
		ForceSlot: true,
	})
	if code != 0 || out.String() != "dev,verify" {
		t.Fatalf("子进程应继承 dev,verify：code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}
