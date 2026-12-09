package web

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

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

// switcher turns a device on or off right away, like a fast wallpad.
type switcher struct{ hub *device.Hub }

func (s switcher) Command(id string, c device.Command) error {
	d, _ := s.hub.Get(id)
	d.State.On = *c.On
	s.hub.Put(d, nil)
	return nil
}

func TestCommandSaysWhoChangedIt(t *testing.T) {
	hub := device.NewHub()
	hub.Put(device.Device{ID: "light-01", Kind: device.KindLight, Online: true}, switcher{hub})
	srv := httptest.NewServer((&Server{Hub: hub, Token: "bridge", Screens: []string{"hub"}, Log: quiet()}).Handler())
	defer srv.Close()
	for _, c := range []struct{ token, body, by string }{
		{"hub", `{"on":true}`, device.ByScreen},
		{"bridge", `{"on":false}`, device.ByGoogle},
	} {
		req, _ := http.NewRequest("POST", srv.URL+"/api/devices/light-01/command", strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer "+c.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		d, _ := hub.Get("light-01")
		if res.StatusCode != 202 || d.Changed == nil || d.Changed.By != c.by {
			t.Fatalf("token %q: HTTP %d, changed %+v; want by %q", c.token, res.StatusCode, d.Changed, c.by)
		}
	}
}

func TestEventsStartWithHello(t *testing.T) {
	hub := device.NewHub()
	hub.Put(device.Device{ID: "pc", Kind: device.KindSwitch, Online: true}, nil)
	srv := httptest.NewServer((&Server{Hub: hub, Token: "t", UI: "abc123", Log: quiet()}).Handler())
	defer srv.Close()
	res := get(t, srv.URL+"/api/events", "t")
	defer res.Body.Close() // before srv.Close, which waits for the stream to end
	r := bufio.NewReader(res.Body)
	var lines []string
	for len(lines) < 5 {
		l, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, strings.TrimSpace(l))
	}
	want := []string{"event: hello", `data: {"ui":"abc123"}`, "", "event: device"}
	for i, w := range want {
		if lines[i] != w {
			t.Fatalf("line %d: %q, want %q (all: %q)", i, lines[i], w, lines)
		}
	}
}

func TestTimer(t *testing.T) {
	hub := device.NewHub()
	hub.Put(device.Device{ID: "fan-01", Kind: device.KindFan, Online: true, State: device.State{On: true, Speed: device.SpeedMedium}}, switcher{hub})
	srv := httptest.NewServer((&Server{Hub: hub, Token: "bridge", Screens: []string{"hub"}, Log: quiet()}).Handler())
	defer srv.Close()
	post := func(id, body string) int {
		req, _ := http.NewRequest("POST", srv.URL+"/api/devices/"+id+"/timer", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer hub")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := post("fan-01", `{"minutes":30}`); code != 202 {
		t.Fatalf("set: HTTP %d", code)
	}
	if d, _ := hub.Get("fan-01"); d.Timer == nil || d.Timer.Minutes != 30 {
		t.Fatalf("timer after set: %+v", d.Timer)
	}
	if code := post("fan-01", `{"minutes":0}`); code != 202 {
		t.Fatalf("remove: HTTP %d", code)
	}
	if d, _ := hub.Get("fan-01"); d.Timer != nil {
		t.Fatalf("timer after remove: %+v", d.Timer)
	}
	if code := post("fan-01", `{"minutes":9999}`); code != 400 {
		t.Fatalf("too long: HTTP %d; want 400", code)
	}
	if code := post("nope", `{"minutes":30}`); code != 404 {
		t.Fatalf("unknown: HTTP %d; want 404", code)
	}
}

func TestArt(t *testing.T) {
	art := fstest.MapFS{"ink-lamp.webp": {Data: []byte("RIFF")}}
	srv := httptest.NewServer((&Server{Hub: device.NewHub(), Token: "t", Art: art, Log: quiet()}).Handler())
	defer srv.Close()
	if res := get(t, srv.URL+"/api/art/ink-lamp.webp", ""); res.StatusCode != 401 {
		t.Fatalf("without a token: HTTP %d; want 401", res.StatusCode)
	}
	res := get(t, srv.URL+"/api/art/ink-lamp.webp", "t")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/webp" {
		t.Fatalf("picture: HTTP %d, %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	for _, name := range []string{"missing.webp", "..%2Fsmartria.env", "home.json"} {
		if res := get(t, srv.URL+"/api/art/"+name, "t"); res.StatusCode != 404 {
			t.Fatalf("%s: HTTP %d; want 404", name, res.StatusCode)
		}
	}
}

func TestPhotos(t *testing.T) {
	photos := fstest.MapFS{"p001.webp": {Data: []byte("RIFF")}, "p002.webp": {Data: []byte("RIFF")}, "notes.txt": {Data: []byte("x")}}
	srv := httptest.NewServer((&Server{Hub: device.NewHub(), Token: "t", Photos: photos, Log: quiet()}).Handler())
	defer srv.Close()
	var body struct {
		Photos []string `json:"photos"`
	}
	if err := json.NewDecoder(get(t, srv.URL+"/api/photos", "t").Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if strings.Join(body.Photos, ",") != "p001.webp,p002.webp" {
		t.Fatalf("list: %v", body.Photos)
	}
	if res := get(t, srv.URL+"/api/photos/p002.webp", "t"); res.StatusCode != 200 {
		t.Fatalf("photo: HTTP %d", res.StatusCode)
	}
	if res := get(t, srv.URL+"/api/photos/p002.webp", ""); res.StatusCode != 401 {
		t.Fatalf("photo without a token: HTTP %d", res.StatusCode)
	}
	if res := get(t, srv.URL+"/api/photos/notes.txt", "t"); res.StatusCode != 404 {
		t.Fatalf("not a picture: HTTP %d", res.StatusCode)
	}
	// no folder: an empty list, not an error
	empty := httptest.NewServer((&Server{Hub: device.NewHub(), Token: "t", Log: quiet()}).Handler())
	defer empty.Close()
	if err := json.NewDecoder(get(t, empty.URL+"/api/photos", "t").Body).Decode(&body); err != nil || len(body.Photos) != 0 {
		t.Fatalf("no photos: %v %v", body.Photos, err)
	}
}
