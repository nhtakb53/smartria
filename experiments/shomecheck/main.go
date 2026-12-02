// shomecheck: sHome(아파트 월패드) 클라우드 API를 읽기만 하는 확인 도구.
//
// 로그인 한 번, 기기 목록, 조명·난방·환기 상태, 에너지 사용량, 앱 메뉴(단지에서 켜진 기능)를 조회해 저장한다.
// 기기를 제어하는 요청은 보내지 않는다.
//
// 프로토콜은 ripe-avocado/shome_ha(MIT)의 api.py를 따른다. 자세한 내용은 docs/research/06-shome.md.
package main

import (
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	baseURL    = "https://shome-api.samsung-ihp.com/"
	salt       = "IHRESTAPI"
	appVersion = "3.1.48" // 참고 구현이 검증한 값. 막히면 앱 버전으로 바꿔 본다
	language   = "KOR"
)

// 로그인 결과 코드 (참고 구현의 LoginActivity 문자열 리소스 해석)
var loginResults = map[int]string{
	0: "성공",
	1: "로그인 제한 상태",
	2: "비밀번호 5회 오류로 잠김(약 10분)",
	3: "아이디 또는 비밀번호가 틀림",
	4: "등록 가능한 모바일 기기(8대) 초과",
	5: "재가입 또는 비밀번호 재설정 필요",
}

func sha512Hex(s string) string {
	sum := sha512.Sum512([]byte(s))
	return hex.EncodeToString(sum[:])
}

func utcStamp() string { return time.Now().UTC().Format("20060102150405") }

type client struct {
	http     *http.Client
	userID   string
	password string
	deviceID string
	token    string
	login    map[string]any
}

func (c *client) headers(req *http.Request) {
	req.Header.Set("X-APP-VERSION", appVersion)
	req.Header.Set("X-OS-TYPE", "ANDROID")
	req.Header.Set("X-OS-VERSION", "13")
	req.Header.Set("X-DEVICE-MODEL", "smartria")
	req.Header.Set("Accept-Language", "ko")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

// do sends one request with query parameters and returns the raw body.
func (c *client) do(method, path string, q url.Values) (int, []byte, error) {
	u := baseURL + strings.TrimLeft(path, "/") + "?" + q.Encode()
	req, err := http.NewRequest(method, u, nil)
	if err != nil {
		return 0, nil, err
	}
	c.headers(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

// signed builds the query map the app sends: createDate, then
// hashData = sha512(SALT + path args + values of the map in order).
func signed(args ...string) url.Values {
	cd := utcStamp()
	q := url.Values{}
	q.Set("createDate", cd)
	q.Set("hashData", sha512Hex(salt+strings.Join(args, "")+cd))
	return q
}

func (c *client) doLogin() error {
	pw := sha512Hex(c.password)
	cd := utcStamp()
	q := url.Values{}
	q.Set("userId", c.userID)
	q.Set("password", pw)
	q.Set("mobileDeviceIdno", c.deviceID)
	q.Set("appRegstId", "")
	q.Set("language", language)
	q.Set("createDate", cd)
	q.Set("hashData", sha512Hex(salt+c.userID+pw+c.deviceID+""+language+cd))
	status, body, err := c.do(http.MethodPut, "v18/users/login", q)
	if err != nil {
		return err
	}
	var vo map[string]any
	if err := json.Unmarshal(body, &vo); err != nil {
		return fmt.Errorf("로그인 응답 해석 실패 (HTTP %d): %.200s", status, body)
	}
	c.login = vo
	result := -1
	if r, ok := vo["result"].(float64); ok {
		result = int(r)
	}
	tok, _ := vo["accessToken"].(string)
	if tok != "" && (result == 0 || vo["result"] == nil) {
		c.token = tok
		return nil
	}
	msg := loginResults[result]
	if msg == "" {
		msg = "알 수 없는 결과"
	}
	return fmt.Errorf("로그인 실패: result=%d (%s), HTTP %d", result, msg, status)
}

// ---------------------------------------------------------------- 설정 파일

func configDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "smartria")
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
		k, v, ok := strings.Cut(line, "=")
		if ok {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m, nil
}

// deviceID returns the fixed 16-hex mobileDeviceIdno, creating it once.
// 계정당 기기 8대 제한이 있어서 매번 새로 만들면 안 된다.
func deviceID(dir string) (string, bool, error) {
	p := filepath.Join(dir, "shome-device-id")
	if b, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(b)); len(id) == 16 {
			return id, false, nil
		}
	}
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", false, err
	}
	id := hex.EncodeToString(buf)
	return id, true, os.WriteFile(p, []byte(id+"\n"), 0o600)
}

