package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigPathsFollowConfigFile(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "server.json")
	if err := os.WriteFile(filename, []byte(`{"listen":"127.0.0.1:8765","dataDir":"state","tizhuangKeyFile":"secrets/key.txt"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load([]string{"--config", filename})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != filepath.Join(dir, "state") || cfg.TizhuangKey != filepath.Join(dir, "secrets", "key.txt") {
		t.Fatalf("配置文件中的相对路径未固定到其目录: %+v", cfg)
	}
}

func TestRemoteHTTPRequiresTLS(t *testing.T) {
	for _, address := range []string{"0.0.0.0:8765", "192.168.1.2:8765", "[::]:8765"} {
		cfg := Defaults()
		cfg.Listen = address
		if cfg.Validate() == nil {
			t.Fatalf("意外允许远程明文监听: %s", address)
		}
	}
	for _, address := range []string{"127.0.0.1:8765", "localhost:8765", "[::1]:8765"} {
		cfg := Defaults()
		cfg.Listen = address
		if err := cfg.Validate(); err != nil {
			t.Fatalf("回环监听被拒绝: %v", err)
		}
	}
}
