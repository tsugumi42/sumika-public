package textclean

import (
	"reflect"
	"testing"
)

func TestTrimLikeJS(t *testing.T) {
	// U+0085 JS 不算空白（Go 的 TrimSpace 算），U+FEFF JS 算（Go 不算）
	if got := Trim("\u0085好\u0085"); got != "\u0085好\u0085" {
		t.Fatalf("U+0085 不该去掉：%q", got)
	}
	if got := Trim("\ufeff\u00a0\t 好\u3000\r\n"); got != "好" {
		t.Fatalf("JS 空白应去掉：%q", got)
	}
	if got := TrimEnd("  好\u3000\ufeff "); got != "  好" {
		t.Fatalf("TrimEnd 只去尾部空白：%q", got)
	}
	if !IsEmojiPresentation('✨') || !IsEmojiPresentation('😀') || IsEmojiPresentation('❤') {
		t.Fatal("IsEmojiPresentation 判定不符合 Unicode 表")
	}
	if got := Codepoints("A好"); got != "U+0041 U+597D" {
		t.Fatalf("Codepoints：%q", got)
	}
}

func TestDropTailJunk(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		opts        Options
		wantText    string
		wantDropped []string // Hit.Kind 序列
		wantSuspect []string // Hit.Kind 序列
	}{
		{name: "干净文本保留末尾换行", input: "晚安呀\n", wantText: "晚安呀\n"},
		{name: "空串与纯空白", input: "   ", wantText: "   "},
		{name: "私用区码位剥掉并裁尾空白", input: "你好 \ue000\uf001  ", wantText: "你好", wantDropped: []string{"私用区 / 未分配码位"}},
		{name: "苹果Logo私用区保留", input: "你好\uf8ff", wantText: "你好\uf8ff"},
		{name: "第4到13平面未分配码位剥掉", input: "测试\U0005ffff", wantText: "测试", wantDropped: []string{"私用区 / 未分配码位"}},
		{name: "零宽字符剥掉", input: "你好\u200b\u200d\u2060", wantText: "你好", wantDropped: []string{"零宽字符"}},
		{name: "旗帜emoji标签字符保留", input: "旗帜\U000e0067\U000e007f", wantText: "旗帜\U000e0067\U000e007f"},
		{name: "紧挨汉字外文默认只记suspect", input: "你好привет", wantText: "你好привет", wantSuspect: []string{"外文碎片（不在群里，没删）"}},
		{name: "紧挨汉字外文开启DropForeign删除", input: "你好привет", opts: Options{DropForeign: true}, wantText: "你好", wantDropped: []string{"外文碎片"}},
		{name: "隔空格外文只记suspect不删", input: "你好 привет", opts: Options{DropForeign: true}, wantText: "你好 привет", wantSuspect: []string{"外文碎片（前面隔着空格，没删）"}},
		{name: "前文已有外文不误伤", input: "привет 你好привет", opts: Options{DropForeign: true}, wantText: "привет 你好привет"},
		{name: "落单右引号剥掉", input: "真的吗”", wantText: "真的吗", wantDropped: []string{"落单的右引号"}},
		{name: "配对引号保留", input: "她说“真的吗”", wantText: "她说“真的吗”"},
		{name: "半角引号配对右引号保留", input: `她说"真的吗”`, wantText: `她说"真的吗”`},
		{name: "单个句尾顿号剥掉", input: "今天去公园、", wantText: "今天去公园", wantDropped: []string{"句尾顿号"}},
		{name: "连续顿号不删记suspect", input: "嗯、、", wantText: "嗯、、", wantSuspect: []string{"句尾顿号（连着几个，没删）"}},
		{name: "多层混合尾部依次剥掉", input: "晚安、”\u200b\ue001 ", wantText: "晚安", wantDropped: []string{"私用区 / 未分配码位", "零宽字符", "落单的右引号", "句尾顿号"}},
		{name: "其他未分配码位只记suspect", input: "测试\u0378", wantText: "测试\u0378", wantSuspect: []string{"未分配码位（可能是新字符，没删）"}},
		{name: "末分句垃圾词记suspect", input: "哈哈，购彩计划", wantText: "哈哈，购彩计划", wantSuspect: []string{"垃圾词"}},
		{name: "句尾怪字巜记suspect", input: "怎么了巜", wantText: "怎么了巜", wantSuspect: []string{"怪字"}},
		{name: "纯中文后尾巴英文串记suspect", input: "今天天气真好abc!", wantText: "今天天气真好abc!", wantSuspect: []string{"英文串"}},
		{name: "前文有拉丁字母不算英文串", input: "Go语言很好abc", wantText: "Go语言很好abc"},
		{name: "连着四个非emoji符号记suspect", input: "哇★★★★", wantText: "哇★★★★", wantSuspect: []string{"符号串"}},
		{name: "emoji重复不算符号串", input: "哈哈😀😀😀😀", wantText: "哈哈😀😀😀😀"},
		{name: "落单粗体双星号记suspect", input: "强调**内容**尾巴**", wantText: "强调**内容**尾巴**", wantSuspect: []string{"**"}},
		{name: "配对粗体双星号和三星号不误报", input: "这是**正常**和***", wantText: "这是**正常**和***"},
	}

	kindList := func(hs []Hit) []string {
		if len(hs) == 0 {
			return nil
		}
		out := make([]string, len(hs))
		for i, h := range hs {
			out[i] = h.Kind
		}
		return out
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DropTailJunk(tc.input, tc.opts)
			if got.Text != tc.wantText {
				t.Errorf("Text = %q, want %q", got.Text, tc.wantText)
			}
			if gotD := kindList(got.Dropped); !reflect.DeepEqual(gotD, tc.wantDropped) {
				t.Errorf("Dropped = %v, want %v", gotD, tc.wantDropped)
			}
			if gotS := kindList(got.Suspect); !reflect.DeepEqual(gotS, tc.wantSuspect) {
				t.Errorf("Suspect = %v, want %v", gotS, tc.wantSuspect)
			}
		})
	}
}

