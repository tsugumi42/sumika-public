package app

import (
	"slices"
	"testing"

	"sumika-native/internal/audience"
)

// 验证联网插件已独立于 ecosystem 直接装配进回合内核：开启 web.enabled 时，仅所有者本地私聊可见 web_search / web_fetch / wiki_lookup，群聊与 QQ 不可见。
func TestStandaloneWebPluginMountedAndScoped(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.extraConfig = "web:\n  enabled: true\n"
	e.writeConfig(testToken)
	a := e.open()
	t.Cleanup(func() { a.Close() })

	privateAud := audience.Audience{Channel: "console", Scene: "private", PrivateOK: true, OwnerAsked: true, Conversation: "console:" + testChar}
	groupAud := audience.Audience{Channel: "console", Scene: "group", PrivateOK: true, Conversation: "console:group:demo"}
	qqAud := audience.Audience{Channel: "qq", Scene: "private", PrivateOK: true, OwnerAsked: true, Conversation: "qq:private:" + testAccount + ":" + testOwner}

	privateTools := a.hub.ToolNames(privateAud)
	for _, want := range []string{"web_search", "web_fetch", "wiki_lookup"} {
		if !slices.Contains(privateTools, want) {
			t.Fatalf("开启 web 后本地私聊缺少工具 %s：%v", want, privateTools)
		}
	}
	for name, aud := range map[string]audience.Audience{"本地群聊": groupAud, "QQ 私聊": qqAud} {
		got := a.hub.ToolNames(aud)
		for _, forbidden := range []string{"web_search", "web_fetch", "wiki_lookup"} {
			if slices.Contains(got, forbidden) {
				t.Errorf("%s 不应看到联网工具 %s：%v", name, forbidden, got)
			}
		}
	}
	if a.webOrder == nil || a.webBalances == nil || a.webSvc == nil {
		t.Fatalf("联网服务组件未完整挂载：svc=%v order=%v balances=%v", a.webSvc != nil, a.webOrder != nil, a.webBalances != nil)
	}
}
