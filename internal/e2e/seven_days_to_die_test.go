package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"road-proxy-v3/internal/client"
	"road-proxy-v3/internal/config"
	"road-proxy-v3/internal/engine"
	"road-proxy-v3/internal/plugin"
)

func TestSevenDaysToDieTCPAndUDPTargets(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	root := filepath.Join("..", "..")
	schema, err := plugin.LoadSchemaFile(filepath.Join(root, "plugins", "7-days-to-die", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	clientCfg, err := config.LoadClient(filepath.Join(root, schema.Menu.ClientConfig))
	if err != nil {
		t.Fatal(err)
	}
	serverCfg, err := config.Load(filepath.Join(root, schema.Menu.ServerConfig))
	if err != nil {
		t.Fatal(err)
	}
	if schema.Target.Network != "tcp" || clientCfg.ListenNetwork != "tcp" || len(clientCfg.UDPListeners) != 4 {
		t.Fatal("7 Days to Die requires the TCP query listener and four UDP listeners")
	}

	tcpAddrs := mustUniqueTCPAddrs(t, 3)
	udpAddrs := mustUniqueUDPAddrs(t, len(schema.Targets)*2)
	schema.Target.Address = tcpAddrs[0]
	targetErrCh := make(chan error, 1)
	go func() { targetErrCh <- runEchoTarget(ctx, schema.Target.Address) }()
	waitPort(t, schema.Target.Address, 5*time.Second)

	udpErrChs := make([]chan error, len(schema.Targets))
	for i := range schema.Targets {
		target := &schema.Targets[i]
		target.Address = udpAddrs[i*2]
		listenAddr := udpAddrs[i*2+1]
		if i == 0 {
			// TCP query and UDP server-list must coexist on the same local port.
			listenAddr = tcpAddrs[2]
		}
		found := false
		for j := range clientCfg.UDPListeners {
			if clientCfg.UDPListeners[j].Target == target.ID {
				clientCfg.UDPListeners[j].ListenAddr = listenAddr
				found = true
			}
		}
		if !found {
			t.Fatalf("missing client route for target %q", target.ID)
		}
		addr, prefix := target.Address, target.ID+":"
		ch := make(chan error, 1)
		udpErrChs[i] = ch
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
	serverCfg.HTTP.ListenAddr = tcpAddrs[1]
	server := engine.New(serverCfg, log.New(io.Discard, "", 0))
	serverErrCh := make(chan error, 1)
	go func() { serverErrCh <- server.Start(ctx) }()
	waitPort(t, tcpAddrs[1], 5*time.Second)

	clientCfg.ListenAddr = tcpAddrs[2]
	clientCfg.ServerWSURL = fmt.Sprintf("ws://%s/ws", tcpAddrs[1])
	tunnel := client.New(clientCfg, log.New(io.Discard, "", 0))
	clientErrCh := make(chan error, 1)
	go func() { clientErrCh <- tunnel.Start(ctx) }()
	waitPort(t, clientCfg.ListenAddr, 5*time.Second)

	if got := roundTrip(t, clientCfg.ListenAddr, "tcp-query", 5*time.Second); got != "tcp-query" {
		t.Fatalf("TCP query mismatch: %q", got)
	}
	for _, listener := range clientCfg.UDPListeners {
		t.Run(listener.Target, func(t *testing.T) {
			for player := 1; player <= 2; player++ {
				payload := fmt.Sprintf("player-%d", player)
				if got := roundTripUDP(t, listener.ListenAddr, payload, 5*time.Second); got != listener.Target+":"+payload {
					t.Fatalf("UDP route mismatch: %q", got)
				}
			}
		})
	}
	cancel()
	waitNoError(t, clientErrCh, 5*time.Second, "mixed TCP/UDP client")
	waitNoError(t, serverErrCh, 5*time.Second, "server")
	waitNoError(t, targetErrCh, 5*time.Second, "TCP target")
	for i, ch := range udpErrChs {
		waitNoError(t, ch, 5*time.Second, schema.Targets[i].ID)
	}
}
