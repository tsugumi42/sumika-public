//go:build windows

package runlow

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var procK32GetProcessMemoryInfo = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func currentPeakCommitBytes() uint64 {
	h := windows.CurrentProcess()
	var m processMemoryCounters
	m.CB = uint32(unsafe.Sizeof(m))
	r, _, _ := procK32GetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.CB))
	if r == 0 {
		return 0
	}
	return uint64(m.PeakPagefileUsage)
}

var helperKeep [][]byte

func runPlatformTestHelper(mode string) int {
	switch mode {
	case "priority":
		pc, err := windows.GetPriorityClass(windows.CurrentProcess())
		if err != nil {
			fmt.Fprintf(os.Stderr, "err=%v", err)
			return 1
		}
		fmt.Printf("0x%x", pc)
		return 0
	case "eat_ok":
		mb, _ := strconv.Atoi(os.Getenv("RUNLOW_TEST_MB"))
		for i := 0; i < mb/4; i++ {
			b := make([]byte, 4<<20)
			for j := 0; j < len(b); j += 4096 {
				b[j] = 1
			}
			helperKeep = append(helperKeep, b)
		}
		fmt.Printf("吃完了 %d\n", len(helperKeep))
		return 0
	case "eat_stick":
		targetMB, _ := strconv.Atoi(os.Getenv("RUNLOW_TEST_TARGET_MB"))
		target := uint64(targetMB) << 20
		for len(helperKeep) < 512 {
			if currentPeakCommitBytes() >= target {
				break
			}
			b := make([]byte, 2<<20)
			for j := 0; j < len(b); j += 4096 {
				b[j] = 1
			}
			helperKeep = append(helperKeep, b)
		}
		time.Sleep(time.Hour)
		return 0
	case "abandon_mutex":
		lane := os.Getenv("SUMIKA_TEST_LANE")
		ns := os.Getenv("SUMIKA_SLOT_NS")
		dir := os.Getenv("RUNLOW_TEST_DIR")
		// 直接拿锁后不释放就退出，模拟持有者被强杀触发 WAIT_ABANDONED
		_, err := acquireSlot(lane, ns, os.Stderr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "acquire failed: %v", err)
			return 1
		}
		_ = os.WriteFile(filepath.Join(dir, "locked"), nil, 0o644)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
		return 2
	}
}

func TestWindowsChildRunsAtIdlePriority(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	code := Exec(Options{
		Args:   []string{os.Args[0]},
		Env:    helperEnv("RUNLOW_TEST_HELPER=priority"),
		Stdout: &out,
		Stderr: &errb,
	})
	want := fmt.Sprintf("0x%x", windows.IDLE_PRIORITY_CLASS)
	if code != 0 || out.String() != want {
		t.Fatalf("子进程应为 IDLE_PRIORITY_CLASS(%s)：code=%d out=%q err=%q", want, code, out.String(), errb.String())
	}
}

func TestWindowsAbandonedMutexRecovered(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ns := fmt.Sprintf("ab-%d-%d", os.Getpid(), time.Now().UnixNano()%1_000_000)

	// 进程 A 拿锁后未 ReleaseMutex 即退出
	cmd := exec.Command(os.Args[0])
	cmd.Env = helperEnv("RUNLOW_TEST_HELPER=abandon_mutex", "RUNLOW_TEST_DIR="+dir, "SUMIKA_TEST_LANE=dev", "SUMIKA_SLOT_NS="+ns)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("abandon_mutex helper 失败：%v\n%s", err, out)
	}
	waitForFile(t, filepath.Join(dir, "locked"), 5*time.Second)

	// 进程 B 应能识别 WAIT_ABANDONED 并顺利拿到锁执行完毕
	var out, errb bytes.Buffer
	code := Exec(Options{
		Args:      []string{os.Args[0]},
		Env:       helperEnv("RUNLOW_TEST_HELPER=exit", "RUNLOW_TEST_EXIT=0", "SUMIKA_TEST_LANE=dev", "SUMIKA_SLOT_NS="+ns),
		Stdout:    &out,
		Stderr:    &errb,
		ForceSlot: true,
	})
	if code != 0 {
		t.Fatalf("被遗弃的互斥锁应立即恢复获取：code=%d err=%q", code, errb.String())
	}
}

func TestWindowsMemLimitAllowAndKill137(t *testing.T) {
	// 按当前进程基线提交内存动态抬高测试档位，兼顾普通构建与 -race 构建（-race 影子内存基线偏高）
	baseMB := int(currentPeakCommitBytes() >> 20)
	// 选一个高于基线至少 180 MiB、且 >= 256 MiB 的小档位（0.05 GB 步进）
	limitGB := math.Ceil(math.Max(0.25, float64(baseMB+180)/1024.0)*20) / 20
	limitMB := int(limitGB * 1024)

	t.Run("under-limit-succeeds", func(t *testing.T) {
		var out, errb bytes.Buffer
		okLimit := fmt.Sprintf("%.2f", limitGB+0.5)
		code := Exec(Options{
			Args:   []string{os.Args[0]},
			Env:    helperEnv("RUNLOW_TEST_HELPER=eat_ok", "RUNLOW_TEST_MB=32", "SUMIKA_TEST_PROC_MEM_GB="+okLimit),
			Stdout: &out,
			Stderr: &errb,
		})
		if code != 0 || !strings.Contains(out.String(), "吃完了") {
			t.Fatalf("未超上限应照常跑完：code=%d out=%q err=%q", code, out.String(), errb.String())
		}
	})

	t.Run("over-95-percent-stuck-killed-137", func(t *testing.T) {
		targetMB := int(float64(limitMB) * 0.97)
		var out, errb bytes.Buffer
		code := Exec(Options{
			Args: []string{os.Args[0]},
			Env: helperEnv(
				"RUNLOW_TEST_HELPER=eat_stick",
				fmt.Sprintf("RUNLOW_TEST_TARGET_MB=%d", targetMB),
				fmt.Sprintf("SUMIKA_TEST_PROC_MEM_GB=%.2f", limitGB),
			),
			Stdout: &out,
			Stderr: &errb,
		})
		if code != 137 {
			t.Fatalf("超 95%% 卡住应整串收掉并退 137（limit=%.2fGB target=%dMB）：code=%d out=%q err=%q", limitGB, targetMB, code, out.String(), errb.String())
		}
		if !strings.Contains(errb.String(), "碰到了单进程内存上限") {
			t.Fatalf("应提示碰到了单进程内存上限：err=%q", errb.String())
		}
	})

	t.Run("sumika-mem-gb-shorthand-enforced", func(t *testing.T) {
		targetMB := int(float64(limitMB) * 0.97)
		var out, errb bytes.Buffer
		code := Exec(Options{
			Args: []string{os.Args[0]},
			Env: helperEnv(
				"RUNLOW_TEST_HELPER=eat_stick",
				fmt.Sprintf("RUNLOW_TEST_TARGET_MB=%d", targetMB),
				fmt.Sprintf("SUMIKA_MEM_GB=%.2f", limitGB),
			),
			Stdout: &out,
			Stderr: &errb,
		})
		if code != 137 {
			t.Fatalf("SUMIKA_MEM_GB=%.2f 超 95%% 应退 137：code=%d err=%q", limitGB, code, errb.String())
		}
	})
}
