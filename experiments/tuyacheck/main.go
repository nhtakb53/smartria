// tuyacheck: Tuya 클라우드(개발자 프로젝트)에서 연결된 스마트라이프 기기의 로컬 키와 기능 목록을 받는다.
// 읽기만 한다(명령을 보내지 않는다).
//
// 준비: iot.tuya.com 클라우드 프로젝트를 만들고 스마트라이프 계정을 연결한 뒤
// ~/.config/smartria/tuya.env 에 TUYA_ACCESS_ID, TUYA_ACCESS_SECRET 을 넣는다. TUYA_REGION(us, eu, cn, in, us-e, eu-w)은 선택.
//
// 결과: 화면에는 키를 가려서 찍고, 키를 포함한 전체 응답은 ~/.config/smartria/tuya-devices.json 에 저장한다(저장소 밖).
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var regions = map[string]string{
	"us":   "https://openapi.tuyaus.com",
	"us-e": "https://openapi-ueaz.tuyaus.com",
	"eu":   "https://openapi.tuyaeu.com",
	"eu-w": "https://openapi-weaz.tuyaeu.com",
	"in":   "https://openapi.tuyain.com",
	"cn":   "https://openapi.tuyacn.com",
	"sg":   "https://openapi-sg.iotbing.com",
}
var regionOrder = []string{"sg", "us", "eu", "in", "us-e", "eu-w", "cn"}

type client struct {
	base, id, secret, token string
	http                    *http.Client
}

const emptySHA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// sign follows Tuya's request signing: HMAC-SHA256 over
// client_id [+ access_token] + t + nonce + (METHOD \n SHA256(body) \n \n path?sorted-query).
func (c *client) sign(method, pathQuery, t string) string {
	str := c.id + c.token + t + "" + method + "\n" + emptySHA + "\n\n" + pathQuery
	m := hmac.New(sha256.New, []byte(c.secret))
	m.Write([]byte(str))
	return strings.ToUpper(hex.EncodeToString(m.Sum(nil)))
}

