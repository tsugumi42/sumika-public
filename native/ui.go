package main

// 根视图入口：统一由 winshell.Kit 工作台外壳绘制全部五个导航页面（本地、QQ、记忆、运行、设置）。
import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *app) view(c *ui.Context) {
	a.downloads.beginFrame()
	defer a.downloads.endFrame()
	a.applyLook(c)
	a.secretsFrame() // 恢复码的清理由这一帧管，不靠设置页停在哪个标签
	a.publishViewing()
	a.memSync() // 记忆页的订阅只在它在前台时活着
	a.runSync() // 运行页的订阅同理：用量、存储标签不在前台就没有定时器
	a.windowView(c)
}

func (a *app) windowView(c *ui.Context) {
	if a.rail != 4 {
		a.models.leave()
		a.linkSettings.leave()
	}
	a.workbenchView(c, a.look.dark)
	a.chatImageWindow(c)
}

// capReason 某个能力没接上的原因（后台给的）；没给就用默认说法。
func (a *app) capReason(name, fallback string) string {
	for _, cp := range a.caps {
		if cp.Name == name && cp.Reason != "" {
			return cp.Reason
		}
	}
	return fallback
}

const unnamedConv = "未命名的会话"

func convName(cv conv) string {
	if strings.TrimSpace(cv.Title) == "" {
		return unnamedConv
	}
	return cv.Title
}
