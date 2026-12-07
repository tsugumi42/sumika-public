package main

// 界面测试的公用小工具：编展示 DTO 与文本精确匹配。

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"

	"sumika-native/internal/api"
)

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func clickAt(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("找不到 %q", label)
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

func countElements(t *testing.T, tt *ui.Tester) int {
	t.Helper()
	rt := reflect.ValueOf(tt).Elem().FieldByName("rt")
	if !rt.IsValid() || rt.IsNil() {
		t.Fatal("tester runtime missing")
	}
	access := rt.Elem().FieldByName("access")
	reflect.NewAt(access.Type(), unsafe.Pointer(access.UnsafeAddr())).Elem().SetBool(true)
	tt.Frame()
	return int(rt.Elem().FieldByName("accessNodes").Int())
}

func saveShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	img := tt.Image()
	if img == nil {
		t.Fatal("no image")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	t.Logf("shot %s %dx%d", path, b.Dx(), b.Dy())
}

func localUIGroup(t *testing.T, h *localUIHarness, name string) api.ConversationKey {
	t.Helper()
	g, err := h.a.reader.(api.LocalGroupWriter).CreateLocalGroup(context.Background(), api.LocalGroupCreate{Name: name, Characters: []string{"char00", "char01"}})
	if err != nil {
		t.Fatal(err)
	}
	h.a.keys[g.Key.Conversation] = g.Key
	return g.Key
}

func chain(t *testing.T, n, quoter, target int) []*msg {
	t.Helper()
	var vs []api.MessageView
	for i := range n {
		v := view(fmt.Sprint("m", i), "human", "某人", fmt.Sprintf("第 %d 条", i), t0+int64(i)*600_000)
		if i == quoter {
			v = quoting(v, fmt.Sprint("m", target), "某人", fmt.Sprintf("第 %d 条", target), true)
		}
		vs = append(vs, v)
	}
	return msgsOf(t, vs...)
}

func centerOf(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }

// hasExact 屏幕上有没有一段完全等于 s 的文字（tt.HasText 是子串匹配，“2” 会命中 “12:00”）。
func hasExact(tt *ui.Tester, s string) bool {
	for _, x := range tt.Texts() {
		if x == s {
			return true
		}
	}
	return false
}

var t0 = time.Date(2026, 10, 26, 12, 0, 0, 0, time.Local).UnixMilli()

// view 编一条展示 DTO：actorKind 决定在哪一边（QQ 会话里 character 在右）。
func view(id, actorKind, name, text string, at int64) api.MessageView {
	k := demoKey("qq:group:1001")
	return api.MessageView{
		Ref: api.EventRef{Conversation: k, Event: api.EventKey{Platform: "qq", EventID: id}},
		Seq: at, Version: 1, ActorKind: actorKind, ActorID: actorKind + "-" + name, DisplayName: name, Kind: "message",
		Origin: map[string]string{"character": "character", "owner": "owner"}[actorKind], CreatedAt: at, Text: text,
		Segments: []api.DisplaySegment{{Kind: "text", Text: text}},
	}
}

// quoting 编一条引用了 target 的消息；ready 为假时原消息读不到。
func quoting(v api.MessageView, target, who, text string, ready bool) api.MessageView {
	k := v.Ref.Conversation
	ref := api.EventRef{Conversation: k, Event: api.EventKey{Platform: "qq", EventID: target}}
	v.ReplyTo = &ref
	if ready {
		v.Reply = api.Result[api.QuoteView]{State: api.Ready, Value: api.QuoteView{Ref: ref, DisplayName: who, Text: text}}
	} else {
		v.Reply.State = api.Unsupported
	}
	return v
}

func msgsOf(t *testing.T, vs ...api.MessageView) []*msg {
	t.Helper()
	var out []*msg
	for _, v := range vs {
		out = append(out, msgFromView(demoKey("qq:group:1001"), v, charOf))
	}
	return out
}
