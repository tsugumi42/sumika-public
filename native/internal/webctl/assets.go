package webctl

import (
	"embed"
	"io/fs"
	"os"
	"strings"
)

//go:embed static
var embeddedStatic embed.FS

// staticFS serves embedded PWA assets by default, or live disk assets when SUMIKA_WEB_DIR
// points to an existing local directory for zero-rebuild frontend iteration.
func staticFS() fs.FS {
	if dir := strings.TrimSpace(os.Getenv("SUMIKA_WEB_DIR")); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return os.DirFS(dir)
		}
	}
	sub, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
