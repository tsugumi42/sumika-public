package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/segview"
)

func TestWorkbenchDrawsMessage(t *testing.T) {
	t.Parallel()
	a := &app{sel: "c", msgs: []*msg{{
		id: "m", who: "访客", text: "隔离的句子", blocks: segview.TextBlocks("隔离的句子"),
	}}}
	a.list = a.newList()
	tt := ui.NewTester(func(c *ui.Context) { a.workbenchChat(c) }, 900, 600)
	tt.Frame()
	if _, ok := tt.Find("隔离的句子"); !ok {
		t.Fatal("message missing")
	}
}
