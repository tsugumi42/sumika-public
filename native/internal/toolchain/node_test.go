package toolchain

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFindNodeInPrefersPath(t *testing.T) {
	got, err := findNodeIn(
		func(name string) (string, error) {
			if name == "node" {
				return filepath.Join("bin", "node"), nil
			}
			return "", errors.New("not found")
		},
		func(string) bool { return false },
		"", "", "",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join("bin", "node") {
		t.Fatalf("got %q, want %q", got, filepath.Join("bin", "node"))
	}
}

func TestFindNodeInFallsBackToStandardDirOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows fallback only")
	}
	dir := t.TempDir()
	want := filepath.Join(dir, "nodejs", "node.exe")
	got, err := findNodeIn(
		func(string) (string, error) { return "", errors.New("missing") },
		func(p string) bool { return p == want },
		dir, "", "",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFindNodeInMissing(t *testing.T) {
	_, err := findNodeIn(
		func(string) (string, error) { return "", errors.New("missing") },
		func(string) bool { return false },
		"", "", "",
	)
	if !errors.Is(err, ErrNodeNotFound) {
		t.Fatalf("got err %v, want ErrNodeNotFound", err)
	}
}