func (c *client) get(pathQuery string) (json.RawMessage, error) {
	t := strconv.FormatInt(time.Now().UnixMilli(), 10)
	req, _ := http.NewRequest("GET", c.base+pathQuery, nil)
	req.Header.Set("client_id", c.id)
	req.Header.Set("t", t)
	req.Header.Set("sign_method", "HMAC-SHA256")
	req.Header.Set("sign", c.sign("GET", pathQuery, t))
	if c.token != "" {
		req.Header.Set("access_token", c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var env struct {
		Success bool            `json:"success"`
		Code    int             `json:"code"`
		Msg     string          `json:"msg"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("HTTP %d, 응답을 읽지 못함", res.StatusCode)
	}
	if !env.Success {
		return nil, fmt.Errorf("code %d: %s", env.Code, env.Msg)
	}
	return env.Result, nil
}

func readEnv(path string) map[string]string {
	m := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			m[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m
}

func mask(s string, keep int) string {
	if len(s) <= keep {
		return strings.Repeat("*", len(s))
	}
	return s[:keep] + "…"
}

func main() {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".config", "smartria")
	env := readEnv(filepath.Join(dir, "tuya.env"))
	if env["TUYA_ACCESS_ID"] == "" || env["TUYA_ACCESS_SECRET"] == "" {
		fmt.Println("tuya.env에 TUYA_ACCESS_ID, TUYA_ACCESS_SECRET이 없다")
		os.Exit(1)
	}
	order := regionOrder
	if r := env["TUYA_REGION"]; r != "" {
		order = []string{r}
	}

	// 문제 찾기용: tuyacheck <region> <path>... 로 임의의 GET을 해 본다(로컬 키 칸은 가린다)
	if len(os.Args) >= 3 {
		c := &client{base: regions[os.Args[1]], id: env["TUYA_ACCESS_ID"], secret: env["TUYA_ACCESS_SECRET"], http: &http.Client{Timeout: 15 * time.Second}}
		res, err := c.get("/v1.0/token?grant_type=1")
		if err != nil {
			fmt.Println("토큰 실패:", err)
			os.Exit(1)
		}
		var tok struct {
			AccessToken string `json:"access_token"`
			UID         string `json:"uid"`
		}
		_ = json.Unmarshal(res, &tok)
		c.token = tok.AccessToken
		for _, p := range os.Args[2:] {
			res, err := c.get(p)
			if err != nil {
				fmt.Printf("%s → %v\n", p, err)
				continue
			}
			s := string(res)
			for _, k := range []string{`"local_key":"`, `"localKey":"`} {
				for i := strings.Index(s, k); i >= 0; i = strings.Index(s[i+1:], k) + i + 1 {
					j := i + len(k)
					if e := strings.IndexByte(s[j:], '"'); e > 2 {
						s = s[:j+2] + strings.Repeat("*", e-2) + s[j+e:]
					}
					if strings.Index(s[i+1:], k) < 0 {
						break
					}
				}
			}
			if len(s) > 3000 {
				s = s[:3000] + "…"
			}
			fmt.Printf("%s → %s\n", p, s)
		}
		return
	}

	// 토큰은 프로젝트를 만든 데이터센터 어디서든 받을 수 있다. 기기는 스마트라이프 계정이 있는 데이터센터에서만 보인다.
	type found struct {
		region  string
		devices []map[string]any
	}
	var hit *found
	for _, r := range order {
		c := &client{base: regions[r], id: env["TUYA_ACCESS_ID"], secret: env["TUYA_ACCESS_SECRET"], http: &http.Client{Timeout: 15 * time.Second}}
		res, err := c.get("/v1.0/token?grant_type=1")
		if err != nil {
			fmt.Printf("[%s] 토큰 실패: %v\n", r, err)
			continue
		}
		var tok struct {
			AccessToken string `json:"access_token"`
		}
		_ = json.Unmarshal(res, &tok)
		c.token = tok.AccessToken
		var all []map[string]any
		rowKey := ""
		for page := 0; page < 10; page++ {
			q := "/v1.0/iot-01/associated-users/devices?size=100"
			if rowKey != "" {
				q = "/v1.0/iot-01/associated-users/devices?last_row_key=" + rowKey + "&size=100"
			}
			res, err := c.get(q)
			if err != nil {
				fmt.Printf("[%s] 기기 목록 실패: %v\n", r, err)
				break
			}
			var p struct {
				Devices    []map[string]any `json:"devices"`
				HasMore    bool             `json:"has_more"`
				LastRowKey string           `json:"last_row_key"`
			}
			_ = json.Unmarshal(res, &p)
			all = append(all, p.Devices...)
			if !p.HasMore || p.LastRowKey == "" {
				break
			}
			rowKey = p.LastRowKey
		}
		fmt.Printf("[%s] 기기 %d개\n", r, len(all))
		if len(all) == 0 {
			continue
		}
		hit = &found{r, all}

		// 기기마다 기능 목록(명령 코드, 상태 코드, 값 범위)과 지금 상태, 가능하면 DP 번호가 든 데이터 모델을 받는다
		for _, d := range all {
			id, _ := d["id"].(string)
			fmt.Printf("\n== %v (%v) id=%s 종류=%v 제품=%v ip=%v 온라인=%v 로컬키=%s\n",
				d["name"], d["product_name"], mask(id, 4), d["category"], d["product_id"], d["ip"], d["online"], mask(fmt.Sprint(d["local_key"]), 2))
			for _, ep := range []struct{ name, path string }{
				{"spec", "/v1.0/iot-03/devices/" + id + "/specification"},
				{"status", "/v1.0/iot-03/devices/" + id + "/status"},
				{"model", "/v2.0/cloud/thing/" + id + "/model"},
			} {
				res, err := c.get(ep.path)
				if err != nil {
					fmt.Printf("  %s: %v\n", ep.name, err)
					continue
				}
				d["_"+ep.name] = res
				var pretty bytes.Buffer
				_ = json.Indent(&pretty, res, "  ", "  ")
				out := pretty.String()
				if len(out) > 4000 {
					out = out[:4000] + " …(잘림)"
				}
				fmt.Printf("  %s: %s\n", ep.name, out)
			}
		}
		break
	}
	if hit == nil {
		fmt.Println("\n기기를 찾지 못했다. 클라우드 프로젝트에 스마트라이프 계정을 연결했는지, 데이터센터가 계정과 같은지 본다")
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(map[string]any{"region": hit.region, "devices": hit.devices}, "", "  ")
	out := filepath.Join(dir, "tuya-devices.json")
	if err := os.WriteFile(out, b, 0o600); err != nil {
		fmt.Println("저장 실패:", err)
		os.Exit(1)
	}
	fmt.Printf("\n저장: %s (로컬 키 포함, 저장소 밖)\n", out)
}
