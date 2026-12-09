// Command matecheck reads the hot-water mat's status over Bluetooth and, with
// -power on|off, turns it on or off. It runs on the Jetson; the mat's
// address and ID come from ~/.config/smartria/mate.env (MATE_ADDR, MATE_ID),
// never from the command line.
package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nhtakb53/smartria/internal/mate"
)

func main() {
	home, _ := os.UserHomeDir()
	env := flag.String("env", filepath.Join(home, ".config", "smartria", "mate.env"), "MATE_ADDR and MATE_ID")
	power := flag.String("power", "", "on or off; empty only reads the status")
	tries := flag.Int("tries", 10, "connection attempts")
	flag.Parse()

	vals, err := readEnv(*env)
	if err != nil {
		fail(err)
	}
	id, err := hex.DecodeString(vals["MATE_ID"])
	if err != nil || len(id) != 6 || vals["MATE_ADDR"] == "" {
		fail(fmt.Errorf("%s: need MATE_ADDR and a 6-byte MATE_ID", *env))
	}
	c := &mate.Client{Addr: vals["MATE_ADDR"], Tries: *tries, Log: slog.New(slog.NewTextHandler(os.Stderr, nil))}
	copy(c.ID[:], id)

	var want *bool
	switch *power {
	case "":
	case "on", "off":
		w := *power == "on"
		want = &w
	default:
		fail(fmt.Errorf("-power: on or off"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	start := time.Now()
	s, err := c.Do(ctx, want)
	if err != nil {
		fail(err)
	}
	fmt.Printf("%.1fs mode %d on %v [% x]\n", time.Since(start).Seconds(), s.Mode(), s.On(), s.Bytes())
}

func readEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && !strings.HasPrefix(k, "#") {
			m[k] = v
		}
	}
	return m, sc.Err()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "matecheck:", err)
	os.Exit(1)
}
