package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vishen/go-chromecast/cast"
)

const (
	nsConnection = "urn:x-cast:com.google.cast.tp.connection"
	nsHeartbeat  = "urn:x-cast:com.google.cast.tp.heartbeat"
	nsReceiver   = "urn:x-cast:com.google.cast.receiver"
	nsDashCast   = "urn:x-cast:com.madmod.dashcast"

	appDashCast = "84912283"
	appBackdrop = "E8C28D3C"

	senderID   = "sender-0"
	receiverID = "receiver-0"
)

// msg is a JSON payload for go-chromecast's cast.Connection.Send.
type msg map[string]any

func (m msg) SetRequestId(id int) {
	if id > 0 {
		m["requestId"] = id
	}
}

// App is one entry of RECEIVER_STATUS.applications.
type App struct {
	AppID        string `json:"appId"`
	DisplayName  string `json:"displayName"`
	IsIdleScreen bool   `json:"isIdleScreen"`
	SessionID    string `json:"sessionId"`
	StatusText   string `json:"statusText"`
	TransportID  string `json:"transportId"`
}

// Status is the parsed RECEIVER_STATUS.
type Status struct {
	Apps   []App `json:"applications"`
	Volume struct {
		Level float64 `json:"level"`
		Muted bool    `json:"muted"`
	} `json:"volume"`
}

// Top returns the app currently on screen, or nil when nothing runs.
func (s Status) Top() *App {
	if len(s.Apps) == 0 {
		return nil
	}
	return &s.Apps[0]
}

// Event is a message the device sent without us waiting for it.
type Event struct {
	At        time.Time
	Source    string
	Namespace string
	Payload   map[string]any
}

// Client is a minimal Cast v2 sender on top of go-chromecast's TLS connection.
type Client struct {
	conn    *cast.Connection
	nextID  atomic.Int64
	mu      sync.Mutex
	waiters map[int]chan map[string]any
	Events  chan Event
	closed  chan struct{}
	once    sync.Once
}

func Dial(addr string, port int) (*Client, error) {
	c := &Client{
		conn:    cast.NewConnection(),
		waiters: map[int]chan map[string]any{},
		Events:  make(chan Event, 128),
		closed:  make(chan struct{}),
	}
	if err := c.conn.Start(addr, port); err != nil {
		return nil, err
	}
	go c.readLoop()
	if err := c.send(receiverID, nsConnection, msg{"type": "CONNECT"}); err != nil {
		c.Close()
		return nil, err
	}
	go c.pingLoop()
	return c, nil
}

func (c *Client) Close() {
	c.once.Do(func() {
		close(c.closed)
		_ = c.conn.Close()
	})
}

func (c *Client) send(dest, ns string, p msg) error {
	return c.conn.Send(0, p, senderID, dest, ns)
}

func (c *Client) request(ctx context.Context, dest, ns string, p msg) (map[string]any, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	id := int(c.nextID.Add(1))
	p["requestId"] = id
	ch := make(chan map[string]any, 1)
	c.mu.Lock()
	c.waiters[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiters, id)
		c.mu.Unlock()
	}()
	if err := c.send(dest, ns, p); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closed:
		return nil, errors.New("connection closed")
	}
}

func (c *Client) readLoop() {
	for m := range c.conn.MsgChan() {
		if m.PayloadUtf8 == nil {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(*m.PayloadUtf8), &payload); err != nil {
			continue
		}
		if id, ok := payload["requestId"].(float64); ok && id > 0 {
			c.mu.Lock()
			ch := c.waiters[int(id)]
			c.mu.Unlock()
			if ch != nil {
				ch <- payload
				continue
			}
		}
		ev := Event{At: time.Now(), Payload: payload}
		if m.SourceId != nil {
			ev.Source = *m.SourceId
		}
		if m.Namespace != nil {
			ev.Namespace = *m.Namespace
		}
		select {
		case c.Events <- ev:
		default:
		}
	}
	c.Close()
}

func (c *Client) pingLoop() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-t.C:
			if err := c.send(receiverID, nsHeartbeat, msg{"type": "PING"}); err != nil {
				c.Close()
				return
			}
		}
	}
}

func parseStatus(r map[string]any) (Status, error) {
	var s Status
	if t, _ := r["type"].(string); t != "RECEIVER_STATUS" {
		return s, fmt.Errorf("unexpected reply: %v", r)
	}
	raw, err := json.Marshal(r["status"])
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s)
	return s, err
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	r, err := c.request(ctx, receiverID, nsReceiver, msg{"type": "GET_STATUS"})
	if err != nil {
		return Status{}, err
	}
	return parseStatus(r)
}

func (c *Client) Launch(ctx context.Context, appID string) (Status, error) {
	r, err := c.request(ctx, receiverID, nsReceiver, msg{"type": "LAUNCH", "appId": appID})
	if err != nil {
		return Status{}, err
	}
	return parseStatus(r)
}

func (c *Client) Stop(ctx context.Context, sessionID string) error {
	_, err := c.request(ctx, receiverID, nsReceiver, msg{"type": "STOP", "sessionId": sessionID})
	return err
}

// LoadDashCast starts the public DashCast receiver and points it at url.
// force=true makes DashCast navigate to the page instead of using an iframe,
// so the page can start its own Cast receiver context.
func (c *Client) LoadDashCast(ctx context.Context, url string) (App, error) {
	st, err := c.Status(ctx)
	if err != nil {
		return App{}, err
	}
	if top := st.Top(); top != nil && top.AppID == appDashCast {
		_ = c.Stop(ctx, top.SessionID)
		time.Sleep(time.Second)
	}
	if _, err := c.Launch(ctx, appDashCast); err != nil {
		return App{}, fmt.Errorf("launch DashCast: %w", err)
	}
	ready := regexp.MustCompile(`(?i)ready`)
	var app *App
	for i := 0; i < 30; i++ {
		st, err = c.Status(ctx)
		if err == nil {
			if top := st.Top(); top != nil && top.AppID == appDashCast {
				app = top
				if ready.MatchString(top.StatusText) {
					break
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if app == nil {
		return App{}, errors.New("DashCast did not start")
	}
	if err := c.send(app.TransportID, nsConnection, msg{"type": "CONNECT"}); err != nil {
		return *app, err
	}
	err = c.send(app.TransportID, nsDashCast, msg{"url": url, "force": true, "reload": false, "reload_time": 0})
	return *app, err
}
