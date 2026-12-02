package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"road-proxy-v3/internal/client"
	"road-proxy-v3/internal/config"
	"road-proxy-v3/internal/engine"
	"road-proxy-v3/internal/plugin"
)

func TestSOTFProfileThreeClientsAllUDPRoutes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	root := filepath.Join("..", "..")
	schema, err := plugin.LoadSchemaFile(filepath.Join(root, "plugins", "son-of-the-forest-udp", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	serverCfg, err := config.Load(filepath.Join(root, schema.Menu.ServerConfig))
	if err != nil {
		t.Fatal(err)
	}
	wantPorts := map[string]string{"game": "8766", "blob-sync": "9700", "query": "27016"}
	if schema.Target.Network != "udp" || len(schema.Targets) != len(wantPorts) || schema.Runtime.UDPPeerBroadcast {
		t.Fatal("SOTF must retain three isolated UDP routes with peer broadcast disabled")
	}
	targetAddrs := mustUniqueUDPAddrs(t, len(schema.Targets))
	targetErrChs := make([]chan error, len(schema.Targets))
	targetIDs := map[string]bool{}
	for i := range schema.Targets {
		target := &schema.Targets[i]
		_, port, err := net.SplitHostPort(target.Address)
		if err != nil || target.Network != "udp" || port != wantPorts[target.ID] || targetIDs[target.ID] {
			t.Fatalf("unexpected SOTF target: %+v", target)
		}
		targetIDs[target.ID] = true
		target.Address = targetAddrs[i]
		if target.ID == "game" {
			schema.Target.Address = target.Address
		}
		addr, prefix := target.Address, target.ID+":"
		ch := make(chan error, 1)
		targetErrChs[i] = ch
		go func() { ch <- runUDPPrefixTarget(ctx, addr, prefix) }()
	}
	pluginRoot := t.TempDir()
	pluginDir := filepath.Join(pluginRoot, schema.Name)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	serverCfg.Plugins.Dir = pluginRoot
	serverCfg.TCP.ListenAddr = "127.0.0.1:0"
	serverCfg.HTTP.ListenAddr = mustFreeAddr(t)
	serverCfg.Control.Enabled = false
	server := engine.New(serverCfg, log.New(io.Discard, "", 0))
	serverErrCh := make(chan error, 1)
	go func() { serverErrCh <- server.Start(ctx) }()
	waitPort(t, serverCfg.HTTP.ListenAddr, 5*time.Second)

	const players = 3
	clientErrChs := make([]chan error, players)
	trafficErrCh := make(chan error, players)
	for player := 0; player < players; player++ {
		cfg, err := config.LoadClient(filepath.Join(root, schema.Menu.ClientConfig))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ListenNetwork != "udp" || len(cfg.UDPListeners) != len(wantPorts) {
			t.Fatal("SOTF client must retain UDP-only multi-port configuration")
		}
		listenAddrs := mustUniqueUDPAddrs(t, len(cfg.UDPListeners))
		for i := range cfg.UDPListeners {
			listener := &cfg.UDPListeners[i]
			_, port, err := net.SplitHostPort(listener.ListenAddr)
			if err != nil || port != wantPorts[listener.Target] {
				t.Fatalf("unexpected SOTF client route: %+v", listener)
			}
			listener.ListenAddr = listenAddrs[i]
		}
		cfg.ListenAddr = listenAddrs[0]
		cfg.ServerWSURL = fmt.Sprintf("ws://%s/ws", serverCfg.HTTP.ListenAddr)
		tunnel := client.New(cfg, log.New(io.Discard, "", 0))
		ch := make(chan error, 1)
		clientErrChs[player] = ch
		go func() { ch <- tunnel.Start(ctx) }()
		go func(player int, listeners []config.UDPListener) {
			trafficErrCh <- exchangeSOTFRouteTraffic(player, listeners)
		}(player, cfg.UDPListeners)
	}
	for player := 0; player < players; player++ {
		select {
		case err := <-trafficErrCh:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("SOTF three-client traffic timed out")
		}
	}
	cancel()
	for _, ch := range clientErrChs {
		waitNoError(t, ch, 5*time.Second, "SOTF UDP client")
	}
	waitNoError(t, serverErrCh, 5*time.Second, "SOTF ROAD server")
	for _, ch := range targetErrChs {
		waitNoError(t, ch, 5*time.Second, "SOTF UDP target")
	}
	t.Log("verified 3 simultaneous ROAD clients, all 3 SOTF UDP routes, and 144 binary payload round trips")
}

func exchangeSOTFRouteTraffic(player int, listeners []config.UDPListener) error {
	conns := make([]net.Conn, len(listeners))
	for i, listener := range listeners {
		conn, err := net.Dial("udp", listener.ListenAddr)
		if err != nil {
			return err
		}
		defer conn.Close()
		conns[i] = conn
	}
	for tick := 0; tick < 16; tick++ {
		for i, listener := range listeners {
			payload := fmt.Sprintf("\x00\xffplayer=%d/tick=%d/route=%s/", player, tick, listener.Target) + strings.Repeat("data", 128)
			got, err := roundTripUDPConnResult(conns[i], payload, 5*time.Second)
			if err != nil {
				return fmt.Errorf("player %d, route %s: %w", player, listener.Target, err)
			}
			if got != listener.Target+":"+payload {
				return fmt.Errorf("payload changed or crossed routes/players: player=%d route=%s tick=%d", player, listener.Target, tick)
			}
		}
	}
	return nil
}
