package bridge

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"quasarbridge/internal/assistant"
	"quasarbridge/internal/journal"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type Proxy struct {
	Role           string
	Token          string
	RelayUpstreams []string
	mu             sync.Mutex
	failedUntil    map[string]time.Time
	Journal        *journal.Writer
	Subscriptions  *SubscriptionMonitor
	Upstream       string
	Observer       func(direction string, kind websocket.MessageType, data []byte)
	NewSession     func(context.Context, Sender, Sender) Session
}

type Sender func(context.Context, websocket.MessageType, []byte) error
type Session interface {
	Client(context.Context, websocket.MessageType, []byte) error
	Server(context.Context, websocket.MessageType, []byte) error
	Close()
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.Role == "server" {
		got, want := sha256.Sum256([]byte(r.Header.Get("X-Bridge-Token"))), sha256.Sum256([]byte(p.Token))
		if p.Token == "" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	headers := r.Header.Clone()
	for _, key := range []string{"Connection", "Upgrade", "Sec-WebSocket-Key", "Sec-WebSocket-Version", "Sec-WebSocket-Extensions", "Sec-WebSocket-Protocol"} {
		headers.Del(key)
	}
	headers.Del("X-Bridge-Token")
	var protocols []string
	for value := range strings.SplitSeq(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		if value = strings.TrimSpace(value); value != "" {
			protocols = append(protocols, value)
		}
	}
	up, u, relay, err := p.connect(r, headers, protocols)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer up.CloseNow()
	var selected []string
	if proto := up.Subprotocol(); proto != "" {
		selected = []string{proto}
	}
	down, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: selected, OriginPatterns: p.originPatterns(u)})
	if err != nil {
		return
	}
	defer down.CloseNow()
	down.SetReadLimit(8 << 20)
	up.SetReadLimit(8 << 20)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	ctx = assistant.WithSnapshotRemote(ctx, remote)
	var session Session
	var trace *conversation
	downSend := Sender(down.Write)
	if p.Journal != nil && !relay {
		trace = newConversation(p.Journal)
		if p.NewSession != nil {
			trace.initialRoute = ""
		}
		downSend = func(ctx context.Context, k websocket.MessageType, data []byte) error {
			if err := down.Write(ctx, k, data); err != nil {
				return err
			}
			trace.server(data, true)
			return nil
		}
	}
	if p.NewSession != nil && !relay {
		session = p.NewSession(ctx, up.Write, downSend)
		if n, ok := session.(*Native); ok && trace != nil {
			n.OnRoute = trace.route
		}
	}
	if p.Subscriptions != nil && !relay {
		session = p.Subscriptions.NewSession(up.Write, downSend, session)
	}
	if session != nil {
		defer session.Close()
	}
	copyMessages := func(dst, src *websocket.Conn, direction string) {
		defer cancel()
		for {
			kind, data, err := src.Read(ctx)
			if err != nil {
				return
			}
			if trace != nil {
				if direction == "client" {
					trace.client(data)
				} else {
					trace.server(data, false)
				}
			}
			if p.Observer != nil {
				p.Observer(direction, kind, data)
			}
			if session != nil {
				if direction == "client" {
					err = session.Client(ctx, kind, data)
				} else {
					err = session.Server(ctx, kind, data)
				}
				if err != nil {
					return
				}
				continue
			}
			send := Sender(dst.Write)
			if direction == "server" {
				send = downSend
			}
			if err := send(ctx, kind, data); err != nil {
				return
			}
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() { copyMessages(up, down, "client") })
	wg.Go(func() { copyMessages(down, up, "server") })
	wg.Wait()
}

func (p *Proxy) connect(r *http.Request, headers http.Header, protocols []string) (*websocket.Conn, *url.URL, bool, error) {
	dial := func(raw string, relay bool) (*websocket.Conn, *url.URL, error) {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return nil, nil, fmt.Errorf("invalid upstream")
		}
		if r.URL.RawQuery != "" {
			if u.RawQuery != "" {
				u.RawQuery += "&"
			}
			u.RawQuery += r.URL.RawQuery
		}
		h := headers.Clone()
		timeout := 15 * time.Second
		if relay {
			h.Set("X-Bridge-Token", p.Token)
			timeout = 3 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		// Do not forward credentials to a redirect target.
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		c, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPHeader: h, Subprotocols: protocols, HTTPClient: client})
		return c, u, err
	}
	if p.Role == "relay" {
		for _, raw := range p.RelayUpstreams {
			p.mu.Lock()
			skip := time.Now().Before(p.failedUntil[raw])
			p.mu.Unlock()
			if skip {
				continue
			}
			c, u, err := dial(raw, true)
			if err == nil {
				return c, u, true, nil
			}
			if r.Context().Err() != nil {
				return nil, nil, false, r.Context().Err()
			}
			p.mu.Lock()
			if p.failedUntil == nil {
				p.failedUntil = make(map[string]time.Time)
			}
			p.failedUntil[raw] = time.Now().Add(30 * time.Second)
			p.mu.Unlock()
		}
	}
	c, u, err := dial(p.Upstream, false)
	return c, u, false, err
}

// originPatterns accepts the chosen upstream host and the original Yandex host, so a relay
// keeps accepting the Origin the speaker sends to Yandex.
func (p *Proxy) originPatterns(u *url.URL) []string {
	patterns := []string{u.Hostname()}
	if y, err := url.Parse(p.Upstream); err == nil && y.Hostname() != "" && y.Hostname() != u.Hostname() {
		patterns = append(patterns, y.Hostname())
	}
	return patterns
}
