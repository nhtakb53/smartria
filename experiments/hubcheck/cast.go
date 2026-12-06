package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// cmdCast puts a page (the smartria dashboard) on the Hub through DashCast.
// The address may carry a screen token after #t=, so "-url -" reads it from
// standard input instead of the command line, where other processes see it.
//
// With -keep it stays running and puts the page back whenever the Hub has
// returned to its own idle screen. It never replaces another app (music,
// a video, a timer someone set), only the idle screen.
func cmdCast(args []string) error {
	fs, sel := hubFlags("cast", args)
	url := fs.String("url", "", "띄울 주소, - 이면 표준 입력에서 한 줄")
	keep := fs.Bool("keep", false, "Hub가 기본 화면으로 돌아가면 다시 띄운다(다른 앱은 건드리지 않음)")
	every := fs.Duration("every", 30*time.Second, "-keep 일 때 Hub 상태를 보는 간격")
	fs.Parse(args)
	if *url == "-" {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return fmt.Errorf("표준 입력에서 주소를 읽지 못했다: %w", err)
		}
		*url = strings.TrimSpace(line)
	}
	if !strings.HasPrefix(*url, "http://") && !strings.HasPrefix(*url, "https://") {
		return errors.New("-url 에 http:// 주소가 필요하다")
	}
	h, err := pickHub(*sel)
	if err != nil {
		return err
	}
	logf := func(f string, a ...any) {
		fmt.Printf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(f, a...))
	}
	page := (*url)[:strings.IndexAny(*url+"#", "#")] // never print the token
	put := func() error {
		c, err := Dial(h.Addr, h.Port)
		if err != nil {
			return err
		}
		defer c.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := c.LoadDashCast(ctx, *url); err != nil {
			return err
		}
		logf("띄움 %s → %s", page, h.Name)
		return nil
	}
	if err := put(); err != nil {
		return err
	}
	if !*keep {
		return nil
	}
	for {
		time.Sleep(*every)
		c, err := Dial(h.Addr, h.Port)
		if err != nil {
			logf("Hub 연결 실패: %v", err)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		st, err := c.Status(ctx)
		cancel()
		c.Close()
		if err != nil {
			logf("상태 읽기 실패: %v", err)
			continue
		}
		top := st.Top()
		switch {
		case top != nil && top.AppID == appDashCast:
			// still up
		case top == nil || top.IsIdleScreen:
			logf("Hub가 기본 화면으로 돌아감, 다시 띄움")
			if err := put(); err != nil {
				logf("다시 띄우기 실패: %v", err)
			}
		default:
			logf("다른 앱이 떠 있음(%s), 기다림", top.DisplayName)
		}
	}
}
