// Package web serves the local smartria API used by the Matter bridge and,
// later, the Nest Hub screen.
package web

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

type Server struct {
	Hub   *device.Hub
	Token string
	Log   *slog.Logger
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /api/devices", s.auth(s.devices))
	mux.HandleFunc("POST /api/devices/{id}/command", s.auth(s.command))
	mux.HandleFunc("GET /api/events", s.auth(s.events))
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if s.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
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
	err := s.Hub.Command(id, cmd)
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

// events streams device changes as Server-Sent Events, starting with a snapshot.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, cancel := s.Hub.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	send := func(d device.Device) error {
		b, _ := json.Marshal(d)
		_, err := fmt.Fprintf(w, "event: device\ndata: %s\n\n", b)
		fl.Flush()
		return err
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
