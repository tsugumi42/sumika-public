package linkexpand

import (
	"os/exec"
	"testing"
)

func TestMediaPriorityUsesBelowNormalNotIdle(t *testing.T) {
	cmd := exec.Command("ffmpeg")
	mediaPriority(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr 未设置")
	}
	const want = createNoWindow | belowNormalPriorityClass
	if cmd.SysProcAttr.CreationFlags != want {
		t.Fatalf("CreationFlags = 0x%x，应为 0x%x（CREATE_NO_WINDOW | BELOW_NORMAL_PRIORITY_CLASS）", cmd.SysProcAttr.CreationFlags, want)
	}
	if cmd.SysProcAttr.CreationFlags&0x00000040 != 0 {
		t.Fatalf("不应继续设置 IDLE_PRIORITY_CLASS (0x40)：0x%x", cmd.SysProcAttr.CreationFlags)
	}
}
