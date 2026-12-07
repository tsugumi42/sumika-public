// Package cireport 实现 sumika-dev ci-report（原 scripts/ci-test-report.ts）：
// 解析 go test -json 输出，打印每个包的结论、红用例原文（GitHub Actions ::group:: 折叠）、
// 按原因汇总的跳过清单，并在检测到 CI 必需依赖缺失导致的跳过时判红（退出码 1）。
package cireport

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

// MustHaveRule 描述一条 CI 必需依赖的缺依赖判红规则。
type MustHaveRule struct {
	Need  string
	Match *regexp.Regexp
}

// MustHave 是 CI 上必须具备的依赖：跳过原因里出现这些说法，说明 CI 装依赖那一步没生效。
// 正则语义照各测试的 t.Skip 原文保持不变；改测试措辞时同步更新这里。
var MustHave = []MustHaveRule{
	{Need: "文渊圆体（sumika-dev fetch assets）", Match: regexp.MustCompile(`找不到文渊圆体|本机没有文渊圆体`)},
	{Need: "Twemoji（sumika-dev fetch assets）", Match: regexp.MustCompile(`找不到 Twemoji|本机没有 Twemoji`)},
	{Need: "rg、fd（sumika-dev fetch tools）", Match: regexp.MustCompile(`vendor/bin 和 PATH 里都没有|要 ripgrep（rg）在 PATH`)},
	{Need: "ffmpeg、ffprobe", Match: regexp.MustCompile(`没有 ffmpeg`)},
	{Need: "中文字体", Match: regexp.MustCompile(`画不出中文字`)},
}

var (
	skipNoiseRe  = regexp.MustCompile(`^(=== (RUN|PAUSE|CONT|NAME)|--- SKIP)`)
	fileLinePref = regexp.MustCompile(`^[\w.-]+\.go:\d+: `)
)

type testEvent struct {
	Action  string   `json:"Action"`
	Package string   `json:"Package"`
	Test    string   `json:"Test"`
	Output  string   `json:"Output"`
	Elapsed *float64 `json:"Elapsed"`
}

// Entry 记录单个包或单条用例的聚合结果。
type Entry struct {
	Action  string
	Output  []string
	Elapsed *float64
}

// Report 是 Parse 的结构化输出，保留键的首次出现顺序以保证确定性输出。
type Report struct {
	Tests        map[string]*Entry
	TestOrder    []string
	Packages     map[string]*Entry
	PackageOrder []string
}

// FailedTest 是一条红了的用例及其原始输出。
type FailedTest struct {
	Name   string
	Output []string
}

// MissingDep 是一类命中缺依赖判红规则的跳过汇总。
type MissingDep struct {
	Need  string
	Tests []string
}

// Summary 是 Summarize 的汇总结果。
type Summary struct {
	Skips     map[string][]string
	SkipOrder []string
	Failed    []FailedTest
	Missing   []MissingDep
}

func testKey(pkg, test string) string {
	return pkg + "\t" + test
}

// Parse 解析 go test -json 的文本输出；非 JSON 或不合法行会被静默跳过。
func Parse(text string) Report {
	r := Report{
		Tests:    map[string]*Entry{},
		Packages: map[string]*Entry{},
	}
	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var e testEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		if e.Package == "" {
			continue
		}
		var entry *Entry
		if e.Test != "" {
			k := testKey(e.Package, e.Test)
			entry = r.Tests[k]
			if entry == nil {
				entry = &Entry{}
				r.Tests[k] = entry
				r.TestOrder = append(r.TestOrder, k)
			}
		} else {
			entry = r.Packages[e.Package]
			if entry == nil {
				entry = &Entry{}
				r.Packages[e.Package] = entry
				r.PackageOrder = append(r.PackageOrder, e.Package)
			}
		}
		switch e.Action {
		case "output", "build-output":
			entry.Output = append(entry.Output, e.Output)
		case "pass", "fail", "skip":
			entry.Action = e.Action
			entry.Elapsed = e.Elapsed
		}
	}
	return r
}

// SkipReason 提取跳过原因：取用例输出中最后一条有效信息，去掉 "文件.go:行号: " 前缀；无则记为 "（没写原因）"。
func SkipReason(output []string) string {
	last := ""
	for _, l := range output {
		s := strings.TrimSpace(l)
		if s == "" || skipNoiseRe.MatchString(s) {
			continue
		}
		last = s
	}
	if last == "" {
		return "（没写原因）"
	}
	return fileLinePref.ReplaceAllString(last, "")
}

