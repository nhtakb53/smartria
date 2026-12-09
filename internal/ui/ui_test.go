package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesScreen(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("GET /ui/", Handler())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cases := []struct {
		path, wantType, wantCache, wantBody string
	}{
		{"/ui/", "text/html", "no-cache", `<script type="module" src="app.js">`},
		{"/ui/app.js", "javascript", "no-cache", "new Store("},
		{"/ui/view/rooms.js", "javascript", "no-cache", "export function buildRooms"},
		{"/ui/style.css", "text/css", "no-cache", ".room-temp"},
		{"/ui/view/idle.js", "javascript", "no-cache", "export function startIdle"},
		{"/ui/fonts/fonts.css", "text/css", "max-age=86400", `font-family:"Plex KR"`},
		{"/ui/fonts/plex-kr-400-94.woff2", "font/woff2", "max-age=86400", "wOF2"},
	}
	for _, c := range cases {
		res, err := http.Get(srv.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("%s: HTTP %d", c.path, res.StatusCode)
			continue
		}
		// browsers refuse ES modules served with a non-JavaScript type
		if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, c.wantType) {
			t.Errorf("%s: Content-Type %q, want %q", c.path, ct, c.wantType)
		}
		if cc := res.Header.Get("Cache-Control"); cc != c.wantCache {
			t.Errorf("%s: Cache-Control %q, want %q", c.path, cc, c.wantCache)
		}
		if !strings.Contains(string(body), c.wantBody) {
			t.Errorf("%s: body lacks %q", c.path, c.wantBody)
		}
	}
}
