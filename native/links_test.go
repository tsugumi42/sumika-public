package main

import (
	"testing"

	"sumika-native/internal/api"
)

func TestMessageLinkExtraction(t *testing.T) {
	t.Parallel()
	v := view("link", "human", "编的名字", "看 https://example.com/a?utm_source=x 和 https://example.com/b", t0)
	for _, key := range []api.ConversationKey{demoKey("console:a"), demoKey("home:room"), demoKey("qq:private:200"), demoKey("qq:group:1001")} {
		m := msgFromView(key, v, charOf)
		if len(m.links) != 2 || m.links[0].Clean != "https://example.com/a" || m.links[1].Clean != "https://example.com/b" {
			t.Fatalf("场合 %+v 链接 %v", key, m.links)
		}
	}
}
