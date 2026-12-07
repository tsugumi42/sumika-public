package hook

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sumika-native/internal/devtools/gitrun"
)

func TestHookInstall(t *testing.T) {
	t.Parallel()
	dir := newRepo(t)

	// 缺少 .githooks 时报错退出 1
	var out, errb bytes.Buffer
	if code := Install(nil, dir, &out, &errb); code != 1 || !strings.Contains(errb.String(), ".githooks") {
		t.Fatalf("缺少 .githooks 应退 1：code=%d err=%q", code, errb.String())
	}

	// 多余参数退出 2
	out.Reset()
	errb.Reset()
	if code := Install([]string{"--extra"}, dir, &out, &errb); code != 2 {
		t.Fatalf("多余参数应退 2，实际 %d", code)
	}

	// 存在 .githooks 时写入 core.hooksPath = .githooks
	if err := os.MkdirAll(filepath.Join(dir, ".githooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errb.Reset()
	if code := Install(nil, dir, &out, &errb); code != 0 || !strings.Contains(out.String(), ".githooks") {
		t.Fatalf("安装应退 0：code=%d out=%q err=%q", code, out.String(), errb.String())
	}
	got, code, err := gitrun.Run(dir, nil, nil, "config", "--get", "core.hooksPath")
	if err != nil || code != 0 || strings.TrimSpace(string(got)) != ".githooks" {
		t.Fatalf("core.hooksPath 应为 .githooks：code=%d err=%v got=%q", code, err, string(got))
	}
}
