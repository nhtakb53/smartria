package web

import (
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nhtakb53/smartria/internal/device"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func get(t *testing.T, url, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestDevicesSaysWhetherListIsComplete(t *testing.T) {
	hub := device.NewHub()
	hub.Expect("shome")
	hub.Put(device.Device{ID: "pc", Kind: device.KindSwitch, Name: "컴퓨터", Online: true}, nil)
	srv := httptest.NewServer((&Server{Hub: hub, Token: "t", Log: quiet()}).Handler())
	defer srv.Close()

	list := func() (n int, complete bool) {
		var body struct {
			Devices  []device.Device `json:"devices"`
			Complete bool            `json:"complete"`
		}
		if err := json.NewDecoder(get(t, srv.URL+"/api/devices", "t").Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return len(body.Devices), body.Complete
	}

	if n, complete := list(); n != 1 || complete {
		t.Fatalf("before sHome is ready: %d devices, complete=%v; want 1, false", n, complete)
	}
	hub.Ready("shome")
	if _, complete := list(); !complete {
		t.Fatal("complete=false after every source is ready")
	}
}

func TestScreenTokens(t *testing.T) {
	srv := httptest.NewServer((&Server{Hub: device.NewHub(), Token: "bridge", Screens: []string{"hub", ""}, Log: quiet()}).Handler())
	defer srv.Close()
	for _, c := range []struct {
		token string
		want  int
	}{{"bridge", 200}, {"hub", 200}, {"", 401}, {"wrong", 401}} {
		if got := get(t, srv.URL+"/api/devices", c.token).StatusCode; got != c.want {
			t.Errorf("token %q: HTTP %d, want %d", c.token, got, c.want)
		}
	}
}

func TestHome(t *testing.T) {
	var file []byte
	var err error
	s := &Server{Hub: device.NewHub(), Token: "t", Log: quiet(), Home: func() ([]byte, error) { return file, err }}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	file = []byte(`{"rooms":[]}`)
	res := get(t, srv.URL+"/api/home", "t")
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || string(body) != `{"rooms":[]}` {
		t.Fatalf("home.json: HTTP %d %s", res.StatusCode, body)
	}
	if got := get(t, srv.URL+"/api/home", "").StatusCode; got != 401 {
		t.Errorf("without a token: HTTP %d, want 401 (home.json holds names)", got)
	}
	file, err = nil, fs.ErrNotExist
	if got := get(t, srv.URL+"/api/home", "t").StatusCode; got != 404 {
		t.Errorf("no file: HTTP %d, want 404", got)
	}
	file, err = []byte(`{"rooms":`), nil
	if got := get(t, srv.URL+"/api/home", "t").StatusCode; got != 500 {
		t.Errorf("broken file: HTTP %d, want 500", got)
	}
}
