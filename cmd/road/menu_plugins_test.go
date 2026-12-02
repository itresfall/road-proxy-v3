package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"road-proxy-v3/internal/app"
	"road-proxy-v3/internal/config"
)

func TestMenuPluginsDescribeMixedTargetNetworks(t *testing.T) {
	plugins, err := loadMenuPlugins(filepath.Join("..", "..", "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"7-days-to-die":         "tcp+udp",
		"son-of-the-forest-udp": "udp",
	}
	for _, item := range plugins {
		if label, ok := want[item.Name]; ok {
			if item.NetworkLabel != label {
				t.Errorf("%s network label = %q, want %q", item.Name, item.NetworkLabel, label)
			}
			delete(want, item.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("games missing from menu: %v", want)
	}
}

func TestMenuClientProfilePreservesSevenDaysListeners(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	layout := app.RuntimeLayout{Root: root, ConfigDir: filepath.Join(root, "configs"), PluginDir: filepath.Join(root, "plugins")}
	template, err := config.LoadClient(filepath.Join(layout.ConfigDir, "client-7-days-to-die.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultClient()
	cfg.ServerWSURL = "wss://road.example.com/ws"
	cfg.AuthToken = "test-token"
	profile := serverPluginProfile{Name: "7-days-to-die", TargetNetwork: "tcp"}
	if err := applyLocalClientTemplateForProfile(layout, profile, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != template.ListenAddr || cfg.ListenNetwork != "tcp" || !reflect.DeepEqual(cfg.UDPListeners, template.UDPListeners) {
		t.Fatal("ordinary client menu did not apply the complete TCP/UDP game template")
	}
	if cfg.ServerWSURL != "wss://road.example.com/ws" || cfg.AuthToken != "test-token" {
		t.Fatal("ordinary client menu lost connection settings")
	}
}
