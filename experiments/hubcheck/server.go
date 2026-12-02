package main

import (
	"bytes"
	"embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

//go:embed page
var pageFS embed.FS

// Recorder writes every event to events.jsonl and keeps what the summary needs.
type Recorder struct {
	mu   sync.Mutex
	dir  string
	file *os.File

	FirstLoad   time.Time
	LastReport  time.Time
	Loads       int
	Caps        map[string]any
	Audio       []map[string]any
	Mic         []map[string]any
	Touches     int
	SDKEvents   []string
	Errors      []string
	Unloads     int
	reportKinds map[string]int
}

func NewRecorder(base string) (*Recorder, error) {
	dir := filepath.Join(base, time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		return nil, err
	}
	return &Recorder{dir: dir, file: f, reportKinds: map[string]int{}}, nil
}

func (r *Recorder) Dir() string { return r.dir }

// Log writes one event line and prints a short line to the console.
func (r *Recorder) Log(kind string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	line, _ := json.Marshal(map[string]any{"t": now.Format(time.RFC3339Nano), "kind": kind, "data": data})
	r.file.Write(append(line, '\n'))
	short, _ := json.Marshal(data)
	if len(short) > 300 {
		short = append(short[:300], []byte("...")...)
	}
	fmt.Printf("%s  %-14s %s\n", now.Format("15:04:05"), kind, short)
}

func (r *Recorder) Close() { r.file.Close() }

func (r *Recorder) WriteSummary(text string) error {
	return os.WriteFile(filepath.Join(r.dir, "summary.txt"), []byte(text), 0o644)
}

// report is what the test page POSTs to /report.
type report struct {
	Run      string         `json:"run"`
	Kind     string         `json:"kind"`
	Data     map[string]any `json:"data"`
	UptimeMs int64          `json:"uptimeMs"`
}

func (r *Recorder) handleReport(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if req.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		return
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var rep report
	if err := json.Unmarshal(body, &rep); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	r.mu.Lock()
	now := time.Now()
	r.LastReport = now
	r.reportKinds[rep.Kind]++
	switch rep.Kind {
	case "load":
		r.Loads++
		if r.FirstLoad.IsZero() {
			r.FirstLoad = now
		}
	case "caps":
		r.Caps = rep.Data
	case "audio":
		r.Audio = append(r.Audio, rep.Data)
	case "mic":
		r.Mic = append(r.Mic, rep.Data)
	case "touch":
		if n, ok := rep.Data["total"].(float64); ok && int(n) > r.Touches {
			r.Touches = int(n)
		}
	case "sdk":
		if ev, ok := rep.Data["event"].(string); ok {
			r.SDKEvents = append(r.SDKEvents, fmt.Sprintf("+%ds %s", rep.UptimeMs/1000, ev))
		}
	case "error":
		r.Errors = append(r.Errors, fmt.Sprint(rep.Data["message"]))
	case "unload":
		r.Unloads++
	}
	r.mu.Unlock()
	r.Log("page:"+rep.Kind, map[string]any{"uptimeMs": rep.UptimeMs, "data": rep.Data, "from": req.RemoteAddr})
	w.WriteHeader(http.StatusNoContent)
}

// NewServer serves the test page, a short tone, a 1x1 image and /report.
func NewServer(rec *Recorder) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(pageFS, "page")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, req)
	})
	mux.HandleFunc("/report", rec.handleReport)
	tone := toneWAV(880, 600*time.Millisecond)
	mux.HandleFunc("/tone.wav", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(tone)
	})
	dot := onePixelPNG()
	mux.HandleFunc("/dummy.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(dot)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	return mux
}

// toneWAV builds a mono 16-bit sine tone with short fades.
func toneWAV(freq float64, d time.Duration) []byte {
	const rate = 22050
	n := int(float64(rate) * d.Seconds())
	samples := make([]int16, n)
	fade := rate / 50
	for i := range samples {
		amp := 0.4
		if i < fade {
			amp *= float64(i) / float64(fade)
		} else if i > n-fade {
			amp *= float64(n-i) / float64(fade)
		}
		samples[i] = int16(amp * 32767 * math.Sin(2*math.Pi*freq*float64(i)/rate))
	}
	var b bytes.Buffer
	dataLen := uint32(n * 2)
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, 36+dataLen)
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1)) // PCM
	binary.Write(&b, binary.LittleEndian, uint16(1)) // mono
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*2))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, dataLen)
	binary.Write(&b, binary.LittleEndian, samples)
	return b.Bytes()
}

func onePixelPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{0, 0, 0, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}
