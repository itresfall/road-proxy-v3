package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"road-proxy-v3/internal/app"
	"road-proxy-v3/internal/config"
)

func TestPublicClientConfigPreservesSevenDaysMixedListeners(t *testing.T) {
	root := t.TempDir()
	layout := app.RuntimeLayout{Root: root, ConfigDir: filepath.Join(root, "configs")}
	if err := os.MkdirAll(layout.ConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	templateRel := "configs/client-7-days-to-die.json"
	sourcePath := filepath.Join("..", "..", templateRel)
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, templateRel), data, 0o600); err != nil {
		t.Fatal(err)
	}
	template, err := config.LoadClient(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	selected := menuPlugin{Name: "7-days-to-die", TargetNetwork: "tcp", ClientTemplate: templateRel}
	path, err := writePublicClientConfig(layout, selected, "wss://road.example.com/ws", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.LoadClient(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ListenNetwork != "tcp" || got.ListenAddr != template.ListenAddr || !reflect.DeepEqual(got.UDPListeners, template.UDPListeners) {
		t.Fatal("public client lost TCP or UDP listeners from the game template")
	}
	if got.ServerWSURL != "wss://road.example.com/ws" || got.AuthToken != "test-token" || got.PluginName != selected.Name {
		t.Fatal("public client did not apply connection settings")
	}
}

func TestPublicClientConfigRejectsBrokenTemplate(t *testing.T) {
	for _, content := range []string{"missing", `{"listen_network":"invalid"}`, `{"udp_listeners":[{"listen_addr":""}]}`} {
		t.Run(content, func(t *testing.T) {
			root := t.TempDir()
			layout := app.RuntimeLayout{Root: root, ConfigDir: filepath.Join(root, "configs")}
			templatePath := filepath.Join(root, "client-broken.json")
			if content != "missing" {
				if err := os.WriteFile(templatePath, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			selected := menuPlugin{Name: "7-days-to-die", TargetNetwork: "tcp", ClientTemplate: templatePath}
			if _, err := writePublicClientConfig(layout, selected, "wss://road.example.com/ws", "test-token"); err == nil {
				t.Fatal("broken template must fail instead of producing a TCP-only fallback")
			}
			if _, err := os.Stat(filepath.Join(layout.ConfigDir, ".generated", "client.public.menu.json")); !os.IsNotExist(err) {
				t.Fatal("broken template produced an output config")
			}
		})
	}
}
