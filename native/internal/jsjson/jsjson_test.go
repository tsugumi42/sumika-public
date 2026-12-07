package jsjson

import (
	"math"
	"testing"
)

func TestParseAndStringify(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "null与布尔", input: `[null, true, false]`, want: `[null,true,false]`},
		{name: "整数与负零", input: `[0, -0, 1.0, -42, 3.14]`, want: `[0,0,1,-42,3.14]`},
		{name: "小数与科学记数边界", input: `[1e-6, 1e-7, 1e20, 1e21, -1e21, 1e-21]`, want: `[0.000001,1e-7,100000000000000000000,1e+21,-1e+21,1e-21]`},
		{name: "溢出数字写null", input: `[1e309, -1e309]`, want: `[null,null]`},
		{name: "字符串转义与HTML不转义", input: `"a\"b\\c\b\f\n\r\t\u0000\u001f<&>中文😀"`, want: `"a\"b\\c\b\f\n\r\t\u0000\u001f<&>中文😀"`},
		{name: "JS对象键序_数组下标按数值排前", input: `{"b":1,"10":2,"2":3,"0":4,"a":5,"01":6,"-1":7,"4294967294":8,"4294967295":9}`, want: `{"0":4,"2":3,"10":2,"4294967294":8,"b":1,"a":5,"01":6,"-1":7,"4294967295":9}`},
		{name: "重复键取后值且留在首次位置", input: `{"x":1,"y":2,"x":3}`, want: `{"x":3,"y":2}`},
		{name: "空容器与嵌套", input: `{"a":[],"b":{},"c":[{"2":true,"1":false}]}`, want: `{"a":[],"b":{},"c":[{"1":false,"2":true}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, err := Parse(tc.input)
			if err != nil {
				t.Fatalf("Parse(%s) 失败：%v", tc.input, err)
			}
			if got := Stringify(v); got != tc.want {
				t.Fatalf("Stringify = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestNumberSpecialValues(t *testing.T) {
	if got := Number_(math.NaN()); got != "null" {
		t.Errorf("NaN = %q, want null", got)
	}
	if got := Number_(math.Inf(1)); got != "null" {
		t.Errorf("+Inf = %q, want null", got)
	}
	if got := Number_(math.Inf(-1)); got != "null" {
		t.Errorf("-Inf = %q, want null", got)
	}
	if got := Number_(math.Copysign(0, -1)); got != "0" {
		t.Errorf("-0 = %q, want 0", got)
	}
}

func TestCanonicalWithoutAndIndent(t *testing.T) {
	a, err := Parse(`{"b":1,"a":{"2":true,"z":0,"a":1},"arr":[{"y":2,"x":1}]}`)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse(`{"a":{"z":0,"a":1,"2":true},"arr":[{"x":1,"y":2}],"b":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if sa, sb := Stringify(Canonical(a)), Stringify(Canonical(b)); sa != sb {
		t.Fatalf("Canonical 不一致：\n%s\n%s", sa, sb)
	}

	wo := Without(a, "b")
	if got := Stringify(wo); got != `{"a":{"2":true,"z":0,"a":1},"arr":[{"y":2,"x":1}]}` {
		t.Fatalf("Without = %s", got)
	}
	if got := Stringify(Without(Value{Kind: Array}, "x")); got != "{}" {
		t.Fatalf("非对象 Without = %s, want {}", got)
	}

	v, err := Parse(`{"empty":{},"arr":[],"nested":[1,{"k":"v"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	wantIndent := "{\n  \"empty\": {},\n  \"arr\": [],\n  \"nested\": [\n    1,\n    {\n      \"k\": \"v\"\n    }\n  ]\n}"
	if got := StringifyIndent(v, 2); got != wantIndent {
		t.Fatalf("StringifyIndent：\ngot:\n%s\nwant:\n%s", got, wantIndent)
	}
}

// 值后面除了空白不能有别的：JSON.parse 都报错（以前 Go 把"后面解析出错"当成正常结束，坏参数照样执行）
func TestParseTrailingAndInvalid(t *testing.T) {
	for _, s := range []string{"", " ", `{"a":1}#`, `{"a":1} {"b":2}`, `[1]x`, `{"a":1}}`, `"x"'`, `[1,]`, `{"a":}`} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q 应该不合法", s)
		}
	}
	for _, s := range []string{"{\"a\":1}  \n", "[1]\t", " 2 "} {
		if _, err := Parse(s); err != nil {
			t.Errorf("%q 应该合法：%v", s, err)
		}
	}
}
