package main

// control: 조명, 난방, 환기를 실제로 바꿔 보고 반영 시간을 잰다.
// 시작할 때 상태를 읽어 두고, 끝나면(오류가 나도) 그 상태로 되돌린다.
// 일괄소등(퇴실 스위치)과 가스 밸브는 건드리지 않는다.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// findKey returns the first value for key anywhere in decoded JSON.
func findKey(v any, key string) (any, bool) {
	switch t := v.(type) {
	case map[string]any:
		if x, ok := t[key]; ok {
			return x, true
		}
		for _, x := range t {
			if r, ok := findKey(x, key); ok {
				return r, true
			}
		}
	case []any:
		for _, x := range t {
			if r, ok := findKey(x, key); ok {
				return r, true
			}
		}
	}
	return nil, false
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

type ctl struct {
	*client
	log func(kind string, v any)
}

// get calls a signed GET under v18/mhps/auth/device and decodes JSON.
func (c *ctl) get(path string, args ...string) (any, error) {
	status, body, err := c.do(http.MethodGet, "v18/mhps/auth/device/"+path, signed(args...))
	if err != nil {
		return nil, err
	}
	var v any
	if json.Unmarshal(body, &v) != nil {
		v = string(body)
	}
	c.log("http", map[string]any{"path": path, "status": status, "body": v})
	if status != 200 {
		return v, fmt.Errorf("%s: HTTP %d", path, status)
	}
	if code, ok := findKey(v, "errCode"); ok && code != nil {
		return v, fmt.Errorf("%s: errCode=%v errDesc=%v", path, code, func() any { d, _ := findKey(v, "errDesc"); return d }())
	}
	return v, nil
}

func (c *ctl) field(dtype, addr, key string) (string, error) {
	v, err := c.get(fmt.Sprintf("%s/%s/state", dtype, addr), addr)
	if err != nil {
		return "", err
	}
	x, _ := findKey(v, key)
	return str(x), nil
}

// waitFor polls state until key == want. It resends cmd once if nothing changed after 6s.
func (c *ctl) waitFor(dtype, addr, key, want string, cmd func() error) (time.Duration, error) {
	start := time.Now()
	resent := false
	for time.Since(start) < 20*time.Second {
		time.Sleep(time.Second)
		got, err := c.field(dtype, addr, key)
		if err == nil && got == want {
			return time.Since(start), nil
		}
		if !resent && time.Since(start) > 6*time.Second {
			resent = true
			c.log("resend", map[string]any{"device": dtype + addr, key: want})
			fmt.Printf("    6초 안에 반영되지 않아 한 번 다시 보냄\n")
			if err := cmd(); err != nil {
				return time.Since(start), err
			}
		}
	}
	return time.Since(start), errors.New("20초 안에 반영되지 않음")
}

// step sends cmd and waits for key == want, printing the timing.
func (c *ctl) step(label, dtype, addr, key, want string, cmd func() error) error {
	fmt.Printf("  %-34s", label)
	t0 := time.Now()
	if err := cmd(); err != nil {
		fmt.Println("명령 오류:", err)
		return err
	}
	ack := time.Since(t0)
	d, err := c.waitFor(dtype, addr, key, want, cmd)
	if err != nil {
		fmt.Printf("실패 (%v)\n", err)
		c.log("step", map[string]any{"label": label, "ok": false, "err": err.Error()})
		return err
	}
	fmt.Printf("응답 %4dms, 상태 반영 %.1f초\n", ack.Milliseconds(), d.Seconds())
	c.log("step", map[string]any{"label": label, "ok": true, "ackMs": ack.Milliseconds(), "reflectSec": d.Seconds()})
	return nil
}

func (c *ctl) power(dtype, addr, p string) func() error {
	return func() error { _, err := c.get(fmt.Sprintf("%s/%s/power/%s", dtype, addr, p), addr, p); return err }
}

func (c *ctl) oneFunc(dtype, addr, name, value string) func() error {
	return func() error {
		_, err := c.get(fmt.Sprintf("%s/%s/one_function/%s/%s", dtype, addr, name, value), addr, name, value)
		return err
	}
}

func (c *ctl) boilerPower(addr, room, water string) func() error {
	return func() error {
		_, err := c.get(fmt.Sprintf("boiler/bl/%s/power/%s/%s", addr, room, water), addr, room, water)
		return err
	}
}

// ---------------------------------------------------------------- 시험

func (c *ctl) testLight(addr string) error {
	fmt.Printf("\n[조명 jm%s]\n", addr)
	orig, err := c.field("light", addr, "power")
	if err != nil {
		return err
	}
	fmt.Printf("  시작 상태: power=%s\n", orig)
	defer c.restore("조명", func() error {
		return c.step("되돌리기 power="+orig, "light", addr, "power", orig, c.power("light", addr, orig))
	})
	on, off := "1", "0"
	if err := c.step("켜기", "light", addr, "power", on, c.power("light", addr, on)); err != nil {
		return err
	}
	time.Sleep(2 * time.Second)
	return c.step("끄기", "light", addr, "power", off, c.power("light", addr, off))
}

func (c *ctl) testBoiler(addr string) error {
	fmt.Printf("\n[난방 bl%s]\n", addr)
	room, err := c.field("boiler/bl", addr, "powerRoom")
	if err != nil {
		return err
	}
	desire, _ := c.field("boiler/bl", addr, "heatingDesireRoom")
	water, _ := c.field("boiler/bl", addr, "powerWater")
	if water != "1" {
		water = "0"
	}
	fmt.Printf("  시작 상태: powerRoom=%s 설정=%s°C powerWater=%s\n", room, desire, water)
	defer c.restore("난방", func() error {
		e1 := c.step("되돌리기 설정 "+desire+"°C", "boiler/bl", addr, "heatingDesireRoom", desire, c.oneFunc("boiler/bl", addr, "heatingdesireroom", desire))
		e2 := c.step("되돌리기 powerRoom="+room, "boiler/bl", addr, "powerRoom", room, c.boilerPower(addr, room, water))
		return errors.Join(e1, e2)
	})
	if err := c.step("켜기", "boiler/bl", addr, "powerRoom", "1", c.boilerPower(addr, "1", water)); err != nil {
		return err
	}
	d, err := strconv.Atoi(desire)
	if err != nil {
		return fmt.Errorf("설정 온도를 읽지 못함: %q", desire)
	}
	up := strconv.Itoa(d + 1)
	if err := c.step("설정 온도 "+up+"°C", "boiler/bl", addr, "heatingDesireRoom", up, c.oneFunc("boiler/bl", addr, "heatingdesireroom", up)); err != nil {
		return err
	}
	return nil
}

func (c *ctl) testFan(addr string) error {
	fmt.Printf("\n[환기 vf%s]\n", addr)
	p, err := c.field("fan", addr, "power")
	if err != nil {
		return err
	}
	flow, _ := c.field("fan", addr, "flowRate")
	fmt.Printf("  시작 상태: power=%s flowRate=%s (1=강 2=중 3=약)\n", p, flow)
	defer c.restore("환기", func() error {
		var e1 error
		if flow != "" {
			e1 = c.step("되돌리기 풍량 "+flow, "fan", addr, "flowRate", flow, c.oneFunc("fan", addr, "flowrate", flow))
		}
		e2 := c.step("되돌리기 power="+p, "fan", addr, "power", p, c.power("fan", addr, p))
		return errors.Join(e1, e2)
	})
	if err := c.step("켜기", "fan", addr, "power", "1", c.power("fan", addr, "1")); err != nil {
		return err
	}
	other := "3"
	if flow == "3" {
		other = "2"
	}
	return c.step("풍량 "+other, "fan", addr, "flowRate", other, c.oneFunc("fan", addr, "flowrate", other))
}

func (c *ctl) restore(name string, fn func() error) {
	if err := fn(); err != nil {
		fmt.Printf("  !! %s 되돌리기 실패: %v. sHome 앱에서 직접 확인해 주세요\n", name, err)
		c.log("restore-failed", map[string]any{"device": name, "err": err.Error()})
	}
}

func runControl(args []string) error {
	fs := flag.NewFlagSet("control", flag.ExitOnError)
	envPath := fs.String("env", filepath.Join(configDir(), "shome.env"), "SHOME_ID, SHOME_PW가 든 파일")
	out := fs.String("out", "shomecheck-results", "결과 폴더")
	light := fs.String("light", "", "시험할 조명 주소(예: 01)")
	boiler := fs.String("boiler", "", "시험할 난방(bl) 주소(예: 01)")
	fan := fs.String("fan", "", "시험할 환기 주소(예: 01)")
	fs.Parse(args)

	env, err := readEnv(*envPath)
	if err != nil {
		return err
	}
	dev, _, err := deviceID(configDir())
	if err != nil {
		return err
	}
	dir := filepath.Join(*out, "control-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	logf := func(kind string, v any) {
		b, _ := json.Marshal(map[string]any{"t": time.Now().Format(time.RFC3339Nano), "kind": kind, "data": v})
		f.Write(append(b, '\n'))
	}

	cl := &client{http: &http.Client{Timeout: 20 * time.Second}, userID: env["SHOME_ID"], password: env["SHOME_PW"], deviceID: dev}
	if err := cl.doLogin(); err != nil {
		return err
	}
	c := &ctl{client: cl, log: logf}
	fmt.Println("로그인 성공. 시험 시작")

	var errs []error
	if *light != "" {
		errs = append(errs, c.testLight(*light))
	}
	if *boiler != "" {
		errs = append(errs, c.testBoiler(*boiler))
	}
	if *fan != "" {
		errs = append(errs, c.testFan(*fan))
	}
	fmt.Println("\n기록:", filepath.Join(dir, "events.jsonl"))
	return errors.Join(errs...)
}
