package api

import (
	"context"
	"errors"
)

var (
	ErrLocalChatUnsupported = errors.New("只看历史：请先启动后台，再发送本地消息")
	ErrLocalChatBusy        = errors.New("这个会话正在生成，请先停止")
	ErrApprovalGone         = errors.New("审批已结束或不属于这个会话")
	ErrQuestionGone         = errors.New("这个问题已经结束了，或者不属于这个会话")
)

// LocalDraft 是一条发送请求当前步骤的完整草稿；Text 为空表示该步骤已落库。
// 回调只在该请求内有序，不依赖聊天库的失效通知。
type LocalDraft struct {
	TurnID string
	Step   int
	Text   string
	// CharacterID 只有本地群聊填：这段话是哪位成员的。
	CharacterID string
	// Reset 撤回这一步已经流出的字：模型中途失败、换备选重来。和“这一步存好了”（Text 为空）不是一回事。
	Reset bool
}

// LocalApproval 的身份全由后台绑定，显示文字不能用来判断权限。
type LocalApproval struct {
	ID, CharacterID                             string
	Key                                         ConversationKey
	Title, Tool, Subject, Why, Purpose, Preview string
	Notes                                       []string
	Options                                     []ApprovalChoice
	KindLabel                                   string
	ExpiresAt                                   int64
	// Whisper 不空：这张卡来自悄悄话处理那一轮（Key 是她的悄悄话会话，主窗口里没有这个会话）。
	// 界面把卡放在来源会话 Source 的窗口里，卡上 Notes 第一行写明来历。
	Whisper *ApprovalWhisper
}

// ApprovalWhisper 是悄悄话审批卡的来历：来源会话、批号、被指的角色。
type ApprovalWhisper struct {
	Source           ConversationKey
	Batch, Character string
}

// ApprovalChoice 是主人在确认卡上的回答。
type ApprovalChoice string

const (
	ApproveOnce ApprovalChoice = "once"
	ApproveDeny ApprovalChoice = "deny"
)

// LocalChat 是桌面可选的本地私聊入口。SendLocal 等整轮收尾，错误照实返回；
// ctx 取消同时取消尚未开始的回合。调用方在 worker 使用，不能阻塞界面线程。
// 不接受 actor、audience、权限或工作目录；这些由本机宿主绑定。
type LocalChat interface {
	SendLocal(context.Context, ConversationKey, string, func(LocalDraft)) error
	StopLocal(context.Context, ConversationKey) error
	WatchLocalApprovals(context.Context) (Subscription[[]LocalApproval], error)
	DecideLocal(context.Context, ConversationKey, string, ApprovalChoice) error
}

// LocalQuestionOption 是问题卡上的一个选项。
type LocalQuestionOption struct{ Label, Detail string }

// LocalQuestion 是她在一轮中间问主人的问题（规格-向主人提问）。身份由后台绑定；回答不是批准。
type LocalQuestion struct {
	ID, CharacterID string
	Key             ConversationKey
	Text            string
	Options         []LocalQuestionOption
	ExpiresAt       int64
}

// LocalAnswerSkip 是 AnswerLocal 的“先不答”。
const LocalAnswerSkip = -1

// LocalQuestions 是桌面可选的问题卡入口。AnswerLocal 的 option 从 0 数；
// 问题已结束、不属于这个会话、下标越界都返回 ErrQuestionGone。打字回答走 LocalInputs.SubmitLocal。
type LocalQuestions interface {
	WatchLocalQuestions(context.Context) (Subscription[[]LocalQuestion], error)
	AnswerLocal(context.Context, ConversationKey, string, int) error
}

// LocalImageChat 接收本机上传的图片字节，不接受路径、URL 或已有媒体 hash。
// 每消息最多 16 张、每张 20 MiB、合计 80 MiB；与 LocalChat 共用身份和生命周期。
type LocalImageChat interface {
	SendLocalImages(context.Context, ConversationKey, string, [][]byte, func(LocalDraft)) error
}
