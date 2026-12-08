package webctl

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sumika-native/internal/api"
)

type historyConvItem struct {
	Conversation string `json:"conversation"`
	Platform     string `json:"platform"`
	Channel      string `json:"channel"`
	Scene        string `json:"scene"`
	Title        string `json:"title"`
	Unread       int    `json:"unread"`
	LastTime     int64  `json:"lastTime,omitempty"`
	LastSeq      int64  `json:"lastSeq,omitempty"`
	LastText     string `json:"lastText,omitempty"`
	LastSender   string `json:"lastSender,omitempty"`
	LastHasImage bool   `json:"lastHasImage"`
}

type historyImageItem struct {
	Conversation string   `json:"conversation,omitempty"`
	Title        string   `json:"title,omitempty"`
	Scene        string   `json:"scene,omitempty"`
	EventID      string   `json:"eventId"`
	Seq          int64    `json:"seq"`
	CreatedAt    int64    `json:"createdAt"`
	ActorKind    string   `json:"actorKind,omitempty"`
	ActorID      string   `json:"actorId,omitempty"`
	SenderName   string   `json:"senderName,omitempty"`
	Text         string   `json:"text,omitempty"`
	Hash         string   `json:"hash"`
	Width        int      `json:"width,omitempty"`
	Height       int      `json:"height,omitempty"`
	Animated     bool     `json:"animated,omitempty"`
	Sticker      bool     `json:"sticker,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	Size         int64    `json:"size,omitempty"`
	Forward      []string `json:"forward,omitempty"`
	URL          string   `json:"url"`
	ThumbURL     string   `json:"thumbUrl"`
}

type historyMessageItem struct {
	EventID     string             `json:"eventId"`
	Seq         int64              `json:"seq"`
	CreatedAt   int64              `json:"createdAt"`
	ActorKind   string             `json:"actorKind"`
	ActorID     string             `json:"actorId"`
	DisplayName string             `json:"displayName"`
	Text        string             `json:"text"`
	Recalled    bool               `json:"recalled,omitempty"`
	Images      []historyImageItem `json:"images"`
}

func qqKeyOf(conv string) (api.ConversationKey, bool) {
	conv = strings.TrimSpace(conv)
	switch {
	case strings.HasPrefix(conv, "qq:group:"):
		return api.ConversationKey{Platform: "qq", Channel: "qq", Scene: "group", Conversation: conv}, true
	case strings.HasPrefix(conv, "qq:private:"):
		return api.ConversationKey{Platform: "qq", Channel: "qq", Scene: "private", Conversation: conv}, true
	default:
		return api.ConversationKey{}, false
	}
}

func mediaURLFor(ref api.MediaRef, tier int) string {
	q := url.Values{}
	q.Set("conversation", ref.Source.Conversation.Conversation)
	q.Set("eventId", ref.Source.Event.EventID)
	q.Set("hash", ref.Hash)
	if tier > 0 {
		q.Set("tier", strconv.Itoa(tier))
	}
	if len(ref.Forward) > 0 {
		q.Set("forward", strings.Join(ref.Forward, ","))
	}
	return "/api/history/media?" + q.Encode()
}

func extractImagesFromSegments(m api.MessageView, convTitle, scene string, segs []api.DisplaySegment, seen map[string]bool) []historyImageItem {
	var out []historyImageItem
	for _, seg := range segs {
		if seg.Media == nil || len(seg.Media.Hash) != 64 {
			continue
		}
		if seg.Kind != "image" && seg.Kind != "sticker" && !(seg.Kind == "file" && seg.FileKind == "image") {
			continue
		}
		dedupKey := seg.Media.Source.Event.EventID + ":" + seg.Media.Hash + ":" + strings.Join(seg.Media.Forward, "/")
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		out = append(out, historyImageItem{
			Conversation: m.Ref.Conversation.Conversation,
			Title:        convTitle,
			Scene:        scene,
			EventID:      m.Ref.Event.EventID,
			Seq:          m.Seq,
			CreatedAt:    m.CreatedAt,
			ActorKind:    m.ActorKind,
			ActorID:      m.ActorID,
			SenderName:   m.DisplayName,
			Text:         m.Text,
			Hash:         seg.Media.Hash,
			Width:        seg.Width,
			Height:       seg.Height,
			Animated:     seg.Animated,
			Sticker:      seg.Sticker || seg.Kind == "sticker",
			Summary:      seg.Summary,
			Size:         seg.Size,
			Forward:      append([]string(nil), seg.Media.Forward...),
			URL:          mediaURLFor(*seg.Media, 0),
			ThumbURL:     mediaURLFor(*seg.Media, 512),
		})
	}
	return out
}

func extractMessageImages(m api.MessageView, convTitle, scene string) []historyImageItem {
	seen := map[string]bool{}
	out := extractImagesFromSegments(m, convTitle, scene, m.Segments, seen)
	if out == nil {
		out = []historyImageItem{}
	}
	return out
}

func snapshotOverview(ctx context.Context, r api.Reader, limit int) (api.Overview, error) {
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sub, err := r.WatchOverview(qctx, api.OverviewRequest{Limit: limit})
	if err != nil {
		return api.Overview{}, err
	}
	defer sub.Close()
	select {
	case snap, ok := <-sub.Updates():
		if !ok {
			return api.Overview{}, context.Canceled
		}
		if snap.Result.Err != nil {
			return api.Overview{}, snap.Result.Err
		}
		return snap.Result.Value, nil
	case <-qctx.Done():
		return api.Overview{}, qctx.Err()
	}
}

func (s *Server) handleHistoryConversations(w http.ResponseWriter, r *http.Request) {
	rd := s.b.Reader()
	if rd == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "历史数据库尚未就绪")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	ov, err := snapshotOverview(r.Context(), rd, limit)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	items := make([]historyConvItem, 0, len(ov.Conversations.Items))
	for _, c := range ov.Conversations.Items {
		if c.Key.Platform != "qq" {
			continue
		}
		it := historyConvItem{
			Conversation: c.Key.Conversation,
			Platform:     c.Key.Platform,
			Channel:      c.Key.Channel,
			Scene:        c.Key.Scene,
			Title:        c.Title,
			Unread:       c.Unread,
		}
		if c.Last != nil {
			it.LastTime = c.Last.CreatedAt
			it.LastSeq = c.Last.Seq
			it.LastText = c.Last.Text
			it.LastSender = c.Last.DisplayName
			it.LastHasImage = len(extractMessageImages(*c.Last, c.Title, c.Key.Scene)) > 0
		}
		items = append(items, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"conversations": items,
		"hasMore":       ov.Conversations.HasMore,
	})
}

func (s *Server) handleHistoryMessages(w http.ResponseWriter, r *http.Request) {
	rd := s.b.Reader()
	if rd == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "历史数据库尚未就绪")
		return
	}
	conv := strings.TrimSpace(r.URL.Query().Get("conversation"))
	key, ok := qqKeyOf(conv)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "conversation 必须是 qq:group:<号> 或 qq:private:<号>")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 300 {
			limit = n
		}
	}
	var sinceSeq int64
	if raw := strings.TrimSpace(r.URL.Query().Get("sinceSeq")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			sinceSeq = n
		}
	}
	imagesOnly := r.URL.Query().Get("imagesOnly") == "1" || strings.EqualFold(r.URL.Query().Get("imagesOnly"), "true")
	cursor := api.Cursor(strings.TrimSpace(r.URL.Query().Get("cursor")))

	res, err := rd.ReadMessages(r.Context(), api.ConversationRequest{Key: key, Limit: limit}, cursor)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	page := res.Value
	msgs := make([]historyMessageItem, 0, len(page.Items))
	for _, m := range page.Items {
		if sinceSeq > 0 && m.Seq <= sinceSeq {
			continue
		}
		imgs := extractMessageImages(m, "", key.Scene)
		if imagesOnly && len(imgs) == 0 {
			continue
		}
		msgs = append(msgs, historyMessageItem{
			EventID:     m.Ref.Event.EventID,
			Seq:         m.Seq,
			CreatedAt:   m.CreatedAt,
			ActorKind:   m.ActorKind,
			ActorID:     m.ActorID,
			DisplayName: m.DisplayName,
			Text:        m.Text,
			Recalled:    m.Recalled,
			Images:      imgs,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"conversation": conv,
		"messages":     msgs,
		"nextCursor":   string(page.NextCursor),
		"hasMore":      page.HasMore,
		"highWater":    page.HighWater,
	})
}

// handleHistoryRecentImages provides a flat, tool-friendly stream of recent QQ images
// (optionally filtered by conversation and sinceSeq) for external image-recognition consumers.
func (s *Server) handleHistoryRecentImages(w http.ResponseWriter, r *http.Request) {
	rd := s.b.Reader()
	if rd == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "历史数据库尚未就绪")
		return
	}
	limit := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	var sinceSeq int64
	if raw := strings.TrimSpace(r.URL.Query().Get("sinceSeq")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			sinceSeq = n
		}
	}
	conv := strings.TrimSpace(r.URL.Query().Get("conversation"))

	type target struct {
		key   api.ConversationKey
		title string
		limit int
	}
	var targets []target
	if conv != "" {
		key, ok := qqKeyOf(conv)
		if !ok {
			writeJSONError(w, http.StatusBadRequest, "conversation 必须是 qq:group:<号> 或 qq:private:<号>")
			return
		}
		targets = []target{{key: key, title: conv, limit: min(max(limit*4, 60), 300)}}
	} else {
		ov, err := snapshotOverview(r.Context(), rd, 30)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		for _, c := range ov.Conversations.Items {
			if c.Key.Platform != "qq" {
				continue
			}
			targets = append(targets, target{key: c.Key, title: c.Title, limit: 40})
			if len(targets) >= 15 {
				break
			}
		}
	}

	collected := []historyImageItem{}
	var maxSeq int64 = sinceSeq
	for _, tg := range targets {
		res, err := rd.ReadMessages(r.Context(), api.ConversationRequest{Key: tg.key, Limit: tg.limit}, "")
		if err != nil {
			continue
		}
		if res.Value.HighWater > maxSeq {
			maxSeq = res.Value.HighWater
		}
		for _, m := range res.Value.Items {
			if m.Seq > maxSeq {
				maxSeq = m.Seq
			}
			if sinceSeq > 0 && m.Seq <= sinceSeq {
				continue
			}
			imgs := extractMessageImages(m, tg.title, tg.key.Scene)
			collected = append(collected, imgs...)
		}
	}

	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].CreatedAt != collected[j].CreatedAt {
			return collected[i].CreatedAt > collected[j].CreatedAt
		}
		return collected[i].Seq > collected[j].Seq
	})
	if len(collected) > limit {
		collected = collected[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"images": collected,
		"maxSeq": maxSeq,
	})
}

func (s *Server) handleHistoryMedia(w http.ResponseWriter, r *http.Request) {
	rd := s.b.Reader()
	if rd == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "历史数据库尚未就绪")
		return
	}
	conv := strings.TrimSpace(r.URL.Query().Get("conversation"))
	key, ok := qqKeyOf(conv)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "无效的 conversation 参数")
		return
	}
	eventID := strings.TrimSpace(r.URL.Query().Get("eventId"))
	hash := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("hash")))
	if eventID == "" || len(hash) != 64 {
		writeJSONError(w, http.StatusBadRequest, "缺少有效的 eventId 或 hash 参数")
		return
	}
	tier := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("tier")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "无效的 tier 参数")
			return
		}
		tier = n
	}
	var forward []string
	if raw := strings.TrimSpace(r.URL.Query().Get("forward")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				forward = append(forward, p)
			}
		}
	}

	ref := api.MediaRef{
		Source: api.EventRef{
			Conversation: key,
			Event:        api.EventKey{Platform: key.Platform, EventID: eventID},
		},
		Hash:    hash,
		Forward: forward,
	}
	res, err := rd.ReadMedia(r.Context(), ref, api.MediaTier(tier))
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	mime := res.Value.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Value.Bytes)
}
