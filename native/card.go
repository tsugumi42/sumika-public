package main

import (
	"net/url"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// 可替换浏览器入口让 Tester 不启动真实浏览器；打开失败只记录主机，不记录可能带令牌的地址或错误原文。
var openBrowser = func(c *ui.Context, raw string, done func(error)) { c.OpenURLThen(raw, done) }

func (a *app) openLink(c *ui.Context, raw string) {
	if strings.ContainsAny(raw, `\`) || strings.ContainsFunc(raw, unicode.IsControl) {
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || !(strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) {
		return
	}
	openBrowser(c, raw, func(err error) {
		if err != nil {
			a.rm.log("打开链接失败，主机 %s", u.Hostname())
		}
	})
}
