package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	. "github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
	routing_session "github.com/xtls/xray-core/features/routing/session"
)

type webhookSink struct {
	mu   sync.Mutex
	hits []string
	srv  *httptest.Server
}

func newWebhookSink(t *testing.T) *webhookSink {
	t.Helper()
	s := &webhookSink{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Email       string `json:"email"`
			Network     string `json:"network"`
			Destination string `json:"destination"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.hits = append(s.hits, body.Email+" "+body.Network+":"+body.Destination)
		s.mu.Unlock()
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func webhookCtx(email string, dest net.Destination) routing.Context {
	ctx := session.ContextWithInbound(context.Background(), &session.Inbound{
		User: &protocol.MemoryUser{Email: email},
	})
	ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{Target: dest}})
	return routing_session.AsRoutingContext(ctx)
}

func fireAll(t *testing.T, cfg *WebhookConfig, ctxs []routing.Context) {
	t.Helper()
	h, err := NewWebhookNotifier(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range ctxs {
		h.Fire(ctx, "direct")
	}
	h.Close() // waits for in-flight posts
}

func TestWebhookDeduplicationModes(t *testing.T) {
	udp := func(ip string, port net.Port) net.Destination {
		return net.UDPDestination(net.ParseAddress(ip), port)
	}
	tcp := func(ip string, port net.Port) net.Destination {
		return net.TCPDestination(net.ParseAddress(ip), port)
	}
	events := []routing.Context{
		webhookCtx("a", udp("1.1.1.1", 161)),
		webhookCtx("a", udp("1.1.1.1", 161)), // same user + destination
		webhookCtx("a", udp("1.1.1.2", 161)), // new host
		webhookCtx("a", udp("1.1.1.1", 389)), // same host, new port
		webhookCtx("a", tcp("1.1.1.1", 161)), // same host and port, other network
		webhookCtx("b", udp("1.1.1.1", 161)), // other user
		webhookCtx("", udp("9.9.9.9", 161)),  // no user: never deduplicated
		webhookCtx("", udp("9.9.9.9", 161)),
	}

	cases := []struct {
		name string
		cfg  func(url string) *WebhookConfig
		want int
	}{
		{"disabled", func(url string) *WebhookConfig {
			return &WebhookConfig{Url: url}
		}, 8},
		{"per user (default)", func(url string) *WebhookConfig {
			return &WebhookConfig{Url: url, Deduplication: 60}
		}, 4}, // a, b, and both events without a user
		{"per destination", func(url string) *WebhookConfig {
			return &WebhookConfig{Url: url, Deduplication: 60, PerDestination: true}
		}, 7}, // only the repeated a -> udp:1.1.1.1:161 is dropped
		{"per destination without ttl", func(url string) *WebhookConfig {
			return &WebhookConfig{Url: url, PerDestination: true}
		}, 8},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink := newWebhookSink(t)
			fireAll(t, tc.cfg(sink.srv.URL), events)
			sink.mu.Lock()
			defer sink.mu.Unlock()
			if len(sink.hits) != tc.want {
				t.Fatalf("got %d webhooks, want %d: %v", len(sink.hits), tc.want, sink.hits)
			}
		})
	}
}
