package shome

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// stallListener holds the first n connections without answering, so the
// client's TLS handshake on them times out, like the Jetson's WiFi stalls.
type stallListener struct {
	net.Listener
	mu   sync.Mutex
	n    int
	held []net.Conn
}

func (l *stallListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		l.mu.Lock()
		if l.n > 0 {
			l.n--
			l.held = append(l.held, c)
			l.mu.Unlock()
			continue
		}
		l.mu.Unlock()
		return c, nil
	}
}

func (l *stallListener) heldCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.held)
}

func (l *stallListener) Close() error {
	l.mu.Lock()
	for _, c := range l.held {
		c.Close()
	}
	l.mu.Unlock()
	return l.Listener.Close()
}

// stallingServer is a TLS server whose first stall connections never finish
// the handshake. It counts the requests that reached the handler.
func stallingServer(t *testing.T, stall int) (*Client, *stallListener, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{"deviceList":[]}`))
	}))
	l := &stallListener{Listener: srv.Listener, n: stall}
	srv.Listener = l
	srv.StartTLS()
	t.Cleanup(srv.Close)

	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSHandshakeTimeout = 200 * time.Millisecond
	c := NewClient("user", "pw", "0123456789abcdef")
	c.BaseURL = srv.URL + "/"
	c.http = &http.Client{Timeout: 2 * time.Second, Transport: tr}
	c.retryWaits = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	return c, l, &hits
}

func TestHandshakeTimeoutIsTriedAgain(t *testing.T) {
	c, l, hits := stallingServer(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := c.Get(ctx, "device/light/all_state"); err != nil {
		t.Fatalf("Get after two stalled handshakes: %v", err)
	}
	if got := l.heldCount(); got != 2 {
		t.Errorf("stalled connections = %d, want 2", got)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("requests that reached the server = %d, want 1", got)
	}
}

func TestHandshakeTimeoutGivesUpAfterRetries(t *testing.T) {
	c, l, hits := stallingServer(t, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := c.Get(ctx, "device/light/all_state"); err == nil {
		t.Fatal("Get succeeded although every try stalled")
	}
	if got := l.heldCount(); got != 3 {
		t.Errorf("tries = %d, want 3 (one plus two retries)", got)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("requests that reached the server = %d, want 0", got)
	}
}

// A request that reached the server may have been a command (they are GETs
// too), so a timeout waiting for the answer must not send it again.
func TestSentRequestIsNotRepeated(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs first, so srv.Close does not wait on the handler

	c := NewClient("user", "pw", "0123456789abcdef")
	c.BaseURL = srv.URL + "/"
	c.http = &http.Client{Timeout: 200 * time.Millisecond}
	c.retryWaits = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := c.Get(ctx, "device/light/01/on"); err == nil {
		t.Fatal("Get succeeded although the server never answered")
	}
	time.Sleep(100 * time.Millisecond)
	if got := hits.Load(); got != 1 {
		t.Errorf("requests that reached the server = %d, want 1", got)
	}
}
