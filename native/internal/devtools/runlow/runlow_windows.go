//go:build windows

package runlow

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

const (
	slotWaitTimeoutMS = 60_000
	monitorInterval   = 250 * time.Millisecond
)

// acquireSlot 在独立 OS 线程上获取并持有 Windows 命名互斥锁，保证 WaitForSingleObject 与 ReleaseMutex 始终在同一线程执行。
func acquireSlot(lane, ns string, stderr io.Writer) (func(), error) {
	mutexName := `Local\` + SlotName(lane, ns)
	acquired := make(chan error, 1)
	releaseCh := make(chan struct{})
	doneCh := make(chan struct{})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(doneCh)

		namePtr, err := windows.UTF16PtrFromString(mutexName)
		if err != nil {
			acquired <- err
			return
		}
		h, err := windows.CreateMutex(nil, false, namePtr)
		if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			acquired <- err
			return
		}
		if h == 0 {
			acquired <- errors.New("CreateMutex 返回空句柄")
			return
		}

		waited := false
		for {
			st, werr := windows.WaitForSingleObject(h, slotWaitTimeoutMS)
			switch st {
			case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
				acquired <- nil
				<-releaseCh
				_ = windows.ReleaseMutex(h)
				_ = windows.CloseHandle(h)
				return
			case uint32(windows.WAIT_TIMEOUT):
				if !waited {
					fmt.Fprintf(stderr, "run-low：%s 档已经有一个测试在跑，排队等名额\n", lane)
					waited = true
				}
			default:
				_ = windows.CloseHandle(h)
				if werr == nil {
					werr = fmt.Errorf("WaitForSingleObject 返回状态 %d", st)
				}
				acquired <- werr
				return
			}
		}
	}()

	if err := <-acquired; err != nil {
		return nil, err
	}
	return func() {
		close(releaseCh)
		<-doneCh
	}, nil
}

func runProcess(cfg processConfig) int {
	stderr := &lockedWriter{w: cfg.Stderr}
	cmd := exec.Command(cfg.Args[0], cfg.Args[1:]...)
	cmd.Dir = cfg.Dir
	cmd.Env = cfg.Env
	cmd.Stdin = cfg.Stdin
	if cfg.Stdout == cfg.Stderr {
		cmd.Stdout = stderr
	} else {
		cmd.Stdout = cfg.Stdout
	}
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_SUSPENDED,
	}

	ppid := os.Getppid()
	var hParent windows.Handle
	if ppid > 0 {
		if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(ppid)); err == nil {
			hParent = h
			defer windows.CloseHandle(hParent)
		}
	}

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "run-low：起不来 %s：%v\n", cfg.Args[0], err)
		return 1
	}

	pid := uint32(cmd.Process.Pid)
	const procAccess = windows.PROCESS_SET_QUOTA | windows.PROCESS_TERMINATE | windows.PROCESS_SET_INFORMATION | windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE
	hProc, procErr := windows.OpenProcess(procAccess, false, pid)
	var job windows.Handle
	if procErr != nil {
		fmt.Fprintf(stderr, "run-low：打开子进程句柄失败（%v），外层被停时子进程不会跟着停\n", procErr)
	} else {
		defer windows.CloseHandle(hProc)
		var jerr error
		job, jerr = createAndAssignJob(hProc, cfg.ProcLimit, cfg.JobLimit)
		if jerr != nil {
			fmt.Fprintf(stderr, "run-low：放不进作业对象（%v），外层被停时子进程不会跟着停\n", jerr)
		}
		_ = windows.SetPriorityClass(hProc, windows.IDLE_PRIORITY_CLASS)
	}

	if err := resumeProcessThreads(pid); err != nil {
		fmt.Fprintf(stderr, "run-low：恢复子进程主线程失败：%v\n", err)
		if job != 0 {
			_ = windows.CloseHandle(job)
			job = 0
		} else {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return 1
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	ticker := time.NewTicker(monitorInterval)
	defer ticker.Stop()

	var waitErr error
	for {
		select {
		case waitErr = <-done:
			goto finished
		case <-ticker.C:
			if job != 0 && (cfg.ProcLimit > 0 || cfg.JobLimit > 0) {
				if peakProc, peakJob, ok := queryJobPeaks(job); ok {
					hitProc := cfg.ProcLimit > 0 && peakProc >= uint64(float64(cfg.ProcLimit)*0.95)
					hitJob := cfg.JobLimit > 0 && peakJob >= uint64(float64(cfg.JobLimit)*0.95)
					if hitProc || hitJob {
						_ = windows.CloseHandle(job)
						job = 0
						select {
						case <-done:
						case <-time.After(2 * time.Second):
						}
						if hitProc {
							fmt.Fprintf(stderr, "run-low：碰到了单进程内存上限 %g GB（峰值 %.1f GB），整串收掉。多半是测试在泄漏内存，go test 这时还没输出，加 -v 或按包单跑找是哪个测试\n", cfg.ProcGB, bytesToGB(peakProc))
						} else {
							fmt.Fprintf(stderr, "run-low：碰到了整串内存上限 %g GB（峰值 %.1f GB），整串收掉。多半是测试在泄漏内存，go test 这时还没输出，加 -v 或按包单跑找是哪个测试\n", cfg.JobGB, bytesToGB(peakJob))
						}
						return 137
					}
				}
			}
			if hParent != 0 {
				if st, _ := windows.WaitForSingleObject(hParent, 0); st == windows.WAIT_OBJECT_0 {
					if job != 0 {
						_ = windows.CloseHandle(job)
						job = 0
					} else {
						_ = cmd.Process.Kill()
					}
					select {
					case <-done:
					case <-time.After(2 * time.Second):
					}
					fmt.Fprintf(stderr, "run-low：叫它的进程（%d）已经退出，收掉整串\n", ppid)
					return 130
				}
			}
		}
	}

finished:
	code := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			code = ee.ExitCode()
		} else {
			code = 1
		}
	}

	if job != 0 {
		if peakProc, peakJob, ok := queryJobPeaks(job); ok {
			verb := "接近上限"
			if code != 0 {
				verb = "碰到了上限、申请内存被拒"
			}
			switch {
			case cfg.ProcLimit > 0 && peakProc >= uint64(float64(cfg.ProcLimit)*0.8):
				fmt.Fprintf(stderr, "run-low：单个进程内存峰值 %.1f GB，%s（单进程上限 %g GB）。多半是测试在泄漏内存，看上面哪个包 FAIL、报 out of memory\n", bytesToGB(peakProc), verb, cfg.ProcGB)
			case cfg.JobLimit > 0 && peakJob >= uint64(float64(cfg.JobLimit)*0.8):
				fmt.Fprintf(stderr, "run-low：整串内存峰值 %.1f GB，%s（整串上限 %g GB）\n", bytesToGB(peakJob), verb, cfg.JobGB)
			case peakProc > 4*(1<<30):
				fmt.Fprintf(stderr, "run-low：单个进程内存峰值 %.1f GB（上限 %g GB），偏大，留意是不是在泄漏\n", bytesToGB(peakProc), cfg.ProcGB)
			}
		}
		_ = windows.CloseHandle(job)
	}
	return code
}

func createAndAssignJob(hProc windows.Handle, procLimit, jobLimit uint64) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if procLimit > 0 {
		info.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
		info.ProcessMemoryLimit = uintptr(procLimit)
	}
	if jobLimit > 0 {
		info.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = uintptr(jobLimit)
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	if err := windows.AssignProcessToJobObject(job, hProc); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func queryJobPeaks(job windows.Handle) (peakProc, peakJob uint64, ok bool) {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	); err != nil {
		return 0, 0, false
	}
	return uint64(info.PeakProcessMemoryUsed), uint64(info.PeakJobMemoryUsed), true
}

func resumeProcessThreads(pid uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	if err := windows.Thread32First(snap, &te); err != nil {
		return err
	}
	resumed := 0
	var lastErr error
	for {
		if te.OwnerProcessID == pid {
			ht, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
			if err != nil {
				lastErr = err
			} else {
				if _, rerr := windows.ResumeThread(ht); rerr != nil {
					lastErr = rerr
				} else {
					resumed++
				}
				_ = windows.CloseHandle(ht)
			}
		}
		if err := windows.Thread32Next(snap, &te); err != nil {
			break
		}
	}
	if resumed == 0 {
		if lastErr != nil {
			return lastErr
		}
		return fmt.Errorf("未找到进程 %d 的待恢复线程", pid)
	}
	return nil
}