// ---------------------------------------------------------------- 실행

type probe struct {
	name, path string
	args       []string
}

func mask(s string) string {
	if len(s) <= 4 {
		return "****"
	}
	return s[:2] + strings.Repeat("*", len(s)-4) + s[len(s)-2:]
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "control" {
		if err := runControl(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "오류:", err)
			os.Exit(1)
		}
		return
	}
	envPath := flag.String("env", filepath.Join(configDir(), "shome.env"), "SHOME_ID, SHOME_PW가 든 파일")
	out := flag.String("out", "shomecheck-results", "결과 폴더")
	flag.Parse()
	if err := run(*envPath, *out); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

func run(envPath, outBase string) error {
	env, err := readEnv(envPath)
	if err != nil {
		return fmt.Errorf("%s 를 읽지 못했다: %w", envPath, err)
	}
	if env["SHOME_ID"] == "" || env["SHOME_PW"] == "" {
		return errors.New("SHOME_ID와 SHOME_PW가 모두 있어야 한다")
	}
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	dev, created, err := deviceID(configDir())
	if err != nil {
		return err
	}
	fmt.Printf("계정 %s, 기기 ID %s (%s)\n", mask(env["SHOME_ID"]), dev, map[bool]string{true: "새로 만듦", false: "기존 것 사용"}[created])

	dir := filepath.Join(outBase, time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	save := func(name string, v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, name+".json"), b, 0o600)
	}

	c := &client{http: &http.Client{Timeout: 20 * time.Second}, userID: env["SHOME_ID"], password: env["SHOME_PW"], deviceID: dev}
	// 로그인은 한 번만. 실패하면 바로 멈춘다(5회 실패 시 계정 잠금).
	if err := c.doLogin(); err != nil {
		save("login-failed", c.login)
		return err
	}
	keys := make([]string, 0, len(c.login))
	for k := range c.login {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Println("로그인 성공. 응답 필드:", strings.Join(keys, ", "))
	fmt.Printf("세대 유형: isMhpsUser=%v (1이면 신형)\n", c.login["isMhpsUser"])
	loginCopy := map[string]any{}
	for k, v := range c.login {
		if k == "accessToken" || k == "refreshToken" {
			v = "(숨김)"
		}
		loginCopy[k] = v
	}
	save("login", loginCopy)

	probes := []probe{
		{"device-all_list", "v18/mhps/auth/device/all_list", nil},
		{"light-all_state", "v18/mhps/auth/device/light/all_state", nil},
		{"dimming-all_state", "v18/mhps/auth/device/dimming/all_state", nil},
		{"sensitive_light-all_state", "v18/mhps/auth/device/sensitive_light/all_state", nil},
		{"all_light-all_state", "v18/mhps/auth/device/all_light/all_state", nil},
		{"boiler_bl-all_state", "v18/mhps/auth/device/boiler/bl/all_state", nil},
		{"boiler_br-all_state", "v18/mhps/auth/device/boiler/br/all_state", nil},
		{"fan-all_state", "v18/mhps/auth/device/fan/all_state", nil},
		{"energy-recently", "v18/mhps/auth/contents/norems/energy/recently", nil},
		{"energy-towmond", "v18/mhps/auth/contents/norems/energy/towmond", nil},
		// 앱이 이 단지에서 보여 주는 메뉴(엘리베이터 호출, 공동현관 등이 있는지)
		{"service-get_menu", "v18/mhps/auth/service/get_menu", nil},
		{"service-app_maindata", "v18/mhps/auth/service/app/maindata", nil},
		{"homemode-list_and_state", "v18/mhps/auth/homemode/list_and_state", nil},
	}
	fmt.Println()
	for _, p := range probes {
		time.Sleep(700 * time.Millisecond) // 서버에 부담을 주지 않게 천천히
		status, body, err := c.do(http.MethodGet, p.path, signed(p.args...))
		if err != nil {
			fmt.Printf("%-28s 오류: %v\n", p.name, err)
			continue
		}
		var v any
		if json.Unmarshal(body, &v) != nil {
			v = string(body)
		}
		save(p.name, map[string]any{"http": status, "body": v})
		fmt.Printf("%-28s HTTP %d  %s\n", p.name, status, summarize(body))
	}
	fmt.Println("\n결과 폴더:", dir)
	return nil
}

func summarize(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 160 {
		s = s[:160] + "..."
	}
	return s
}
