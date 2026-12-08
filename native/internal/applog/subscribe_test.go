package applog

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestSubscribeReceivesRedactedEntries(t *testing.T) {
	fixed := time.Date(2026, 12, 8, 12, 0, 0, 0, time.Local)
	root := New(nil, func() time.Time { return fixed })
	root.SetRedact(func(s string) string {
		return strings.ReplaceAll(s, "SECRET", "***")
	})

	ch, unsub := root.Subscribe(4)
	defer unsub()

	root.Logf(App)("token is SECRET")
	root.Warnf(Snowluma)("reconnecting")
	root.Debugf(App)("filtered out at info level")

	got1 := <-ch
	if got1.Level != "INFO" || got1.Module != "app" || got1.Message != "token is ***" || !got1.Time.Equal(fixed) {
		t.Fatalf("unexpected first entry: %+v", got1)
	}
	got2 := <-ch
	if got2.Level != "WARN" || got2.Module != "snowluma" || got2.Message != "reconnecting" {
		t.Fatalf("unexpected second entry: %+v", got2)
	}

	unsub()
	if _, ok := <-ch; ok {
		t.Fatalf("expected channel to be closed after unsubscribe")
	}
}

func TestSubscribeDoesNotBlockWhenFull(t *testing.T) {
	root := New(nil, time.Now)
	ch, unsub := root.Subscribe(1)
	defer unsub()

	root.SetLevel(slog.LevelDebug)
	for i := 0; i < 10; i++ {
		root.Logf(Desk)("line %d", i)
	}

	got := <-ch
	if got.Message != "line 0" {
		t.Fatalf("expected first buffered entry line 0, got %q", got.Message)
	}
}
