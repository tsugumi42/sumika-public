package app

import (
	"context"
	"testing"

	"sumika-native/internal/turn"
)

// 插件清单只把 failed 的交给环境项，别的状态不报。
func TestFailedPlugins(t *testing.T) {
	t.Parallel()
	got := failedPlugins([]turn.PluginStatus{
		{ID: "memory", State: "active"},
		{ID: "calendar", State: "failed", Err: "bad config"},
		{ID: "weather", State: "off"},
	})
	if len(got) != 1 || got[0].ID != "calendar" || got[0].Err != "bad config" {
		t.Fatalf("只该报 calendar：%+v", got)
	}
}

// 后台不在接收模式时运行部分返回零值，宿主会按“后台没开/只看历史”记 unknown。
func TestEnvInputsOutsideReceive(t *testing.T) {
	t.Parallel()
	a := &App{opt: Options{Mode: Archive}}
	in := a.EnvInputs(context.Background())
	if in.Gateway.Available || in.Embed.Available || in.Backup.Available || in.MCP.Available {
		t.Fatalf("archive 不该有运行部分：%+v", in)
	}
}
