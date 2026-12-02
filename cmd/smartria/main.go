// smartria: 집 기기(아파트 월패드 sHome)를 하나의 API로 묶어
// Matter 브리지와 Nest Hub 화면에 제공하는 서버.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
	"github.com/nhtakb53/smartria/internal/shome"
	"github.com/nhtakb53/smartria/internal/web"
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
	ad := &shome.Adapter{
		C:     shome.NewClient(env["SHOME_ID"], env["SHOME_PW"], env["SHOME_DEVICE_ID"]),
		Hub:   hub,
		Log:   log.With("src", "shome"),
		Poll:  poll,
		Names: names,
	}
	go ad.Run(ctx)

	srv := &http.Server{
		Addr:              addr,
		Handler:           (&web.Server{Hub: hub, Token: env["SMARTRIA_TOKEN"], Log: log.With("src", "web")}).Handler(),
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
