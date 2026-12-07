package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookDispatch(t *testing.T) {
	var out, errb bytes.Buffer
	if c := Run([]string{"hook"}, &out, &errb); c != 2 || !strings.Contains(errb.String(), "pre-commit") {
		t.Fatalf("hook 不带钩子名应退出码 2 并列出现有的：%d %q", c, errb.String())
	}
	if c := Run([]string{"hook", "nope"}, &out, &errb); c != 2 {
		t.Fatalf("未知钩子应退出码 2，得到 %d", c)
	}
	// commit-msg 从 check 下搬到了 hook 下：check 里不再有它
	if c := Run([]string{"check", "commit-msg", "x"}, &out, &errb); c != 2 {
		t.Fatalf("check commit-msg 已搬走，应退出码 2，得到 %d", c)
	}
	// hook commit-msg 接到了标题检查上：带分号的标题红，正常标题过
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUMIKA_DEV_ROOT", root)
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good"), filepath.Join(dir, "bad")
	if err := os.WriteFile(good, []byte("fix(模块): 现在会怎样\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("fix(模块): 现在会怎样；还有别的\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := Run([]string{"hook", "commit-msg", good}, &out, &errb); c != 0 {
		t.Fatalf("正常标题应过：%d %q", c, out.String())
	}
	if c := Run([]string{"hook", "commit-msg", bad}, &out, &errb); c != 1 {
		t.Fatalf("带分号的标题应红：%d %q", c, out.String())
	}
}

func TestRunVersionHelpAndUnknown(t *testing.T) {
	var out, errb bytes.Buffer
	if c := Run([]string{"version"}, &out, &errb); c != 0 || !strings.Contains(out.String(), "源码摘要") {
		t.Fatalf("version：%d %q", c, out.String())
	}
	out.Reset()
	if c := Run([]string{"help"}, &out, &errb); c != 0 || !strings.Contains(out.String(), "sumika-dev version") {
		t.Fatalf("help：%d %q", c, out.String())
	}
	if c := Run([]string{"nope"}, &out, &errb); c != 2 {
		t.Fatalf("未知子命令应退出码 2，得到 %d", c)
	}
	if c := Run(nil, &out, &errb); c != 2 {
		t.Fatalf("没有子命令应退出码 2，得到 %d", c)
	}
}

func TestFetchAndCIReportDispatch(t *testing.T) {
	var out, errb bytes.Buffer
	if c := Run([]string{"fetch"}, &out, &errb); c != 2 || !strings.Contains(errb.String(), "tools") {
		t.Fatalf("fetch 缺目标应退 2：%d %q", c, errb.String())
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"fetch", "nope"}, &out, &errb); c != 2 {
		t.Fatalf("fetch 未知目标应退 2：%d", c)
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"ci-report"}, &out, &errb); c != 2 {
		t.Fatalf("ci-report 缺参数应退 2：%d", c)
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUMIKA_DEV_ROOT", root)
	out.Reset()
	errb.Reset()
	if c := Run([]string{"fetch", "ort"}, &out, &errb); c != 0 || !strings.Contains(out.String(), "干跑：没有联网") {
		t.Fatalf("fetch ort 干跑应退 0：%d out=%q err=%q", c, out.String(), errb.String())
	}
}

func TestRunLowSlotAffectedVerifyDispatch(t *testing.T) {
	var out, errb bytes.Buffer
	if c := Run([]string{"run-low"}, &out, &errb); c != 2 {
		t.Fatalf("run-low 缺参数应退 2，得到 %d", c)
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"slot"}, &out, &errb); c != 2 {
		t.Fatalf("slot 缺参数应退 2，得到 %d", c)
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUMIKA_DEV_ROOT", root)
	out.Reset()
	errb.Reset()
	if c := Run([]string{"affected", "-h"}, &out, &errb); c != 0 || !strings.Contains(out.String(), "sumika-dev affected") {
		t.Fatalf("affected -h 应退 0：%d out=%q err=%q", c, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"verify", "-h"}, &out, &errb); c != 0 || !strings.Contains(out.String(), "sumika-dev verify") {
		t.Fatalf("verify -h 应退 0：%d out=%q err=%q", c, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	if c := Run([]string{"verify", "--by"}, &out, &errb); c != 2 {
		t.Fatalf("verify --by 缺值应退 2，得到 %d", c)
	}
}
