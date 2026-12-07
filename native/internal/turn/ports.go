package turn

import (
	"context"
	"time"

	"sumika-native/internal/jsjson"
	"sumika-native/internal/kernel"
	"sumika-native/internal/llm"
	"sumika-native/internal/llm/chat"
	"sumika-native/internal/tools"
)

const (
	// AudienceAny 表示工具不限听众（由插件自身的 For 再进一步过滤）。
	AudienceAny = ""
	// AudienceOwnerConsole 表示工具仅限主人 × 本地主窗口私聊使用。
	AudienceOwnerConsole = "owner-console"

	defaultToolTimeout = 30 * time.Second
)

// ToolSpec 是单个工具的运行时元数据，直接由工具注册时声明（不再依赖外部策略表）。
type ToolSpec struct {
	Audience string
	Parallel bool
	Timeout  time.Duration
	Mutating bool
}

func (s ToolSpec) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return defaultToolTimeout
}

func builtinSpec(name string, args jsjson.Value) ToolSpec {
	switch name {
	case "clipboard":
		if v, ok := args.Obj["action"]; ok && v.Kind == jsjson.String && v.Str == "read" {
			return ToolSpec{Audience: AudienceOwnerConsole, Parallel: true, Timeout: 10 * time.Second}
		}
		return ToolSpec{Audience: AudienceOwnerConsole, Timeout: 10 * time.Second, Mutating: true}
	case "open":
		return ToolSpec{Audience: AudienceOwnerConsole, Timeout: 30 * time.Second, Mutating: true}
	case "notify":
		return ToolSpec{Audience: AudienceOwnerConsole, Timeout: 10 * time.Second}
	default:
		return ToolSpec{Audience: AudienceOwnerConsole, Timeout: 60 * time.Second, Mutating: true}
	}
}

// ToolGate 是工具执行前的可选准入/确认门（例如桌面确认卡）。
// 为 nil 时，已通过 Audience 与 Tool.For 校验的插件工具直接放行；需要确认的内置桌面工具（open、clipboard write）拒绝执行。
type ToolGate interface {
	Allow(ctx context.Context, call ToolCall) (denyReason string)
}

// ModelCaller 是统一记账的模型端口，不能由消费者绕回原始 transport。
type ModelCaller interface {
	StreamChat(context.Context, kernel.Invocation, chat.Request, func(llm.Event)) (llm.Result, error)
}

// PreparedCall 冻结宿主解析的目标；插件不能自行放宽听众边界。
type PreparedCall struct {
	Invocation kernel.Invocation
	Name       string
	Args       jsjson.Value
	Spec       ToolSpec
	Binding    string
	Valid      func() bool
	Execute    func(context.Context) (tools.Result, error)
	Note       string        // 执行之后追加给模型的一句状态；步骤记录和界面不带它
	Recheck    func() string // 真正执行前再查一遍；空是还作数
	Rule       string        // 这一步的放行说明（给界面看）
}

// Refusal 是准入阶段的正常结局（主人没批准、目标变了、调错了）：作为这个工具的结果交回模型，不算这一轮出错。
type Refusal struct{ Text string }

func (r Refusal) Error() string { return r.Text }
