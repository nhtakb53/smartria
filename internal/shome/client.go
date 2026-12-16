// Package shome talks to the sHome (Samsung SDS / Zigbang IHP) apartment
// wallpad cloud API.
//
// The protocol follows ripe-avocado/shome_ha (MIT). See docs/research/06-shome.md.
package shome

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultBaseURL = "https://shome-api.samsung-ihp.com/"
	salt           = "IHRESTAPI"
	appVersion     = "3.1.48"
	language       = "KOR"
)

// ErrLocked means sHome refused the login: the account is locked, the password
// is wrong, or the account needs action in the app. Every failed login extends
// the lock, so after a refusal the client stops talking to sHome for good and
// returns this error (wrapped) from every call. Restart the process to try again.
var ErrLocked = errors.New("sHome login refused")

// ErrUnauthorized means the token expired.
var ErrUnauthorized = errors.New("sHome token rejected")

var loginResults = map[int]string{
	1: "로그인 제한 상태",
	2: "비밀번호 5회 오류로 잠김",
	3: "아이디 또는 비밀번호가 틀림",
	4: "등록 가능한 모바일 기기(8대) 초과",
	5: "재가입 또는 비밀번호 재설정 필요",
}

// Client is a minimal sHome API client. It is safe for concurrent use and
// spaces requests out so the server is not hammered.
type Client struct {
	BaseURL  string
	UserID   string
	Password string
	DeviceID string       // fixed 16-hex mobileDeviceIdno
	Log      *slog.Logger // optional; notes requests that are tried again

	http       *http.Client
	retryWaits []time.Duration // waits before each new try of a request that never left
	loginMu    sync.Mutex      // one login at a time
	mu         sync.Mutex      // guards token, login, refused and pacing
	token      string
	lastReq    time.Time
	login      map[string]any
	refused    error // set once sHome refuses a login; never cleared
}

func NewClient(userID, password, deviceID string) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// 정상일 때 핸드셰이크는 0.2초 안팎이다. 멈춘 연결을 10초(기본값)씩 기다리지 않고 일찍 새로 연다.
	tr.TLSHandshakeTimeout = 5 * time.Second
	return &Client{BaseURL: defaultBaseURL, UserID: userID, Password: password, DeviceID: deviceID,
		http:       &http.Client{Timeout: 25 * time.Second, Transport: tr},
		retryWaits: []time.Duration{time.Second, 3 * time.Second}}
}

func sha512Hex(s string) string {
	sum := sha512.Sum512([]byte(s))
	return hex.EncodeToString(sum[:])
}

func stamp() string { return time.Now().UTC().Format("20060102150405") }

// signed builds createDate + hashData = sha512(SALT + args + createDate).
func signed(args ...string) url.Values {
	cd := stamp()
	q := url.Values{}
	q.Set("createDate", cd)
	q.Set("hashData", sha512Hex(salt+strings.Join(args, "")+cd))
	return q
}

func (c *Client) pace() {
	c.mu.Lock()
	wait := 400*time.Millisecond - time.Since(c.lastReq)
	c.lastReq = time.Now().Add(max(wait, 0))
	c.mu.Unlock()
	if wait > 0 {
		time.Sleep(wait)
	}
}

// do sends a request with the current token. The login request goes without
// one (auth false): sHome answers 401 to a login that carries an expired token.
//
// A request that never left (no connection, or the TLS handshake timed out) is
// tried again, up to len(retryWaits) more times. Since the Jetson moved to WiFi
// (2026-12-13) its connection stalls now and then, and every failed read was a
// TLS handshake timeout. A request that was written is not sent again here:
// commands go out as GETs too, and the adapter checks and resends them itself.
func (c *Client) do(ctx context.Context, method, path string, q url.Values, auth bool) (int, []byte, error) {
	for try := 0; ; try++ {
		status, body, sent, err := c.once(ctx, method, path, q, auth)
		if err == nil || sent || try >= len(c.retryWaits) || ctx.Err() != nil {
			return status, body, err
		}
		if c.Log != nil {
			c.Log.Info("sHome 연결 실패, 다시 시도", "path", path, "try", try+1, "err", err)
		}
		if !sleep(ctx, c.retryWaits[try]) {
			return status, body, err
		}
	}
}

// once sends one request. sent reports whether the request was written to a
// connection, so the server may have acted on it.
func (c *Client) once(ctx context.Context, method, path string, q url.Values, auth bool) (status int, body []byte, sent bool, err error) {
	c.pace()
	var wrote atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) },
	})
	status, body, err = c.send(ctx, method, path, q, auth)
	return status, body, wrote.Load(), err
}

