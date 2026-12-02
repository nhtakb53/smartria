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
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "https://shome-api.samsung-ihp.com/"
	salt           = "IHRESTAPI"
	appVersion     = "3.1.48"
	language       = "KOR"
)

// ErrLocked means the account is locked or the password is wrong.
// The caller must stop retrying: every failed login extends the lock.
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
	DeviceID string // fixed 16-hex mobileDeviceIdno

	http    *http.Client
	mu      sync.Mutex // guards token and pacing
	token   string
	lastReq time.Time
	login   map[string]any
}

func NewClient(userID, password, deviceID string) *Client {
	return &Client{BaseURL: defaultBaseURL, UserID: userID, Password: password, DeviceID: deviceID,
		http: &http.Client{Timeout: 25 * time.Second}}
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

func (c *Client) do(ctx context.Context, method, path string, q url.Values) (int, []byte, error) {
	c.pace()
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
	if c.token != "" {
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

// Login logs in once. A refusal returns ErrLocked and must not be retried soon.
func (c *Client) Login(ctx context.Context) error {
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
	status, body, err := c.do(ctx, http.MethodPut, "v18/users/login", q)
	if err != nil {
		return err
	}
	var vo map[string]any
	if err := json.Unmarshal(body, &vo); err != nil {
		return fmt.Errorf("login: HTTP %d, unreadable body", status)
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
	if msg, ok := loginResults[result]; ok {
		return fmt.Errorf("%w: %s (result=%d)", ErrLocked, msg, result)
	}
	return fmt.Errorf("login failed: HTTP %d result=%d", status, result)
}

// IsMHPS reports whether the household uses the newer MHPS API.
func (c *Client) IsMHPS() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fmt.Sprint(c.login["isMhpsUser"]) == "1"
}

// Get calls a signed GET under v18/mhps/auth/ and decodes the JSON body.
func (c *Client) Get(ctx context.Context, path string, args ...string) (map[string]any, error) {
	status, body, err := c.do(ctx, http.MethodGet, "v18/mhps/auth/"+path, signed(args...))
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
