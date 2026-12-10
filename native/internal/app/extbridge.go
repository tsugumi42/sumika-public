package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/extbridge"
)

func (a *App) extBridgeStore() (*extbridge.Store, error) {
	a.extStoreOnce.Do(func() {
		fp := filepath.Join(a.paths.Root, "go", "plugins", "ext-bridge.json")
		a.extStore, a.extStoreErr = extbridge.NewStore(fp)
	})
	return a.extStore, a.extStoreErr
}

func (a *App) openExtBridge() error {
	if _, err := a.extBridgeStore(); err != nil {
		return err
	}
	bound, err := a.outlet.BindAutomation(extbridge.ID)
	if err != nil {
		return err
	}
	a.extOutlet = bound
	return nil
}

func (a *App) extBridgeOutletDecision(character string, conv types.Conversation) (mode, reason string) {
	if a.character == "" || character != a.character {
		return channel.ModeRecord, "角色与当前 QQ 接收账号不匹配"
	}
	st, err := a.extBridgeStore()
	if err != nil || st == nil || !st.Get().Allows(conv) {
		return channel.ModeRecord, "当前会话未开启外部工具回复权限"
	}
	if conv.Channel != "qq" {
		return channel.ModeRecord, "不是 QQ 会话"
	}
	if conv.Scene == types.ScenePrivate && conv.Self != a.account {
		return channel.ModeRecord, "不是当前 QQ 接收账号的私聊"
	}
	if a.hardLinkQQCheck == nil {
		return channel.ModeRecord, "QQ 自动化发送门未装配"
	}
	return a.hardLinkQQCheck(conv)
}

func (a *App) checkExtBridgeParts(character string, conv types.Conversation, parts []types.Part) error {
	if mode, why := a.extBridgeOutletDecision(character, conv); mode != channel.ModeSpeak {
		if why == "" {
			why = "当前会话未放行外部工具回复"
		}
		return errors.New(why)
	}
	if len(parts) == 0 {
		return errors.New("外部工具回复内容为空")
	}
	st, err := a.extBridgeStore()
	if err != nil || st == nil {
		return errors.New("外部桥接配置尚未就绪")
	}
	maxRunes := st.Get().MaxTextRunes
	for _, p := range parts {
		if p.Kind != types.PartMessage || len(p.Body) == 0 {
			return errors.New("外部工具回复仅允许发送纯文本消息")
		}
		for _, seg := range p.Body {
			if seg.Kind != types.BodyText {
				return errors.New("外部工具回复仅允许发送纯文本段")
			}
			if utf8.RuneCountInString(seg.Text) > maxRunes {
				return fmt.Errorf("外部工具回复超过最大长度限制（%d 字符）", maxRunes)
			}
		}
	}
	return nil
}

func parseQQConversation(raw, selfAccount string) (types.Conversation, error) {
	s := strings.TrimSpace(raw)
	if !extbridge.IsValidQQConversation(s) {
		return types.Conversation{}, errors.New("conversation 必须是 qq:group:<号> 或 qq:private:<号>")
	}
	if strings.HasPrefix(s, "qq:group:") {
		return types.Conversation{
			Channel: "qq",
			Scene:   types.SceneGroup,
			ID:      strings.TrimPrefix(s, "qq:group:"),
		}, nil
	}
	return types.Conversation{
		Channel: "qq",
		Scene:   types.ScenePrivate,
		Self:    selfAccount,
		ID:      strings.TrimPrefix(s, "qq:private:"),
	}, nil
}

// ExtBridgeConfig returns the active external bridge configuration.
func (r *DesktopReader) ExtBridgeConfig(ctx context.Context) (extbridge.Config, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return extbridge.Config{}, err
	}
	defer done()
	st, err := r.desk.app.extBridgeStore()
	if err != nil {
		return extbridge.Config{}, err
	}
	return st.Get(), nil
}

// SaveExtBridgeConfig validates, persists, and hot-reloads the external bridge configuration.
func (r *DesktopReader) SaveExtBridgeConfig(ctx context.Context, cfg extbridge.Config) (extbridge.Config, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return extbridge.Config{}, err
	}
	defer done()
	st, err := r.desk.app.extBridgeStore()
	if err != nil {
		return extbridge.Config{}, err
	}
	return st.Save(cfg)
}

// SendExtReply validates and submits a guarded plain-text QQ reply requested by a local external tool.
func (r *DesktopReader) SendExtReply(ctx context.Context, req extbridge.ReplyRequest) (extbridge.ReplyResult, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return extbridge.ReplyResult{}, err
	}
	defer done()

	a := r.desk.app
	if a.extOutlet == nil {
		return extbridge.ReplyResult{}, errors.New("当前处于存档或未接收模式，无法发送 QQ 外部回复")
	}
	st, err := a.extBridgeStore()
	if err != nil {
		return extbridge.ReplyResult{}, err
	}
	cfg := st.Get()
	conv, err := parseQQConversation(req.Conversation, a.account)
	if err != nil {
		return extbridge.ReplyResult{}, err
	}
	if !cfg.Allows(conv) {
		return extbridge.ReplyResult{}, errors.New("当前会话未开启外部工具回复白名单")
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return extbridge.ReplyResult{}, errors.New("回复内容不能为空")
	}
	if utf8.RuneCountInString(text) > cfg.MaxTextRunes {
		return extbridge.ReplyResult{}, fmt.Errorf("回复内容超过上限（%d 字符）", cfg.MaxTextRunes)
	}

	// Anti-loop check: if a sourceSeq is referenced, verify the stored event is human-originated.
	if req.SourceSeq > 0 && a.set != nil {
		if qqStore, err := a.set.For("qq"); err == nil && qqStore != nil {
			if ev, ok, err := qqStore.EventRow(conv.String(), req.SourceSeq); err == nil && ok {
				if (ev.ActorKind != "human" && ev.ActorKind != "owner") || strings.HasPrefix(ev.Origin, "automation:") {
					return extbridge.ReplyResult{}, errors.New("拒绝回复非人类或自动化消息（防自循环）")
				}
			}
		}
	}

	part := types.Part{
		Kind:      types.PartMessage,
		SourceSeq: req.SourceSeq,
		Quote:     strings.TrimSpace(req.QuoteEventID),
		Body:      []types.BodySegment{{Kind: types.BodyText, Text: text}},
	}
	parts := []types.Part{part}
	if err := a.checkQQSend(a.character, extbridge.Origin, conv, parts); err != nil {
		return extbridge.ReplyResult{}, err
	}

	now := a.now()
	if err := st.CheckAndReserve(conv.String(), req.DedupeKey, now); err != nil {
		return extbridge.ReplyResult{}, err
	}
	if _, err := a.extOutlet.Submit(ctx, a.character, conv, parts, nil); err != nil {
		st.Release(conv.String(), req.DedupeKey, now)
		return extbridge.ReplyResult{}, err
	}
	return extbridge.ReplyResult{
		Accepted:     true,
		Conversation: conv.String(),
		SourceSeq:    req.SourceSeq,
		Quoted:       part.Quote != "",
		DedupeKey:    strings.TrimSpace(req.DedupeKey),
	}, nil
}