func TestDropStrayBrackets(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  Brackets
	}{
		{name: "无括号", input: "正常句子", want: Brackets{Text: "正常句子"}},
		{name: "只有左括号走快路径", input: "【未闭合【两个", want: Brackets{Text: "【未闭合【两个", Lone: 2}},
		{name: "正常配对不动", input: "【通知】你好【嵌套【内】】", want: Brackets{Text: "【通知】你好【嵌套【内】】"}},
		{name: "句尾乱码括号删除", input: "晚安】【", want: Brackets{Text: "晚安", Dropped: 1}},
		{name: "标点前乱码括号删除", input: "好呀】【。再见】【！\n嗯】【”", want: Brackets{Text: "好呀。再见！\n嗯”", Dropped: 3}},
		{name: "后接正文不删记落单", input: "前面】【后面", want: Brackets{Text: "前面】【后面", Lone: 2}},
		{name: "配对后仍删末尾乱码", input: "【引用】正文】【", want: Brackets{Text: "【引用】正文", Dropped: 1}},
		{name: "落单右括号计数", input: "单个】结束", want: Brackets{Text: "单个】结束", Lone: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DropStrayBrackets(tc.input); got != tc.want {
				t.Errorf("DropStrayBrackets(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}

// 清两遍 = 清一遍（清理类变换幂等性不变量）
func TestIdempotent(t *testing.T) {
	samples := []string{
		"", "   ", "正常中文。", "你好\ue000\u200b”、", "你好привет", "你好 привет",
		"嗯、、", "晚安】【", "好呀】【。再见】【！", "前面】【后面", "【正常】尾巴】【\u200b",
		"测试\U0005ffff\uf8ff”", "强调**尾巴**", "哇★★★★", "怎么了巜",
	}
	for _, s := range samples {
		for _, o := range []Options{{}, {DropForeign: true}} {
			once := DropTailJunk(s, o).Text
			if twice := DropTailJunk(once, o).Text; twice != once {
				t.Errorf("DropTailJunk(%q, %+v) 非幂等：%q -> %q", s, o, once, twice)
			}
		}
		once := DropStrayBrackets(s).Text
		if twice := DropStrayBrackets(once).Text; twice != once {
			t.Errorf("DropStrayBrackets(%q) 非幂等：%q -> %q", s, once, twice)
		}
	}
}
