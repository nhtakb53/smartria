// hubcheck: Nest Hub 2세대에서 Cast 수신기 동작을 확인하는 실험 도구.
// 사용법은 README.md를 본다.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"github.com/vishen/go-chromecast/dns"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "find":
		err = cmdFind(args)
	case "status":
		err = cmdStatus(args)
	case "info":
		err = cmdInfo(args)
	case "run":
		err = cmdRun(args)
	case "stop":
		err = cmdStop(args)
	case "cast":
		err = cmdCast(args)
	case "serve":
		err = cmdServe(args)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `hubcheck: Nest Hub Cast 수신기 실험 도구

  hubcheck find                  같은 네트워크의 Cast 기기 찾기
  hubcheck status [-hub 이름|IP]  지금 Hub에 떠 있는 앱
  hubcheck info   [-hub 이름|IP]  Hub 로컬 정보(비공식, 실패할 수 있음)
  hubcheck run    [-hub 이름|IP] [-mode funke] [-minutes 12] [-port 8765]
                                 테스트 페이지를 띄우고 결과를 기록
  hubcheck stop   [-hub 이름|IP] [-force]  DashCast 종료(기본 화면으로)
  hubcheck cast   [-hub 이름|IP] -url 주소|- [-keep]
                                 주소(대시보드)를 DashCast로 띄움. -keep: 기본 화면으로 돌아가면 다시
  hubcheck serve  [-port 8765]   테스트 페이지 서버만 실행(브라우저로 미리 보기)
`)
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 8765, "포트")
	fs.Parse(args)
	rec, err := NewRecorder("hubcheck-results")
	if err != nil {
		return err
	}
	defer rec.Close()
	fmt.Printf("http://localhost:%d/?mode=none 을 브라우저로 연다. 끝내려면 Ctrl+C\n", *port)
	return http.ListenAndServe(fmt.Sprintf(":%d", *port), NewServer(rec))
}

// ---------------------------------------------------------------- 기기 찾기

type hub struct {
	Name, Model, Addr string
	Port              int
	Info              map[string]string
}

func discover(timeout time.Duration) ([]hub, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ch, err := dns.DiscoverCastDNSEntries(ctx, nil)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []hub
	for e := range ch {
		key := e.UUID + e.GetAddr()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, hub{Name: e.DeviceName, Model: e.Device, Addr: e.GetAddr(), Port: e.GetPort(), Info: e.InfoFields})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// pickHub resolves -hub: an IP is used as is, otherwise a name substring.
func pickHub(sel string) (hub, error) {
	if ip := net.ParseIP(sel); ip != nil {
		return hub{Name: sel, Addr: sel, Port: 8009}, nil
	}
	fmt.Println("Cast 기기를 찾는 중(5초)...")
	list, err := discover(5 * time.Second)
	if err != nil {
		return hub{}, err
	}
	var match []hub
	for _, h := range list {
		if sel == "" || strings.Contains(strings.ToLower(h.Name), strings.ToLower(sel)) {
			match = append(match, h)
		}
	}
	if sel == "" && len(match) > 1 {
		var hubs []hub
		for _, h := range match {
			if strings.Contains(strings.ToLower(h.Model), "hub") {
				hubs = append(hubs, h)
			}
		}
		if len(hubs) == 1 {
			match = hubs
		}
	}
	switch len(match) {
	case 1:
		fmt.Printf("대상: %s (%s) %s:%d\n", match[0].Name, match[0].Model, match[0].Addr, match[0].Port)
		return match[0], nil
	case 0:
		return hub{}, errors.New("Cast 기기를 못 찾았다. 같은 와이파이인지, -hub에 IP를 직접 줄 수 있다")
	default:
		names := []string{}
		for _, h := range match {
			names = append(names, fmt.Sprintf("%q(%s)", h.Name, h.Model))
		}
		return hub{}, fmt.Errorf("여러 기기가 있다. -hub로 고른다: %s", strings.Join(names, ", "))
	}
}

func cmdFind(args []string) error {
	fs := flag.NewFlagSet("find", flag.ExitOnError)
	secs := fs.Int("seconds", 6, "찾는 시간")
	fs.Parse(args)
	list, err := discover(time.Duration(*secs) * time.Second)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("찾은 기기 없음")
		return nil
	}
	for _, h := range list {
		fmt.Printf("%s\n  모델 %s  주소 %s:%d\n", h.Name, h.Model, h.Addr, h.Port)
		keys := make([]string, 0, len(h.Info))
		for k := range h.Info {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("  %s=%s\n", k, h.Info[k])
		}
	}
	return nil
}

