package client

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"road-proxy-v3/internal/config"
)

func TestMixedListenersReleaseOnBindError(t *testing.T) {
	for _, blocked := range []string{"tcp", "udp"} {
		t.Run(blocked, func(t *testing.T) {
			tcp, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer tcp.Close()
			udp, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer udp.Close()
			cfg := config.DefaultClient()
			cfg.ListenAddr = tcp.Addr().String()
			cfg.UDPListeners = []config.UDPListener{{ListenAddr: udp.LocalAddr().String(), Target: "game"}}
			if blocked == "tcp" {
				_ = udp.Close()
			} else {
				_ = tcp.Close()
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- New(cfg, log.New(io.Discard, "", 0)).Start(ctx) }()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "listen") {
					t.Fatalf("expected bind error, got %v", err)
				}
			case <-time.After(3 * time.Second):
				cancel()
				t.Fatal("mixed client did not stop after a listener failed")
			}
			_ = tcp.Close()
			_ = udp.Close()
			tcpAgain, err := net.Listen("tcp", cfg.ListenAddr)
			if err != nil {
				t.Fatalf("TCP listener leaked: %v", err)
			}
			defer tcpAgain.Close()
			udpAgain, err := net.ListenPacket("udp", cfg.UDPListeners[0].ListenAddr)
			if err != nil {
				t.Fatalf("UDP listener leaked: %v", err)
			}
			defer udpAgain.Close()
		})
	}
}

func TestBuildWSURLAddsPluginQuery(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.ServerWSURL = "ws://localhost:8080/ws"
	cfg.PluginName = "minecraft"

	tunnel := New(cfg, nil)

	wsURL, err := tunnel.buildWSURL()
	if err != nil {
		t.Fatalf("buildWSURL failed: %v", err)
	}

	if wsURL != "ws://localhost:8080/ws?plugin=minecraft" {
		t.Fatalf("unexpected ws url: %s", wsURL)
	}
}

func TestBuildWSURLKeepsExistingPluginQuery(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.ServerWSURL = "ws://localhost:8080/ws?plugin=valve"
	cfg.PluginName = "minecraft"

	tunnel := New(cfg, nil)

	wsURL, err := tunnel.buildWSURL()
	if err != nil {
		t.Fatalf("buildWSURL failed: %v", err)
	}

	if wsURL != "ws://localhost:8080/ws?plugin=valve" {
		t.Fatalf("unexpected ws url: %s", wsURL)
	}
}

func TestBuildWSURLForTargetAddsTargetQuery(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.ServerWSURL = "ws://localhost:8080/ws?plugin=son-of-the-forest-udp"
	cfg.PluginName = "son-of-the-forest-udp"

	tunnel := New(cfg, nil)

	wsURL, err := tunnel.buildWSURLForTarget("query")
	if err != nil {
		t.Fatalf("buildWSURLForTarget failed: %v", err)
	}

	if wsURL != "ws://localhost:8080/ws?plugin=son-of-the-forest-udp&target=query" {
		t.Fatalf("unexpected ws url: %s", wsURL)
	}
}

func TestBuildWSURLForTargetOverridesExistingTargetQuery(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.ServerWSURL = "ws://localhost:8080/ws?plugin=game&target=old"
	cfg.PluginName = "game"

	tunnel := New(cfg, nil)

	wsURL, err := tunnel.buildWSURLForTarget("new")
	if err != nil {
		t.Fatalf("buildWSURLForTarget failed: %v", err)
	}

	if wsURL != "ws://localhost:8080/ws?plugin=game&target=new" {
		t.Fatalf("unexpected ws url: %s", wsURL)
	}
}

func TestBuildWSURLRejectsInvalidScheme(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.ServerWSURL = "http://localhost:8080/ws"

	tunnel := New(cfg, nil)

	if _, err := tunnel.buildWSURL(); err == nil {
		t.Fatal("expected invalid scheme error")
	}
}

func TestBuildDialHeadersAddsAuthToken(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.AuthHeader = "X-Proxy-Token"
	cfg.AuthToken = "secret-token"

	tunnel := New(cfg, nil)
	header := tunnel.buildDialHeaders()

	if got := header.Get("X-Proxy-Token"); got != "secret-token" {
		t.Fatalf("unexpected auth token header: %q", got)
	}
}

func TestBuildDialHeadersUsesAuthorizationBearer(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.AuthHeader = "Authorization"
	cfg.AuthToken = "secret-token"

	tunnel := New(cfg, nil)
	header := tunnel.buildDialHeaders()

	if got := header.Get("Authorization"); got != "Bearer secret-token" {
		t.Fatalf("unexpected authorization header: %q", got)
	}
}

func TestBuildDialHeadersPreservesCustomHeaders(t *testing.T) {
	cfg := config.DefaultClient()
	cfg.Headers = map[string]string{
		"X-Test": "ok",
	}

	tunnel := New(cfg, nil)
	header := tunnel.buildDialHeaders()

	if got := header.Get("X-Test"); got != "ok" {
		t.Fatalf("unexpected custom header value: %q", got)
	}
}

func TestFormatWebSocketDialErrorUnauthorized(t *testing.T) {
	err := formatWebSocketDialError(
		errors.New("websocket: bad handshake"),
		&http.Response{StatusCode: http.StatusUnauthorized},
	)
	if err == nil {
		t.Fatal("expected formatted error")
	}
	text := err.Error()
	if !strings.Contains(text, "authentication failed") || !strings.Contains(text, "X-ROAD-Token") {
		t.Fatalf("unexpected error text: %s", text)
	}
}

func TestShouldRetryWebSocketDialRejectsAuthFailures(t *testing.T) {
	if shouldRetryWebSocketDial(&http.Response{StatusCode: http.StatusUnauthorized}) {
		t.Fatal("401 should not be retried")
	}
	if shouldRetryWebSocketDial(&http.Response{StatusCode: http.StatusForbidden}) {
		t.Fatal("403 should not be retried")
	}
	if !shouldRetryWebSocketDial(&http.Response{StatusCode: http.StatusBadGateway}) {
		t.Fatal("transient gateway errors should be retried")
	}
}

func TestMinDuration(t *testing.T) {
	a := minDuration(100, 200)
	if a != 100 {
		t.Fatalf("expected 100, got %d", a)
	}
	b := minDuration(300, 200)
	if b != 200 {
		t.Fatalf("expected 200, got %d", b)
	}
}
