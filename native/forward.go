package main

// 合并转发状态机与后台取数（由 workbench_forward.go 在工作台右栏渲染）。

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
	"sumika-native/internal/loadstate"
)

type forwardLayer struct {
	request     api.ForwardRequest
	view        api.ForwardView
	msgs        []*msg
	list        ui.ListState
	busy, dirty bool
	load        loadstate.Loader
}

type forwardViewState struct {
	open         bool
	stack        []*forwardLayer
	cancel       context.CancelFunc
	active       *forwardLayer
	gen          uint64
	warning      string
	imgs         *imageStore
	cancelImages context.CancelFunc
	rendering    *forwardLayer
	rowAt        int
	downloads    downloadStore
	viewerUp     bool
}

func (f *forwardViewState) visible() bool { return f.open }

// 取消时就在界面线程结束忙状态；旧回调只凭请求代次判断，不能再改这一层。
func (f *forwardViewState) cancelRead() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
		f.active.busy = false
		f.active.load.Cancel()
		f.active.dirty = true
		f.active = nil
	}
	f.gen++
}

func (a *app) stopForward() {
	a.forward.downloads.reset()
	a.forward.cancelRead()
	if a.forward.cancelImages != nil {
		a.forward.cancelImages()
		a.forward.cancelImages = nil
	}
	a.forward.imgs = nil
	a.forward.open = false
	a.forward.stack = nil
}

func (a *app) openForward(source api.EventRef, id string, via []string) {
	f := &a.forward
	if len(via) == 0 {
		a.stopForward()
	}
	for _, ancestor := range via {
		if ancestor == id {
			f.warning = "这条聊天记录已经在上层，不再重复打开"
			return
		}
	}
	if len(via) >= 10 {
		f.warning = "更里面的聊天记录不再展开（最多 10 层）"
		return
	}
	f.open = true
	f.warning = ""
	layer := &forwardLayer{request: api.ForwardRequest{Source: source, ID: id, Via: append([]string(nil), via...)}, view: api.ForwardView{ID: id, State: "fetching"}}
	f.stack = append(f.stack, layer)
	if id == "" {
		layer.view.State = "empty_id"
		return
	}
	a.loadForward(layer, true)
}

func (a *app) loadForward(layer *forwardLayer, fetch bool) {
	if layer.busy {
		return
	}
	reader, ok := a.reader.(api.ForwardReader)
	if !ok {
		layer.view.State = "not_receiving"
		return
	}
	f := &a.forward
	f.cancelRead()
	ctx, cancel := context.WithCancel(a.base())
	f.cancel, f.active = cancel, layer
	gen := f.gen
	layer.busy = true
	layer.load.Begin()
	layer.dirty = false
	sourceGen := a.srcGen
	actions, canFetch := a.reader.(api.ForwardActions)
	a.goBG(func() {
		defer cancel()
		result, err := reader.ReadForward(ctx, layer.request)
		if err == nil && fetch && result.Value.State != "ready" && canFetch {
			result, err = actions.FetchForward(ctx, layer.request, time.Minute)
		}
		if ctx.Err() != nil {
			return
		}
		var messages []*msg
		if err == nil {
			for i, n := range result.Value.Nodes {
				messages = append(messages, forwardNodeMsg(layer.request, n, i))
			}
		}
		a.post(func() {
			if !f.open || f.gen != gen || a.srcGen != sourceGen {
				return
			}
			layer.busy = false
			if err != nil {
				layer.load.Fail()
			} else {
				layer.load.Succeed()
			}
			f.cancel, f.active = nil, nil
			if err != nil {
				layer.view = result.Value
				if layer.view.State == "" {
					layer.view = api.ForwardView{ID: layer.request.ID, State: "unavailable"}
				}
			} else {
				layer.view, layer.msgs = result.Value, messages
			}
			if layer.dirty {
				a.loadForward(layer, false)
			}
		})
	})
}

func (a *app) refreshForward() {
	f := &a.forward
	if !f.open || len(f.stack) == 0 {
		return
	}
	for _, layer := range f.stack {
		layer.dirty = true
	}
	layer := f.stack[len(f.stack)-1]
	if !layer.busy {
		a.loadForward(layer, false)
	}
}

func forwardNodeMsg(req api.ForwardRequest, n api.ForwardNode, index int) *msg {
	v := api.MessageView{Ref: req.Source, ActorID: n.UID, ActorKind: "human", DisplayName: n.Name, CreatedAt: n.At, Segments: n.Segments}
	// 转发节点固定是外来普通发送者，不查询本地角色表。
	m := msgFromView(req.Source.Conversation, v, nil)
	m.id = fmt.Sprintf("forward:%s:%d", req.ID, index)
	m.source = req.Source
	m.forwardPath = append(append([]string(nil), req.Via...), req.ID)
	m.mine, m.md = false, false
	for _, d := range n.Segments {
		if d.Kind == "reply" {
			text := d.Summary
			if text == "" {
				text = "[回复了一条消息]"
			}
			m.quote = &quote{ok: true, preview: true, who: "引用的消息", text: oneLine(maskRawMentions(text))}
		}
	}
	return m
}

func forwardStateText(v api.ForwardView) string {
	switch v.State {
	case "ready":
		if v.Missing > 0 {
			return fmt.Sprintf("还有 %d 条没取下来", v.Missing)
		}
		return fmt.Sprintf("共 %d 条", len(v.Nodes))
	case "fetching":
		if v.Depth > 1 {
			return fmt.Sprintf("正在取回第 %d 层…", v.Depth)
		}
		return "正在从 QQ 取回聊天记录…"
	case "not_receiving":
		return "现在没在接收 QQ，没法取回这条聊天记录。开始接收后再点开。"
	case "refused":
		return "QQ 连接还没核验通过，暂时不取。"
	case "timeout":
		return "QQ 没有及时回话。"
	case "not_connected", "connection_lost":
		return "和 QQ 的连接还没准备好。"
	case "too_large":
		return "这条聊天记录太大，没有显示"
	}
	return "QQ 那边已经取不到这条聊天记录了（可能过期了）。"
}

func forwardTitle(v api.ForwardView) string {
	names := []string{}
	seen := map[string]bool{}
	for _, n := range v.Nodes {
		if n.Name != "" && !seen[n.Name] {
			seen[n.Name] = true
			names = append(names, n.Name)
		}
	}
	if len(names) == 0 {
		return "聊天记录"
	}
	if len(names) > 3 {
		return names[0] + "和" + names[1] + "等的聊天记录"
	}
	title := names[0]
	for _, n := range names[1:] {
		title += "和" + n
	}
	return title + "的聊天记录"
}