// ---------------------------------------------------------------- 상태, 정보, 종료

func hubFlags(name string, args []string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	sel := fs.String("hub", "", "Hub 이름 일부 또는 IP")
	return fs, sel
}

func cmdStatus(args []string) error {
	fs, sel := hubFlags("status", args)
	fs.Parse(args)
	h, err := pickHub(*sel)
	if err != nil {
		return err
	}
	c, err := Dial(h.Addr, h.Port)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	st, err := c.Status(ctx)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(st, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdInfo(args []string) error {
	fs, sel := hubFlags("info", args)
	fs.Parse(args)
	h, err := pickHub(*sel)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 4 * time.Second}
	url := fmt.Sprintf("http://%s:8008/setup/eureka_info?params=version,name,build_info,device_info,net", h.Addr)
	resp, err := client.Get(url)
	if err != nil {
		fmt.Println("8008 포트 응답 없음(최근 펌웨어는 막혀 있을 수 있다):", err)
		return nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	fmt.Printf("HTTP %d\n%s\n", resp.StatusCode, body)
	return nil
}

func cmdStop(args []string) error {
	fs, sel := hubFlags("stop", args)
	force := fs.Bool("force", false, "DashCast가 아니어도 지금 앱을 종료")
	fs.Parse(args)
	h, err := pickHub(*sel)
	if err != nil {
		return err
	}
	c, err := Dial(h.Addr, h.Port)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	st, err := c.Status(ctx)
	if err != nil {
		return err
	}
	top := st.Top()
	if top == nil || top.IsIdleScreen {
		fmt.Println("이미 기본 화면이다")
		return nil
	}
	if top.AppID != appDashCast && !*force {
		return fmt.Errorf("지금 앱은 %s(%s)다. 끄려면 -force", top.DisplayName, top.AppID)
	}
	return c.Stop(ctx, top.SessionID)
}

// ---------------------------------------------------------------- 실험

func localIPFor(remote string) (string, error) {
	conn, err := net.Dial("udp", net.JoinHostPort(remote, "8009"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

func appLabel(a *App) string {
	if a == nil {
		return "(앱 없음)"
	}
	label := a.DisplayName
	switch a.AppID {
	case appDashCast:
		label = "DashCast(테스트 페이지)"
	case appBackdrop:
		label = "기본 화면(Backdrop)"
	}
	if a.IsIdleScreen {
		label += " [대기 화면]"
	}
	return label
}

func cmdRun(args []string) error {
	fs, sel := hubFlags("run", args)
	mode := fs.String("mode", "funke", "페이지 설정: none, funke, cattfix, both (README 참고)")
	minutes := fs.Int("minutes", 12, "최대 관찰 시간(분). 페이지가 먼저 내려가면 그때 끝난다(-recast 제외)")
	port := fs.Int("port", 8765, "테스트 페이지 서버 포트")
	publicURL := fs.String("public-url", "", "HTTPS로 띄울 때 이 서버로 이어지는 주소(마이크 시험용)")
	recast := fs.Bool("recast", false, "페이지가 내려가면 다시 띄운다(지킴이 시험)")
	sound := fs.Bool("sound", true, "자동 소리 시험(짧은 삐 소리와 음성 합성)")
	keep := fs.Bool("keep", false, "끝나도 페이지를 내리지 않는다")
	interval := fs.Duration("interval", 5*time.Second, "상태 확인 간격")
	fs.Parse(args)

	h, err := pickHub(*sel)
	if err != nil {
		return err
	}
	rec, err := NewRecorder("hubcheck-results")
	if err != nil {
		return err
	}
	defer rec.Close()
	rec.Log("hub", h)

	lanIP, err := localIPFor(h.Addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: fmt.Sprintf(":%d", *port), Handler: NewServer(rec)}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "서버 오류:", err)
			os.Exit(1)
		}
	}()
	defer srv.Close()

	runID := time.Now().Format("150405")
	base := fmt.Sprintf("http://%s:%d/", lanIP, *port)
	if *publicURL != "" {
		base = strings.TrimRight(*publicURL, "/") + "/"
	}
	soundFlag := "1"
	if !*sound {
		soundFlag = "0"
	}
	pageURL := fmt.Sprintf("%s?mode=%s&run=%s&sound=%s", base, *mode, runID, soundFlag)
	rec.Log("config", map[string]any{"mode": *mode, "minutes": *minutes, "pageURL": pageURL, "recast": *recast})

	c, err := Dial(h.Addr, h.Port)
	if err != nil {
		return err
	}
	defer func() { c.Close() }()
	ctx := context.Background()
	st, err := c.Status(ctx)
	if err != nil {
		return err
	}
	rec.Log("before", map[string]any{"top": appLabel(st.Top()), "status": st})

	castOnce := func() error {
		app, err := c.LoadDashCast(ctx, pageURL)
		rec.Log("cast", map[string]any{"app": app, "err": errString(err)})
		return err
	}
	if err := castOnce(); err != nil {
		return err
	}
	castAt := time.Now()

	stopSig := make(chan os.Signal, 1)
	signal.Notify(stopSig, os.Interrupt)
	deadline := time.After(time.Duration(*minutes) * time.Minute)
	tick := time.NewTicker(*interval)
	defer tick.Stop()

	var (
		lastLabel   = "DashCast(테스트 페이지)"
		firstLeave  time.Time
		replacedBy  string
		recasts     int
		statusFails int
	)
	fmt.Printf("\n관찰 시작: 최대 %d분(페이지가 내려가면 바로 끝남). 중간에 끝내려면 Ctrl+C\n\n", *minutes)

loop:
	for {
		select {
		case <-stopSig:
			rec.Log("end", "Ctrl+C")
			break loop
		case <-deadline:
			rec.Log("end", "시간 종료")
			break loop
		case ev := <-c.Events:
			if ev.Namespace != nsReceiver {
				rec.Log("device-msg", map[string]any{"ns": ev.Namespace, "from": ev.Source, "payload": ev.Payload})
			}
		case <-tick.C:
			st, err := c.Status(ctx)
			if err != nil {
				statusFails++
				rec.Log("status-err", errString(err))
				if statusFails >= 3 {
					c.Close()
					if nc, derr := Dial(h.Addr, h.Port); derr == nil {
						c = nc
						statusFails = 0
						rec.Log("reconnect", "ok")
					} else {
						rec.Log("reconnect", errString(derr))
					}
				}
				continue
			}
			statusFails = 0
			label := appLabel(st.Top())
			if label != lastLabel {
				elapsed := time.Since(castAt).Round(time.Second)
				rec.Log("change", map[string]any{"from": lastLabel, "to": label, "afterCast": elapsed.String(), "app": st.Top()})
				if firstLeave.IsZero() && lastLabel == "DashCast(테스트 페이지)" {
					firstLeave = time.Now()
					replacedBy = label
				}
				lastLabel = label
				if !firstLeave.IsZero() && !*recast {
					rec.Log("end", "페이지가 내려가서 종료")
					break loop
				}
			}
			if *recast && (st.Top() == nil || st.Top().IsIdleScreen) {
				recasts++
				rec.Log("recast", recasts)
				if castOnce() == nil {
					lastLabel = "DashCast(테스트 페이지)"
				}
			}
			rec.mu.Lock()
			silent := !rec.LastReport.IsZero() && time.Since(rec.LastReport) > 90*time.Second && lastLabel == "DashCast(테스트 페이지)"
			rec.mu.Unlock()
			if silent {
				rec.Log("page-silent", "DashCast는 떠 있는데 페이지 보고가 90초 넘게 없음")
			}
		}
	}

	if !*keep {
		if st, err := c.Status(ctx); err == nil {
			if top := st.Top(); top != nil && top.AppID == appDashCast {
				_ = c.Stop(ctx, top.SessionID)
				rec.Log("cleanup", "DashCast 종료")
			}
		}
	}

	summary := buildSummary(rec, h, *mode, castAt, firstLeave, replacedBy, recasts)
	fmt.Println("\n" + summary)
	if err := rec.WriteSummary(summary); err != nil {
		return err
	}
	fmt.Println("결과 폴더:", rec.Dir())
	return nil
}

func buildSummary(rec *Recorder, h hub, mode string, castAt, firstLeave time.Time, replacedBy string, recasts int) string {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	p("== hubcheck 요약 ==")
	p("Hub: %s (%s) %s", h.Name, h.Model, h.Addr)
	p("모드: %s   띄운 시각: %s", mode, castAt.Format("15:04:05"))
	if rec.FirstLoad.IsZero() {
		p("페이지 로드: 보고 없음 (Hub가 이 컴퓨터의 서버에 접속하지 못했을 수 있다. 방화벽 확인)")
	} else {
		p("페이지 로드: 띄운 뒤 %s, 로드 횟수 %d", rec.FirstLoad.Sub(castAt).Round(time.Millisecond), rec.Loads)
	}
	if firstLeave.IsZero() {
		p("화면 유지: 관찰하는 동안 내려가지 않음 (%s)", time.Since(castAt).Round(time.Second))
	} else {
		p("화면 유지: %s 뒤 내려감 → %s", firstLeave.Sub(castAt).Round(time.Second), replacedBy)
	}
	if recasts > 0 {
		p("다시 띄운 횟수: %d", recasts)
	}
	if rec.Caps != nil {
		pick := func(k string) any { return rec.Caps[k] }
		p("브라우저: Chrome %v, CrKey %v, Fuchsia %v", pick("chrome"), pick("crkey"), pick("fuchsia"))
		p("화면: %v", pick("screen"))
		p("보안 컨텍스트(HTTPS): %v", pick("secureContext"))
		p("WebGL2: %v", pick("webgl2"))
		p("WebGPU: %v   WASM: %v", pick("webgpu"), pick("wasm"))
		p("음성 인식 API: %v   음성 합성 API: %v", pick("speechRecognition"), pick("speechSynthesis"))
		p("음성 목록(일부): %v", pick("voices"))
		p("마이크 API: %v   권한 상태: %v   정책: %v", pick("getUserMedia"), pick("micPermission"), pick("permissionsPolicyMic"))
		p("입력 장치: %v", pick("devices"))
	} else {
		p("브라우저 정보: 보고 없음")
	}
	for _, a := range rec.Audio {
		p("소리 시험: %v", a)
	}
	for _, m := range rec.Mic {
		p("마이크 시험: %v", m)
	}
	p("터치: %d회", rec.Touches)
	if len(rec.SDKEvents) > 0 {
		p("Cast SDK 이벤트: %s", strings.Join(rec.SDKEvents, ", "))
	}
	if len(rec.Errors) > 0 {
		p("페이지 오류: %s", strings.Join(rec.Errors, " | "))
	}
	if !rec.LastReport.IsZero() {
		p("마지막 페이지 보고: %s", rec.LastReport.Format("15:04:05"))
	}
	return b.String()
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
