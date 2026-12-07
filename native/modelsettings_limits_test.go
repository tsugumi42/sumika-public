package main

import (
	"testing"
	"time"

	"sumika-native/internal/api"
)

func TestLimitValueFormatting(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		m    api.ModelOption
		want string
	}{
		{api.ModelOption{ContextWindow: 128000, MaxOutput: 32000, WindowSource: "provider", OutputSource: "default"}, "上下文 128K · 输出 32K（未知）"},
		{api.ModelOption{ContextWindow: 1050000, MaxOutput: 128000, WindowSource: "modelsdev", OutputSource: "user"}, "上下文 1.05M（资料库） · 输出 128K（手填）"},
		{api.ModelOption{ContextWindow: 8192, MaxOutput: 900, WindowSource: "provider", OutputSource: "provider"}, "上下文 8.2K · 输出 900"},
	} {
		if got := modelLimitValue(tc.m); got != tc.want {
			t.Errorf("得到 %q，想要 %q", got, tc.want)
		}
	}
	m := api.ModelOption{ProviderWindow: 272000, DevWindow: 1050000, ProviderOutput: 128000, DevOutput: 128000}
	if got := modelLimitDisagree(m); got != "上下文：服务商 272K，资料库 1.05M" {
		t.Errorf("两边不一样：%q", got)
	}
	if modelLimitDisagree(api.ModelOption{ProviderWindow: 1, DevWindow: 1}) != "" || modelLimitDisagree(api.ModelOption{ProviderWindow: 1}) != "" {
		t.Error("一样或只有一边说，不提示")
	}
	now := time.Now()
	for _, tc := range []struct {
		s    api.ModelsDevState
		want string
	}{
		{api.ModelsDevState{}, "已关闭"},
		{api.ModelsDevState{Enabled: true}, "还没有缓存"},
		{api.ModelsDevState{Enabled: true, Error: "x"}, "没取到，也没有缓存"},
		{api.ModelsDevState{Enabled: true, FetchedAt: now.Add(-3 * time.Hour)}, "3 小时前更新"},
		{api.ModelsDevState{Enabled: true, FetchedAt: now.Add(-3 * time.Hour), Error: "x"}, "没联网，用的是缓存 · 3 小时前更新"},
	} {
		if got := modelsDevStatus(tc.s, now); got != tc.want {
			t.Errorf("得到 %q，想要 %q", got, tc.want)
		}
	}
}
