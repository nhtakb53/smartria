// Package ui holds the dashboard screen used by the Nest Hub, a wall tablet and
// phone or PC browsers: plain HTML, CSS and ES modules with no build step,
// embedded in the binary. See docs/dashboard.md.
package ui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"sync"
)

//go:embed static
var static embed.FS

// Version is a short hash of every screen file. The server sends it when a
// screen connects, and a screen that loaded other files reloads itself.
var Version = sync.OnceValue(func() string {
	h := sha256.New()
	_ = fs.WalkDir(static, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := static.ReadFile(path)
		if err != nil {
			return err
		}
		h.Write([]byte(path + "\x00"))
		h.Write(b)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
})

func init() {
	// not in Go's built-in table; the type a system file gives varies
	_ = mime.AddExtensionType(".woff2", "font/woff2")
}

// Handler serves the screen files under /ui/. The files hold no secrets, so
// they need no token; the page sends its token with every API call.
func Handler() http.Handler {
	sub, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // the embed pattern above guarantees the folder
	}
	files := http.FileServerFS(sub)
	return http.StripPrefix("/ui", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/fonts/") {
			// font slices only change with a new font version: keep them a day
			w.Header().Set("Cache-Control", "max-age=86400")
		} else {
			// Embedded files carry no modification time, so there is nothing to
			// revalidate against: ask for a fresh copy each time. They are small.
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	}))
}
