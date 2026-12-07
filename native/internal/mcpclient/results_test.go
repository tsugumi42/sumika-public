package mcpclient

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"sumika-native/internal/kernel"
)

func TestMemoryResultStoreScopeAndUTF8Paging(t *testing.T) {
	store := NewMemoryResultStore()
	scopeA := kernel.Scope{
		CharacterID: "char", Conversation: "console:char", ScopeID: "console:char",
		Platform: "local", Channel: "console", Scene: "private",
		AccountID: "desktop", ActorKind: "owner", ActorID: "owner",
	}
	scopeB := scopeA
	scopeB.Conversation = "console:other"
	scopeB.ScopeID = "console:other"

	body := strings.Repeat("铃花测试😀", 40)
	ref, err := store.Put(t.Context(), kernel.Invocation{Scope: scopeA, RunID: "run-1", ToolID: "tool-1"}, "application/json", bytes.NewBufferString(body), true)
	if err != nil {
		t.Fatal(err)
	}
	if !ref.Complete || ref.Bytes != int64(len(body)) {
		t.Fatalf("unexpected ref: %+v", ref)
	}
	if _, err := store.Read(t.Context(), scopeB, ref.ID, 0, 32); !errors.Is(err, ErrDenied) {
		t.Fatalf("other scope must be denied, got %v", err)
	}
	var rebuilt strings.Builder
	var offset int64
	for {
		page, err := store.Read(t.Context(), scopeA, ref.ID, offset, 17)
		if err != nil {
			t.Fatal(err)
		}
		if !utf8.ValidString(page.Text) {
			t.Fatalf("invalid utf-8 slice at %d..%d", page.Start, page.End)
		}
		rebuilt.WriteString(page.Text)
		if page.EOF {
			break
		}
		if page.Next <= offset {
			t.Fatalf("paging did not advance: offset=%d next=%d", offset, page.Next)
		}
		offset = page.Next
	}
	if rebuilt.String() != body {
		t.Fatalf("rebuilt mismatch: got %d bytes, want %d bytes", rebuilt.Len(), len(body))
	}
}
