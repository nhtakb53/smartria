// smartria: 집 기기(아파트 월패드 sHome)를 하나의 API로 묶어
// Matter 브리지와 Nest Hub 화면에 제공하는 서버.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
	"github.com/nhtakb53/smartria/internal/feeder"
	"github.com/nhtakb53/smartria/internal/mate"
	"github.com/nhtakb53/smartria/internal/shome"
	"github.com/nhtakb53/smartria/internal/tuya"
	"github.com/nhtakb53/smartria/internal/ui"
	"github.com/nhtakb53/smartria/internal/web"
	"github.com/nhtakb53/smartria/internal/wol"
)

func main() {
	home, _ := os.UserHomeDir()
	cfgDir := filepath.Join(home, ".config", "smartria")
	envPath := flag.String("env", filepath.Join(cfgDir, "smartria.env"), "설정 파일")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(*envPath, cfgDir, log); err != nil {
		log.Error("종료", "err", err)
		os.Exit(1)
	}
}

func readEnv(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m, nil
}

// splitList reads a comma-separated setting, dropping empty items.
func splitList(s string) []string {
	var out []string
	for _, a := range strings.Split(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

func run(envPath, cfgDir string, log *slog.Logger) error {
	env, err := readEnv(envPath)
	if err != nil {
		return err
	}
	for _, k := range []string{"SHOME_ID", "SHOME_PW", "SHOME_DEVICE_ID", "SMARTRIA_TOKEN"} {
		if env[k] == "" {
			return errors.New(k + " 이(가) 설정 파일에 없다")
		}
	}
	addr := env["SMARTRIA_ADDR"]
	if addr == "" {
		addr = "127.0.0.1:8730"
	}
	// 명령은 보내기 전에 그 기기를 직접 읽는다. 폴링은 화면 표시와 실내 온도용이라 1분이면 된다.
	poll := time.Minute
	if s, err := strconv.Atoi(env["POLL_SECONDS"]); err == nil && s >= 15 {
		poll = time.Duration(s) * time.Second
	}
	names := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(cfgDir, "names.json")); err == nil {
		if err := json.Unmarshal(b, &names); err != nil {
			log.Warn("names.json 해석 실패", "err", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	hub := device.NewHub()
	hub.TimerFailed = func(id string, err error) { log.Warn("타이머가 끄기 명령을 못 보냄", "device", id, "err", err) }
	// 끄기 타이머는 파일에 두어 재시작해도 이어 간다. 기기가 알려지기 전에 되살린다.
	timersPath := filepath.Join(cfgDir, "timers.json")
	var timersMu sync.Mutex
	hub.TimersChanged = func() {
		timersMu.Lock()
		defer timersMu.Unlock()
		if err := saveTimers(timersPath, hub.Timers()); err != nil {
			log.Warn("타이머 저장 실패", "err", err)
		}
	}
	if saved, err := loadTimers(timersPath); err != nil {
		log.Warn("타이머 파일을 못 읽음", "err", err)
	} else if len(saved) > 0 {
		dropped := hub.RestoreTimers(saved)
		for id, t := range saved {
			log.Info("타이머 되살림", "device", id, "until", t.Until.Format(time.RFC3339), "dropped", contains(dropped, id))
		}
	}
	// 소스가 모두 처음 상태를 내보내기 전에는 기기 목록이 완전하지 않다고 알린다(/api/devices의 complete)
	hub.Expect(shome.Source)
	shomeLog := log.With("src", "shome")
	sc := shome.NewClient(env["SHOME_ID"], env["SHOME_PW"], env["SHOME_DEVICE_ID"])
	sc.Log = shomeLog
	ad := &shome.Adapter{
		C:     sc,
		Hub:   hub,
		Log:   shomeLog,
		Poll:  poll,
		Names: names,
	}
	go ad.Run(ctx)

	// PC 켜기(Wake-on-LAN). PC_WOL_MAC이 있을 때만 켠다.
	if mac := env["PC_WOL_MAC"]; mac != "" {
		hw, err := net.ParseMAC(mac)
		if err != nil || len(hw) != 6 {
			return fmt.Errorf("PC_WOL_MAC %q를 읽지 못했다: %v", mac, err)
		}
		if env["PC_PROBE"] == "" {
			return errors.New("PC_PROBE 이(가) 설정 파일에 없다. PC가 켜져 있을 때 접속되는 host:port(예: 원격 데스크톱 포트)")
		}
		name := env["PC_NAME"]
		if name == "" {
			name = "컴퓨터"
		}
		pc := &wol.Switch{ID: "pc", Name: name, MAC: hw, Probe: env["PC_PROBE"], Broadcast: splitList(env["PC_WOL_BROADCAST"]), Hub: hub, Log: log.With("src", "wol")}
		hub.Expect(pc.Source())
		go pc.Run(ctx)
	}

	// 자동급식기(Tuya, 집 안 직접 제어). FEEDER_KEY가 있을 때만 켠다.
	if key := env["FEEDER_KEY"]; key != "" {
		spec := env["FEEDER_BUTTONS"] // 스위치마다 급식 횟수, 예: "5" 또는 "1,3,5"
		if spec == "" {
			spec = "5"
		}
		buttons, err := feeder.ParseButtons(spec)
		if err != nil {
			return fmt.Errorf("FEEDER_BUTTONS: %w", err)
		}
		if env["FEEDER_ID"] == "" && env["FEEDER_ADDR"] == "" {
			return errors.New("FEEDER_ID(주소를 찾을 때 쓴다)나 FEEDER_ADDR(host:6668)가 설정 파일에 없다")
		}
		dev := &tuya.Device{Addr: env["FEEDER_ADDR"], Key: []byte(key)}
		flog := log.With("src", "feeder")
		fd := &feeder.Feeder{Dev: dev, Name: env["FEEDER_NAME"], Buttons: buttons, Hub: hub, Log: flog}
		if id := env["FEEDER_ID"]; id != "" {
			// DHCP로 주소가 바뀌면 급식기의 UDP 알림으로 새 주소를 찾는다
			known := env["FEEDER_ADDR"]
			fd.Relocate = func(ctx context.Context) error {
				ip, err := tuya.Discover(ctx, id)
				if err != nil {
					return err
				}
				addr := net.JoinHostPort(ip, "6668")
				dev.SetAddr(addr)
				// 끊긴 동안 1분마다 다시 찾는다. 주소가 같으면 기록하지 않는다(2026-12-08 15시간에 934줄)
				if addr != known {
					flog.Info("급식기 주소", "addr", addr)
					known = addr
				}
				return nil
			}
		}
		hub.Expect(fd.Source())
		go fd.Run(ctx)
	}

	// 나비엔 온수매트(블루투스, USB 동글). 설정 폴더에 mate.env(MATE_ADDR, MATE_ID)가 있을 때만 켠다.
	// 음성(Google Home)으로 켜고 끄는 스위치다. 10분마다 한 번 상태를 읽는다.
	if menv, err := readEnv(filepath.Join(cfgDir, "mate.env")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("mate.env: %w", err)
	} else if err == nil {
		id, err := hex.DecodeString(menv["MATE_ID"])
		if err != nil || len(id) != 6 || menv["MATE_ADDR"] == "" {
			return errors.New("mate.env: MATE_ADDR와 6바이트 16진수 MATE_ID가 필요하다")
		}
		name := menv["MATE_NAME"]
		if name == "" {
			name = "매트"
		}
		mlog := log.With("src", "mate")
		cl := &mate.Client{Addr: menv["MATE_ADDR"], Tries: 10, Log: mlog}
		copy(cl.ID[:], id)
		mt := &mate.Mat{ID: "mate", Name: name, Client: cl, Hub: hub, Log: mlog}
		hub.Expect(mt.Source())
		go mt.Run(ctx)
	}

	// 화면(Nest Hub, 폰)은 /ui/로 열고, 화면마다 SCREEN_TOKENS의 토큰 하나를 주소 끝 #t=…로 넘긴다.
	// home.json(방, 즐겨찾기, 밤 시간)은 요청마다 다시 읽어서 고친 것이 재시작 없이 보인다.
	// 화면 그림(가족 그림, 버튼의 강아지)은 저장소에 넣지 않고 설정 폴더 screen/에서 토큰으로 내준다.
	homePath := filepath.Join(cfgDir, "home.json")
	api := &web.Server{
		Hub:     hub,
		Token:   env["SMARTRIA_TOKEN"],
		Screens: splitList(env["SCREEN_TOKENS"]),
		Home:    func() ([]byte, error) { return os.ReadFile(homePath) },
		UI:      ui.Version(),
		Art:     os.DirFS(filepath.Join(cfgDir, "screen")),
		Photos:  os.DirFS(filepath.Join(cfgDir, "screen", "photos")),
		Log:     log.With("src", "web"),
	}
	mux := http.NewServeMux()
	mux.Handle("GET /ui/", ui.Handler())
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ui/", http.StatusFound) })
	mux.Handle("/", api.Handler())
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("smartria 시작", "addr", addr, "poll", poll)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// loadTimers reads the saved off timers; no file means none.
func loadTimers(path string) (map[string]device.Timer, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ts map[string]device.Timer
	if err := json.Unmarshal(b, &ts); err != nil {
		return nil, err
	}
	return ts, nil
}

// saveTimers writes the off timers through a temporary file, so a crash
// mid-write leaves the old file whole.
func saveTimers(path string, ts map[string]device.Timer) error {
	b, err := json.MarshalIndent(ts, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