// Summarize 汇总跳过原因、失败用例和缺依赖判红项。
func Summarize(r Report) Summary {
	s := Summary{
		Skips: map[string][]string{},
	}
	for _, k := range r.TestOrder {
		v := r.Tests[k]
		pkg, test, _ := strings.Cut(k, "\t")
		name := pkg + " " + test
		switch v.Action {
		case "skip":
			why := SkipReason(v.Output)
			if _, ok := s.Skips[why]; !ok {
				s.SkipOrder = append(s.SkipOrder, why)
			}
			s.Skips[why] = append(s.Skips[why], name)
		case "fail":
			s.Failed = append(s.Failed, FailedTest{Name: name, Output: v.Output})
		}
	}
	for _, rule := range MustHave {
		var matched []string
		for _, why := range s.SkipOrder {
			if rule.Match.MatchString(why) {
				matched = append(matched, s.Skips[why]...)
			}
		}
		if len(matched) > 0 {
			s.Missing = append(s.Missing, MissingDep{Need: rule.Need, Tests: matched})
		}
	}
	return s
}

const usage = "用法：sumika-dev ci-report <go test -json 的输出文件> [存一份的文件]\n"

// Format 生成报告输出到 stdout/stderr，并返回完整保存文本和退出码（缺依赖返回 1，其余返回 0）。
func Format(r Report, stdout, stderr io.Writer) (saved string, exitCode int) {
	s := Summarize(r)
	var lines []string
	writeLine := func(t string) {
		fmt.Fprintln(stdout, t)
		lines = append(lines, t)
	}
	writeRaw := func(t string) {
		io.WriteString(stdout, t)
		lines = append(lines, strings.TrimSuffix(t, "\n"))
	}
	writeErr := func(t string) {
		fmt.Fprintln(stderr, t)
		lines = append(lines, t)
	}

	sortedPkgs := append([]string(nil), r.PackageOrder...)
	sort.Strings(sortedPkgs)
	for _, pkg := range sortedPkgs {
		v := r.Packages[pkg]
		elapsed := ""
		if v.Elapsed != nil {
			elapsed = fmt.Sprintf("\t%.3fs", *v.Elapsed)
		}
		switch v.Action {
		case "fail":
			writeLine(fmt.Sprintf("FAIL\t%s%s", pkg, elapsed))
		case "pass":
			writeLine(fmt.Sprintf("ok  \t%s%s", pkg, elapsed))
		case "skip":
			writeLine(fmt.Sprintf("?   \t%s\t[no test files]", pkg))
		}
	}

	for _, pkg := range r.PackageOrder {
		v := r.Packages[pkg]
		if v.Action != "fail" {
			continue
		}
		writeLine(fmt.Sprintf("\n::group::%s 包的输出", pkg))
		writeRaw(strings.Join(v.Output, ""))
		writeLine("::endgroup::")
	}

	for _, f := range s.Failed {
		writeLine(fmt.Sprintf("\n::group::红：%s", f.Name))
		writeRaw(strings.Join(f.Output, ""))
		writeLine("::endgroup::")
	}

	total := 0
	for _, why := range s.SkipOrder {
		total += len(s.Skips[why])
	}
	writeLine(fmt.Sprintf("\n跳过了 %d 条，按原因：", total))
	orderedSkips := append([]string(nil), s.SkipOrder...)
	sort.SliceStable(orderedSkips, func(i, j int) bool {
		return len(s.Skips[orderedSkips[i]]) > len(s.Skips[orderedSkips[j]])
	})
	for _, why := range orderedSkips {
		ts := s.Skips[why]
		writeLine(fmt.Sprintf("  %4d  %s", len(ts), why))
		limit := len(ts)
		if limit > 3 {
			limit = 3
		}
		for _, t := range ts[:limit] {
			writeLine("          " + t)
		}
		if len(ts) > 3 {
			writeLine(fmt.Sprintf("          ……还有 %d 条", len(ts)-3))
		}
	}

	code := 0
	if len(s.Missing) > 0 {
		for _, m := range s.Missing {
			shown := m.Tests
			more := ""
			if len(shown) > 5 {
				shown = shown[:5]
				more = " ……"
			}
			writeErr(fmt.Sprintf("::error::缺 %s，这 %d 条被跳过了：%s%s", m.Need, len(m.Tests), strings.Join(shown, "、"), more))
		}
		code = 1
	}
	return strings.Join(lines, "\n") + "\n", code
}

// Run 是 sumika-dev ci-report 的 CLI 入口。
// 退出码：0 无缺依赖跳过；1 有缺依赖跳过或读写文件出错；2 参数错误。
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if len(args) == 0 || len(args) > 2 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "读取 %s 失败：%v\n", args[0], err)
		return 1
	}
	saved, code := Format(Parse(string(raw)), stdout, stderr)
	if len(args) == 2 {
		if err := os.WriteFile(args[1], []byte(saved), 0o644); err != nil {
			fmt.Fprintf(stderr, "写入 %s 失败：%v\n", args[1], err)
			return 1
		}
	}
	return code
}