func (c *Client) send(ctx context.Context, method, path string, q url.Values, auth bool) (int, []byte, error) {
	u := c.BaseURL + strings.TrimLeft(path, "/") + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-APP-VERSION", appVersion)
	req.Header.Set("X-OS-TYPE", "ANDROID")
	req.Header.Set("X-OS-VERSION", "13")
	req.Header.Set("X-DEVICE-MODEL", "smartria")
	req.Header.Set("Accept-Language", "ko")
	c.mu.Lock()
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	c.mu.Unlock()
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

// Token returns the current access token.
func (c *Client) Token() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

// Refused returns the login refusal (wrapping ErrLocked), or nil while the
// client may still talk to sHome.
func (c *Client) Refused() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refused
}

// Login logs in once. Network errors and 5xx answers may be retried later.
// Any other answer without a token is a refusal: it returns ErrLocked and
// from then on the client never contacts sHome again.
func (c *Client) Login(ctx context.Context) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.doLogin(ctx)
}

// Relogin logs in again after the token stale was rejected. If another
// goroutine already replaced that token, it returns at once without a login.
func (c *Client) Relogin(ctx context.Context, stale string) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	if c.Token() != stale {
		return c.Refused()
	}
	return c.doLogin(ctx)
}

// doLogin needs loginMu held.
func (c *Client) doLogin(ctx context.Context) error {
	if err := c.Refused(); err != nil {
		return err
	}
	pw := sha512Hex(c.Password)
	cd := stamp()
	q := url.Values{}
	q.Set("userId", c.UserID)
	q.Set("password", pw)
	q.Set("mobileDeviceIdno", c.DeviceID)
	q.Set("appRegstId", "")
	q.Set("language", language)
	q.Set("createDate", cd)
	q.Set("hashData", sha512Hex(salt+c.UserID+pw+c.DeviceID+""+language+cd))
	status, body, err := c.do(ctx, http.MethodPut, "v18/users/login", q, false)
	if err != nil {
		return err
	}
	var vo map[string]any
	if err := json.Unmarshal(body, &vo); err != nil {
		// 프록시나 점검 페이지 같은 것. 로그인 판정이 아니라서 나중에 다시 시도해도 된다.
		return fmt.Errorf("login: HTTP %d, unreadable body", status)
	}
	if status >= 500 {
		return fmt.Errorf("login: HTTP %d", status)
	}
	result := -1
	if r, ok := vo["result"].(float64); ok {
		result = int(r)
	}
	tok, _ := vo["accessToken"].(string)
	if tok != "" && (result == 0 || vo["result"] == nil) {
		c.mu.Lock()
		c.token, c.login = tok, vo
		c.mu.Unlock()
		return nil
	}
	// 토큰 없이 답이 왔다: 모르는 result여도 거절로 본다. 다시 시도하면 잠금이 늘어날 수 있다.
	msg, ok := loginResults[result]
	if !ok {
		msg = "알 수 없는 거절"
	}
	refused := fmt.Errorf("%w: %s (HTTP %d, result=%d)", ErrLocked, msg, status, result)
	c.mu.Lock()
	c.refused = refused
	c.mu.Unlock()
	return refused
}

// IsMHPS reports whether the household uses the newer MHPS API.
func (c *Client) IsMHPS() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fmt.Sprint(c.login["isMhpsUser"]) == "1"
}

// Get calls a signed GET under v18/mhps/auth/ and decodes the JSON body.
// After a refused login it returns the refusal without calling sHome.
func (c *Client) Get(ctx context.Context, path string, args ...string) (map[string]any, error) {
	if err := c.Refused(); err != nil {
		return nil, err
	}
	status, body, err := c.do(ctx, http.MethodGet, "v18/mhps/auth/"+path, signed(args...), true)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("%s: HTTP %d, unreadable body", path, status)
	}
	if status != http.StatusOK {
		return v, fmt.Errorf("%s: HTTP %d", path, status)
	}
	if code := v["errCode"]; code != nil {
		return v, fmt.Errorf("%s: errCode=%v %v", path, code, v["errDesc"])
	}
	return v, nil
}

// Entry is one device row of an all_state or state response.
type Entry map[string]any

func (e Entry) S(key string) string {
	switch t := e[key].(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return fmt.Sprintf("%g", t)
	default:
		return fmt.Sprint(t)
	}
}

// List extracts deviceList from a response.
func List(v map[string]any) []Entry {
	raw, _ := v["deviceList"].([]any)
	out := make([]Entry, 0, len(raw))
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, Entry(m))
		}
	}
	return out
}
