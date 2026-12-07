package store

import (
	"sumika-native/internal/paths"
	"testing"
)

func TestEcosystemJournalFailuresAndUnknown(t *testing.T) {
	t.Parallel()
	p, err := paths.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	set, err := OpenGo(p, "local")
	if err != nil {
		t.Fatal(err)
	}
	repo := EcosystemStore{DB: set.TraceStore().Trace}
	defer set.Close()
	quota := []WebQuota{{Dimension: "fixture", Window: "root", Limit: 1, Amount: 1}}
	if err := repo.WebDispatch(t.Context(), "first", "fixture-owner", "fixture-root", 1000000, quota); err != nil {
		t.Fatal(err)
	}
	if err := repo.WebSettle(t.Context(), "first", nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.WebDispatch(t.Context(), "second", "fixture-owner", "fixture-root", 1000000, quota); err == nil {
		t.Fatal("unknown 消费返还")
	}
	if err := set.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repo.WebDispatch(t.Context(), "third", "fixture-owner", "fixture-root", 1000000, quota); err == nil {
		t.Fatal("数据库不可写仍准入")
	}
}
