package main

// 模型页的“模型上下文和输出”一节（ADR-334）：每个模型一行可展开，展开后直接加减覆盖或恢复。
// 来源角标：服务商报的不加字（默认情况），手填写“手填”，models.dev 补的写“资料库”，谁都没给写“未知”。
import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sumika-native/internal/api"
)

// limitCount 把令牌数写短：128000 → 128K，1050000 → 1.05M
func limitCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%gM", float64(n/10_000)/100)
	case n >= 1000:
		return fmt.Sprintf("%gK", math.Round(float64(n)/100)/10)
	}
	return fmt.Sprint(n)
}

// limitTag 是来源角标：服务商报的不加字
func limitTag(source string) string {
	switch source {
	case "user":
		return "（手填）"
	case "modelsdev":
		return "（资料库）"
	case "default":
		return "（未知）"
	}
	return ""
}

// modelLimitValue 是一行右边的字：上下文和单次输出，各带来源角标
func modelLimitValue(m api.ModelOption) string {
	return fmt.Sprintf("上下文 %s%s · 输出 %s%s", limitCount(m.ContextWindow), limitTag(m.WindowSource), limitCount(m.MaxOutput), limitTag(m.OutputSource))
}

// modelLimitDisagree 在服务商和资料库说的不一样时写出两边的数；一样或只有一边说时是空
func modelLimitDisagree(m api.ModelOption) string {
	var parts []string
	if m.ProviderWindow > 0 && m.DevWindow > 0 && m.ProviderWindow != m.DevWindow {
		parts = append(parts, fmt.Sprintf("上下文：服务商 %s，资料库 %s", limitCount(m.ProviderWindow), limitCount(m.DevWindow)))
	}
	if m.ProviderOutput > 0 && m.DevOutput > 0 && m.ProviderOutput != m.DevOutput {
		parts = append(parts, fmt.Sprintf("输出：服务商 %s，资料库 %s", limitCount(m.ProviderOutput), limitCount(m.DevOutput)))
	}
	if m.DevMixed && m.WindowSource == "modelsdev" {
		parts = append(parts, "资料库里各家说法不一致，取了最小的")
	}
	return strings.Join(parts, "；")
}

// modelsDevStatus 是资料库那一行右边的字
func modelsDevStatus(s api.ModelsDevState, now time.Time) string {
	switch {
	case !s.Enabled:
		return "已关闭"
	case s.FetchedAt.IsZero() && s.Error != "":
		return "没取到，也没有缓存"
	case s.FetchedAt.IsZero():
		return "还没有缓存"
	}
	age := now.Sub(s.FetchedAt)
	when := "刚刚更新"
	switch {
	case age >= 48*time.Hour:
		when = fmt.Sprintf("%d 天前更新", int(age.Hours()/24))
	case age >= time.Hour:
		when = fmt.Sprintf("%d 小时前更新", int(age.Hours()))
	case age >= time.Minute:
		when = fmt.Sprintf("%d 分钟前更新", int(age.Minutes()))
	}
	if s.Error != "" {
		return "没联网，用的是缓存 · " + when
	}
	return when
}

func (a *app) modelLimitsSection(c *ui.Context) {
	s := &a.models
	k := a.kit(c)
	a.settingsHeading(c, "模型的上下文和输出")
	status := modelsDevStatus(s.view.ModelsDev, time.Now())
	a.settingsRow(c.Key("models-dev"), "模型资料库", settingsRowOptions{Value: status, MutedValue: true, Disabled: s.busy || s.writer == nil || !s.view.ModelsDev.Enabled, OnActivate: func() { a.modelJob(modelTarget{}, nil, true) }})
	if s.view.ModelsDev.Error != "" {
		a.modelNote(c, "资料库没取到："+s.view.ModelsDev.Error, true)
	}
	for _, m := range s.view.Models {
		a.modelLimitInline(c, k, m)
	}
}
