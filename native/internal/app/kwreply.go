package app

import (
	"context"
	"errors"
	"path/filepath"

	"sumika-native/internal/applog"
	"sumika-native/internal/channel"
	"sumika-native/internal/channel/types"
	"sumika-native/internal/kwreply"
	"sumika-native/internal/linkexpand"
)

func (a *App) keywordReplyStore() (*kwreply.Store, error) {
	a.kwStoreOnce.Do(func() {
		fp := filepath.Join(a.paths.Root, "go", "plugins", "keyword-reply.json")
		a.kwStore, a.kwStoreErr = kwreply.NewStore(fp)
	})
	return a.kwStore, a.kwStoreErr
}

func (a *App) openKeywordReply() error {
	st, err := a.keywordReplyStore()
	if err != nil {
		return err
	}
	bound, err := a.outlet.BindAutomation(kwreply.ID)
	if err != nil {
		return err
	}
	pl, err := kwreply.New(kwreply.Options{
		Store:  st,
		Outlet: bound,
		Admit:  a.admitLink,
		Permit: a.permitKeywordReply,
		Clock:  a.clock(),
		Now:    a.now,
		Logf:   a.logfFor(applog.Channel),
		Warnf:  a.warnFor(applog.Channel),
	})
	if err != nil {
		return err
	}
	a.kwReply = pl
	return nil
}

func (a *App) closeKeywordReply() {
	if a.kwReply != nil {
		a.kwReply.Close()
	}
}

func (a *App) onKeywordStored(s channel.Stored) {
	if a.kwReply != nil {
		a.kwReply.OnStored(s)
	}
}

func (a *App) recallKeywordReply(conv types.Conversation, seq int64) {
	if a.kwReply != nil {
		a.kwReply.Recall(conv, seq)
	}
}

func (a *App) kwReplyOutletDecision(character string, conv types.Conversation) (mode, reason string) {
	if a.character == "" || character != a.character {
		return channel.ModeRecord, "角色与当前 QQ 接收账号不匹配"
	}
	st, err := a.keywordReplyStore()
	if err != nil || st == nil || !st.Get().Allows(conv) {
		return channel.ModeRecord, "这个会话未开启关键词回复"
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

func (a *App) checkKeywordParts(character string, conv types.Conversation, parts []types.Part) error {
	if mode, why := a.kwReplyOutletDecision(character, conv); mode != channel.ModeSpeak {
		if why == "" {
			why = "当前会话未放行关键词回复"
		}
		return errors.New(why)
	}
	if len(parts) == 0 {
		return errors.New("关键词回复内容为空")
	}
	for _, p := range parts {
		if p.Kind != types.PartMessage || len(p.Body) == 0 {
			return errors.New("关键词回复仅允许发送纯文本消息")
		}
		for _, seg := range p.Body {
			if seg.Kind != types.BodyText {
				return errors.New("关键词回复仅允许发送纯文本段")
			}
		}
	}
	return nil
}

func (a *App) permitKeywordReply(s channel.Stored, parts []types.Part) error {
	if !a.admitLink(s) {
		return errors.New("源消息不属于可触发的当前 QQ 接收消息")
	}
	return a.checkQQSend(s.Character, kwreply.Origin, s.Inbound.Conv, parts)
}

// KeywordReplyConfig returns the active keyword-reply configuration.
func (r *DesktopReader) KeywordReplyConfig(ctx context.Context) (kwreply.Config, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return kwreply.Config{}, err
	}
	defer done()
	st, err := r.desk.app.keywordReplyStore()
	if err != nil {
		return kwreply.Config{}, err
	}
	return st.Get(), nil
}

// SaveKeywordReplyConfig validates, persists, and hot-reloads keyword-reply rules.
func (r *DesktopReader) SaveKeywordReplyConfig(ctx context.Context, cfg kwreply.Config) (kwreply.Config, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return kwreply.Config{}, err
	}
	defer done()
	st, err := r.desk.app.keywordReplyStore()
	if err != nil {
		return kwreply.Config{}, err
	}
	return st.Save(cfg)
}

// LinkMediaCacheStats reports the current short-lived link media reuse cache metrics.
func (r *DesktopReader) LinkMediaCacheStats(ctx context.Context) (linkexpand.MediaCacheStats, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return linkexpand.MediaCacheStats{}, err
	}
	defer done()
	if r.desk.app.linkMedia == nil {
		return linkexpand.MediaCacheStats{}, nil
	}
	return r.desk.app.linkMedia.Stats(), nil
}

// ClearLinkMediaCache evicts all currently cached link images and videos.
func (r *DesktopReader) ClearLinkMediaCache(ctx context.Context) (int, error) {
	ctx, done, err := r.enterModels(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	if r.desk.app.linkMedia == nil {
		return 0, nil
	}
	return r.desk.app.linkMedia.ClearCache(), nil
}
