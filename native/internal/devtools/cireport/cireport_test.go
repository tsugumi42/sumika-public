package cireport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ev(pkg, testName, action, output string, elapsed *float64) string {
	m := map[string]any{
		"Action":  action,
		"Package": pkg,
	}
	if testName != "" {
		m["Test"] = testName
	}
	if output != "" {
		m["Output"] = output
	}
	if elapsed != nil {
		m["Elapsed"] = *elapsed
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func runEvents(pkg, name, action string, lines ...string) []string {
	out := []string{
		ev(pkg, name, "run", "", nil),
		ev(pkg, name, "output", fmt.Sprintf("=== RUN   %s\n", name), nil),
	}
	for _, l := range lines {
		out = append(out, ev(pkg, name, "output", l+"\n", nil))
	}
	out = append(out,
		ev(pkg, name, "output", fmt.Sprintf("--- %s: %s (0.00s)\n", strings.ToUpper(action), name), nil),
		ev(pkg, name, action, "", nil),
	)
	return out
}

func floatPtr(v float64) *float64 { return &v }

func buildSample() string {
	var lines []string
	lines = append(lines, runEvents("m/linkcard", "TestTweet", "skip",
		"    tweet_test.go:59: 找不到文渊圆体（native/fonts/WenYuanRoundedSCVF.ttf 不进 git），跳过要真字体的卡片测试")...)
	lines = append(lines, runEvents("m/linkcard", "TestEmoji", "skip",
		"    emoji_test.go:19: 找不到 Twemoji（native/twemoji 不进 git），跳过彩色表情的断言")...)
	lines = append(lines, runEvents("m/tools", "TestSameAsBun/grep-basic", "skip",
		"    golden_test.go:150: 原因：这条用真 rg 的行为，vendor/bin 和 PATH 里都没有它")...)
	lines = append(lines, runEvents("m/media", "TestVideo", "skip",
		"    video_test.go:126: 没有 ffmpeg/ffprobe")...)
	lines = append(lines, runEvents("m/ui", "TestShot", "skip",
		"    shot_test.go:10: 设 CHATUI_SHOT 才出图")...)
	lines = append(lines, runEvents("m/ui", "TestNoReason", "skip")...)
	lines = append(lines, runEvents("m/ui", "TestRed", "fail",
		"    red_test.go:3: 编的失败原因")...)
	lines = append(lines, runEvents("m/ui", "TestOK", "pass")...)
	lines = append(lines,
		ev("m/ui", "", "output", "FAIL\n", nil),
		ev("m/ui", "", "fail", "", floatPtr(1.234)),
		ev("m/ok", "", "pass", "", floatPtr(0)),
		ev("m/notest", "", "skip", "", nil),
		"不是 JSON 的一行（go 自己打的）",
		"{损坏的 JSON",
		`{"Action":"pass"}`,
	)
	return strings.Join(lines, "\n")
}

func TestSummarizeAndMissingDeps(t *testing.T) {
	s := Summarize(Parse(buildSample()))
	if _, ok := s.Skips["设 CHATUI_SHOT 才出图"]; !ok {
		t.Fatalf("应包含普通跳过原因，实际：%v", s.Skips)
	}
	if got := s.Skips["（没写原因）"]; len(got) != 1 || got[0] != "m/ui TestNoReason" {
		t.Fatalf("没写原因的汇总不对：%v", got)
	}
	if len(s.Missing) != 4 {
		t.Fatalf("应检出 4 类缺依赖，实际 %d：%v", len(s.Missing), s.Missing)
	}
	want := []struct {
		prefix string
		test   string
	}{
		{"文渊圆体（sumika-dev fetch assets）", "m/linkcard TestTweet"},
		{"Twemoji（sumika-dev fetch assets）", "m/linkcard TestEmoji"},
		{"rg、fd（sumika-dev fetch tools）", "m/tools TestSameAsBun/grep-basic"},
		{"ffmpeg、ffprobe", "m/media TestVideo"},
	}
	for i, w := range want {
		if s.Missing[i].Need != w.prefix {
			t.Errorf("missing[%d].Need = %q，期望 %q", i, s.Missing[i].Need, w.prefix)
		}
		if len(s.Missing[i].Tests) != 1 || s.Missing[i].Tests[0] != w.test {
			t.Errorf("missing[%d].Tests = %v，期望 [%s]", i, s.Missing[i].Tests, w.test)
		}
	}
	if len(s.Failed) != 1 || s.Failed[0].Name != "m/ui TestRed" || !strings.Contains(strings.Join(s.Failed[0].Output, ""), "编的失败原因") {
		t.Fatalf("红用例汇总不对：%v", s.Failed)
	}
}

func TestSkipReasonStripsFileLineAndNoise(t *testing.T) {
	got := SkipReason([]string{
		"=== RUN   TestX\n",
		"=== PAUSE TestX\n",
		"=== CONT  TestX\n",
		"=== NAME  TestX\n",
		"    a_test.go:12: 第一句\n",
		"    b.go:3: 真正的原因\n",
		"--- SKIP: TestX (0.00s)\n",
	})
	if got != "真正的原因" {
		t.Fatalf("SkipReason = %q，期望 真正的原因", got)
	}
	if got := SkipReason([]string{"=== RUN   TestX\n", "--- SKIP: TestX (0.00s)\n"}); got != "（没写原因）" {
		t.Fatalf("无原因 SkipReason = %q", got)
	}
}

func TestAllFiveMustHavePatterns(t *testing.T) {
	said := map[string][]string{
		"文渊圆体": {
			"找不到文渊圆体（native/fonts/WenYuanRoundedSCVF.ttf 不进 git）",
			"本机没有文渊圆体（open : 找不到文件），量不了正式字体",
		},
		"Twemoji": {
			"找不到 Twemoji（native/twemoji 不进 git）",
			"本机没有 Twemoji（native/twemoji/）",
		},
		"rg、fd": {
			"原因：这条用真 rg 的行为，vendor/bin 和 PATH 里都没有它",
			"原因：这条用真工具读文件，要 ripgrep（rg）在 PATH 或 vendor/bin 里，这台机器上没有",
		},
		"ffmpeg、ffprobe": {
			"没有 ffmpeg：生成不了真实短片",
			"没有 ffmpeg/ffprobe",
		},
		"中文字体": {
			"原因：这台机器画不出中文字（公开仓库不带字体文件）",
		},
	}
	if len(MustHave) != 5 {
		t.Fatalf("MustHave 应有 5 条，实际 %d", len(MustHave))
	}
	for _, rule := range MustHave {
		key, _, _ := strings.Cut(rule.Need, "（")
		samples, ok := said[key]
		if !ok {
			t.Fatalf("未在测试表中覆盖规则 %q", rule.Need)
		}
		for _, s := range samples {
			if !rule.Match.MatchString(s) {
				t.Errorf("规则 %q 未能匹配 %q", rule.Need, s)
			}
		}
	}
}

func TestRunCLIOutputFileAndTruncation(t *testing.T) {
	dir := t.TempDir()
	badPath := filepath.Join(dir, "bad.json")
	goodPath := filepath.Join(dir, "good.json")
	savedPath := filepath.Join(dir, "存一份.txt")

	// 构造含 >5 条同一缺依赖原因 + 长行 + build-output 的输入，测截断与长行解析
	var extra []string
	extra = append(extra, buildSample())
	for i := 1; i <= 6; i++ {
		extra = append(extra, runEvents("m/cjk", fmt.Sprintf("TestCJK%d", i), "skip",
			"    cjk_test.go:8: 这台机器画不出中文字")...)
	}
	extra = append(extra, ev("m/buildfail", "", "build-output", "compile error: "+strings.Repeat("x", 100_000)+"\n", nil))
	extra = append(extra, ev("m/buildfail", "", "fail", "", nil))
	if err := os.WriteFile(badPath, []byte("\xef\xbb\xbf"+strings.Join(extra, "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	goodLines := append(
		runEvents("m/ui", "TestShot", "skip", "    shot_test.go:10: 设 CHATUI_SHOT 才出图"),
		runEvents("m/ui", "TestRed", "fail")...,
	)
	if err := os.WriteFile(goodPath, []byte(strings.Join(goodLines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	code := Run([]string{badPath, savedPath}, &out, &errb)
	if code != 1 {
		t.Fatalf("有缺依赖应退 1，实际 %d", code)
	}
	for _, want := range []string{
		"FAIL\tm/ui\t1.234s",
		"ok  \tm/ok\t0.000s",
		"?   \tm/notest\t[no test files]",
		"::group::m/ui 包的输出",
		"::group::m/buildfail 包的输出",
		"::group::红：m/ui TestRed",
		"……还有 3 条",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stdout 应含 %q，实际：\n%s", want, out.String())
		}
	}
	for _, wantErr := range []string{
		"::error::缺 文渊圆体（sumika-dev fetch assets）",
		"::error::缺 rg、fd（sumika-dev fetch tools）",
		"::error::缺 中文字体，这 6 条被跳过了：",
		" ……",
	} {
		if !strings.Contains(errb.String(), wantErr) {
			t.Errorf("stderr 应含 %q，实际：\n%s", wantErr, errb.String())
		}
	}

	savedBytes, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("读取输出文件失败：%v", err)
	}
	savedText := string(savedBytes)
	for _, want := range []string{"FAIL\tm/ui\t1.234s", "::error::缺 文渊圆体（sumika-dev fetch assets）", "编的失败原因", strings.Repeat("x", 1000)} {
		if !strings.Contains(savedText, want) {
			t.Errorf("保存文件应含 %q", want)
		}
	}

	// 无缺依赖（即使有红用例）退出码为 0
	out.Reset()
	errb.Reset()
	code = Run([]string{goodPath}, &out, &errb)
	if code != 0 {
		t.Fatalf("无缺依赖应退 0，实际 %d stderr=%q", code, errb.String())
	}
	if !strings.Contains(out.String(), "跳过了 1 条") {
		t.Fatalf("输出应含跳过统计：%q", out.String())
	}

	// 参数错误 / help / 读不存在的文件
	if c := Run(nil, &out, &errb); c != 2 {
		t.Fatalf("无参数应退 2，实际 %d", c)
	}
	if c := Run([]string{"--help"}, &out, &errb); c != 0 {
		t.Fatalf("--help 应退 0，实际 %d", c)
	}
	if c := Run([]string{filepath.Join(dir, "nope.json")}, &out, &errb); c != 1 {
		t.Fatalf("不存在的文件应退 1，实际 %d", c)
	}
}
