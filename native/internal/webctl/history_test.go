package webctl

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sumika-native/internal/api"
	"sumika-native/internal/applog"
)

type fakeSub[T any] struct {
	ch chan api.Snapshot[T]
}

func (s *fakeSub[T]) Updates() <-chan api.Snapshot[T] { return s.ch }
func (s *fakeSub[T]) Close()                          {}

type fakeHistoryReader struct {
	convs []api.ConversationView
	msgs  map[string][]api.MessageView
	media map[string]api.MediaView
}

func (r *fakeHistoryReader) WatchOverview(_ context.Context, _ api.OverviewRequest) (api.Subscription[api.Overview], error) {
	ch := make(chan api.Snapshot[api.Overview], 1)
	ch <- api.Snapshot[api.Overview]{
		Version: 1,
		Result: api.Result[api.Overview]{
			State: api.Ready,
			Value: api.Overview{Conversations: api.List[api.ConversationView]{Items: r.convs}},
		},
	}
	return &fakeSub[api.Overview]{ch: ch}, nil
}

func (r *fakeHistoryReader) ReadMessages(_ context.Context, req api.ConversationRequest, _ api.Cursor) (api.Result[api.MessagePage], error) {
	list := r.msgs[req.Key.Conversation]
	var hw int64
	for _, m := range list {
		if m.Seq > hw {
			hw = m.Seq
		}
	}
	return api.Result[api.MessagePage]{
		State: api.Ready,
		Value: api.MessagePage{
			List:      api.List[api.MessageView]{Items: list},
			HighWater: hw,
		},
	}, nil
}

func (r *fakeHistoryReader) WatchConversation(context.Context, api.ConversationRequest) (api.Subscription[api.ConversationSnapshot], error) {
	return nil, nil
}
func (r *fakeHistoryReader) ReadMedia(_ context.Context, ref api.MediaRef, _ api.MediaTier) (api.Result[api.MediaView], error) {
	mv, ok := r.media[ref.Hash]
	if !ok {
		return api.Result[api.MediaView]{State: api.Failed}, http.ErrMissingFile
	}
	return api.Result[api.MediaView]{State: api.Ready, Value: mv}, nil
}
func (r *fakeHistoryReader) ReadFaceIndex(context.Context) (api.Result[api.List[api.FaceView]], error) {
	return api.Result[api.List[api.FaceView]]{}, nil
}
func (r *fakeHistoryReader) ReadFacePNG(context.Context, string) (api.Result[api.MediaView], error) {
	return api.Result[api.MediaView]{}, nil
}
func (r *fakeHistoryReader) ReadSettings(context.Context) (api.Result[api.Settings], error) {
	return api.Result[api.Settings]{}, nil
}
func (r *fakeHistoryReader) WatchRuntime(context.Context) (api.Subscription[api.RuntimeView], error) {
	return nil, nil
}

func TestHistoryAndAutoRecognitionImageAPI(t *testing.T) {
	hash := strings.Repeat("a", 64)
	gKey := api.ConversationKey{Platform: "qq", Channel: "qq", Scene: "group", Conversation: "qq:group:10001"}
	evRef := api.EventRef{Conversation: gKey, Event: api.EventKey{Platform: "qq", EventID: "ev-img-1"}}
	imgMsg := api.MessageView{
		Ref:         evRef,
		Seq:         42,
		CreatedAt:   1700000000000,
		ActorKind:   "user",
		ActorID:     "u-1",
		DisplayName: "群友甲",
		Text:        "看图",
		Segments: []api.DisplaySegment{
			{
				Kind:   "image",
				Width:  1920,
				Height: 1080,
				Media:  &api.MediaRef{Source: evRef, Hash: hash},
			},
		},
	}
	textMsg := api.MessageView{
		Ref:         api.EventRef{Conversation: gKey, Event: api.EventKey{Platform: "qq", EventID: "ev-txt-1"}},
		Seq:         41,
		CreatedAt:   1699999999000,
		ActorKind:   "user",
		ActorID:     "u-2",
		DisplayName: "群友乙",
		Text:        "纯文字消息",
	}

	rd := &fakeHistoryReader{
		convs: []api.ConversationView{
			{Key: gKey, Title: "测试识图群", Last: &imgMsg},
			{Key: api.ConversationKey{Platform: "local", Channel: "console", Scene: "private", Conversation: "console:char1"}, Title: "本地私聊应过滤"},
		},
		msgs: map[string][]api.MessageView{
			"qq:group:10001": {textMsg, imgMsg},
		},
		media: map[string]api.MediaView{
			hash: {Bytes: []byte("PNGDATA"), MIME: "image/png", Size: 7},
		},
	}

	fb := &fakeBackend{logsRoot: applog.New(nil, time.Now), reader: rd}
	srv := New(fb, Options{Port: 7720})
	h := srv.Handler()

	// 1. Conversations endpoint filters to QQ only.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/history/conversations", nil)
	req.Host = "localhost:7720"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("conversations = %d: %s", rec.Code, rec.Body.String())
	}
	var convResp struct {
		Conversations []historyConvItem `json:"conversations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &convResp); err != nil || len(convResp.Conversations) != 1 || !convResp.Conversations[0].LastHasImage {
		t.Fatalf("unexpected conversations payload: %s", rec.Body.String())
	}

	// 2. Recent images endpoint returns flat recognition items with fetchable media URL.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "http://localhost:7720/api/history/images/recent?sinceSeq=41", nil)
	req2.Host = "localhost:7720"
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("recent images = %d: %s", rec2.Code, rec2.Body.String())
	}
	var imgResp struct {
		Images []historyImageItem `json:"images"`
		MaxSeq int64              `json:"maxSeq"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &imgResp); err != nil || len(imgResp.Images) != 1 || imgResp.MaxSeq != 42 {
		t.Fatalf("unexpected recent images payload: %s", rec2.Body.String())
	}

	// 3. Fetching the returned image URL delivers raw image bytes and MIME type.
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "http://localhost:7720"+imgResp.Images[0].URL, nil)
	req3.Host = "localhost:7720"
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || rec3.Header().Get("Content-Type") != "image/png" || rec3.Body.String() != "PNGDATA" {
		t.Fatalf("media fetch failed: code=%d ct=%q body=%q", rec3.Code, rec3.Header().Get("Content-Type"), rec3.Body.String())
	}
}
