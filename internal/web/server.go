// Package web serves the local smartria API used by the Matter bridge and the
// dashboard screens (Nest Hub, phone and PC browsers).
package web

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

type Server struct {
	Hub   *device.Hub
	Token string
	// Screens are further tokens, one per screen (the Nest Hub, a phone), so a
	// screen's token can be replaced without touching the bridge's.
	Screens []string
	// Home returns home.json for /api/home: rooms, favourites, night hours.
	// When it is nil or the file does not exist the answer is 404 and the
	// screen groups devices by kind instead.
	Home func() ([]byte, error)
	// UI is the version of the screen files (ui.Version). It opens every event
	// stream as a hello event, so an open screen reloads itself after a deploy.
	UI string
	// Art holds the screen's pictures (the family picture, the dog stickers on
	// the buttons), served by token at /api/art/{name}. They stay out of the
	// public repo and out of the open /ui/ files. Nil: none, the screen draws
	// plain icons.
	Art fs.FS
	// Photos holds the idle screen's photos (1024x600), listed at /api/photos
	// and served by token at /api/photos/{name}. Nil: the idle screen shows
	// the clock alone.
	Photos fs.FS
	Log    *slog.Logger
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /api/home", s.auth(s.home))
	mux.HandleFunc("GET /api/devices", s.auth(s.devices))
	mux.HandleFunc("POST /api/devices/{id}/command", s.auth(s.command))
	mux.HandleFunc("POST /api/devices/{id}/timer", s.auth(s.timer))
	mux.HandleFunc("GET /api/events", s.auth(s.events))
	mux.HandleFunc("GET /api/art/{name}", s.auth(s.art))
	mux.HandleFunc("GET /api/photos", s.auth(s.photos))
	mux.HandleFunc("GET /api/photos/{name}", s.auth(s.photo))
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		by := ""
		for i, t := range append([]string{s.Token}, s.Screens...) {
			// check every token, so the time taken does not tell which one is close
			if t != "" && subtle.ConstantTimeCompare([]byte(got), []byte(t)) == 1 {
				by = device.ByScreen
				if i == 0 {
					by = device.ByGoogle // the bridge's token
				}
			}
		}
		if by == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), senderKey{}, by)))
	}
}

type senderKey struct{}

// sender is who made the request: device.ByGoogle for the bridge's token,
// device.ByScreen for a screen's.
func sender(r *http.Request) string {
	by, _ := r.Context().Value(senderKey{}).(string)
	return by
}

// home serves home.json as it is on disk, read on every request so an edit
// shows on the next screen load without a restart.
func (s *Server) home(w http.ResponseWriter, _ *http.Request) {
	if s.Home == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no home.json"})
		return
	}
	b, err := s.Home()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no home.json"})
		return
	case err != nil:
		s.Log.Warn("home.json 읽기 실패", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read home.json"})
		return
	case !json.Valid(b):
		s.Log.Warn("home.json이 올바른 JSON이 아니다")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "home.json is not valid JSON"})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(b)
}

// agent shortens a User-Agent to what tells screens apart in the log.
func agent(ua string) string {
	switch {
	case strings.Contains(ua, "CrKey"):
		return "cast" // Nest Hub
	case strings.Contains(ua, "Mobile"):
		return "phone"
	case ua == "" || strings.HasPrefix(ua, "node"):
		return "bridge"
	}
	return "browser"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// devices lists all devices. complete is false until every device source has
// published all of its devices once (just after start); until then a device
// missing from the list may only be late, not removed.
func (s *Server) devices(w http.ResponseWriter, _ *http.Request) {
	complete := s.Hub.Complete() // 목록보다 먼저 읽는다. 사이에 준비되면 false로 보수적으로 답한다
	writeJSON(w, http.StatusOK, map[string]any{"devices": s.Hub.List(), "complete": complete})
}

func (s *Server) command(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var cmd device.Command
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&cmd); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json: " + err.Error()})
		return
	}
	err := s.Hub.CommandFrom(id, cmd, sender(r))
	switch {
	case errors.Is(err, device.ErrUnknownDevice):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown device " + id})
		return
	case err != nil:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	body, _ := json.Marshal(cmd)
	s.Log.Info("명령 받음", "device", id, "cmd", string(body), "from", r.RemoteAddr)
	d, _ := s.Hub.Get(id)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "device": d})
}

// timer sets or removes a device's off timer: {"minutes": 30, "speed": "medium"}.
// minutes 0 removes it; speed, if given, starts a device that is off.
func (s *Server) timer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Minutes int    `json:"minutes"`
		Speed   string `json:"speed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json: " + err.Error()})
		return
	}
	err := s.Hub.SetTimer(id, body.Minutes, body.Speed, sender(r))
	switch {
	case errors.Is(err, device.ErrUnknownDevice):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown device " + id})
		return
	case err != nil:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.Log.Info("타이머", "device", id, "minutes", body.Minutes, "speed", body.Speed, "from", r.RemoteAddr)
	d, _ := s.Hub.Get(id)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "device": d})
}

// artName is what /api/art serves: plain file names, no folders.
var artName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.(webp|png|jpg)$`)

// art serves one picture from Art.
func (s *Server) art(w http.ResponseWriter, r *http.Request) {
	servePicture(w, r, s.Art, r.PathValue("name"))
}

// photos lists the idle screen's photos by name.
func (s *Server) photos(w http.ResponseWriter, _ *http.Request) {
	names := []string{}
	if s.Photos != nil {
		es, _ := fs.ReadDir(s.Photos, ".")
		for _, e := range es {
			if !e.IsDir() && artName.MatchString(e.Name()) {
				names = append(names, e.Name())
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"photos": names})
}

// photo serves one photo from Photos.
func (s *Server) photo(w http.ResponseWriter, r *http.Request) {
	servePicture(w, r, s.Photos, r.PathValue("name"))
}

// servePicture sends one picture file from fsys, if the name is a plain picture name.
func servePicture(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	if fsys == nil || !artName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	// pictures change rarely; private: only this browser keeps them
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(b)
}

// events streams device changes as Server-Sent Events, starting with a snapshot.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, cancel := s.Hub.Subscribe()
	defer cancel()
	// one line per stream, to see how long a screen stays connected (Nest Hub, D3)
	start := time.Now()
	s.Log.Info("이벤트 연결", "from", r.RemoteAddr, "ua", agent(r.UserAgent()))
	defer func() {
		s.Log.Info("이벤트 끊김", "from", r.RemoteAddr, "after", time.Since(start).Round(time.Second))
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	send := func(d device.Device) error {
		b, _ := json.Marshal(d)
		_, err := fmt.Fprintf(w, "event: device\ndata: %s\n\n", b)
		fl.Flush()
		return err
	}
	// the bridge reads only device events; a screen compares ui with the one it loaded with
	hello, _ := json.Marshal(map[string]string{"ui": s.UI})
	if _, err := fmt.Fprintf(w, "event: hello\ndata: %s\n\n", hello); err != nil {
		return
	}
	for _, d := range s.Hub.List() {
		if send(d) != nil {
			return
		}
	}
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case d := <-ch:
			if send(d) != nil {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
