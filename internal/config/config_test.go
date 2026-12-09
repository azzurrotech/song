package config

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadCreatesDefaultConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("expected config file to be created: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config file perms = %o, want 0600", perm)
	}
	keyBytes, err := hex.DecodeString(cfg.APIKey)
	if err != nil || len(keyBytes) < 32 {
		t.Fatalf("auto-generated api key is not 256-bit hex: %q", cfg.APIKey)
	}
}

func TestLoadRoundTrip(t *testing.T) {
	p := writeFile(t, t.TempDir(), "config.json", validJSON())
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":9090" || cfg.Root != "./data" || cfg.APIKey != testKey {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.MaxUploadBytes != 12345 || cfg.RateLimit.RPS != 5 || cfg.RateLimit.Burst != 7 {
		t.Fatalf("unexpected numeric fields: %+v", cfg)
	}
	if len(cfg.CORSOrigins) != 1 || cfg.CORSOrigins[0] != "https://app.example.com" {
		t.Fatalf("unexpected cors origins: %+v", cfg.CORSOrigins)
	}
}

func validJSON() string {
	return `{
  "listen": ":9090",
  "root": "./data",
  "api_key": "` + testKey + `",
  "cors_origins": ["https://app.example.com"],
  "max_upload_bytes": 12345,
  "rate_limit": {"rps": 5, "burst": 7},
  "methods_allowed": ["GET", "PUT"]
}`
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	body := strings.Replace(validJSON(), `"listen": ":9090",`, `"listen": ":9090",
  "bogus_field": true,`, 1)
	p := writeFile(t, t.TempDir(), "config.json", body)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for unknown field, got nil")
	}
}

func TestValidateErrors(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{"bad listen", strings.Replace(validJSON(), `":9090"`, `"8080"`, 1)},
		{"empty root", strings.Replace(validJSON(), `"./data"`, `""`, 1)},
		{"weak key", strings.Replace(validJSON(), testKey, "shortkey", 1)},
		{"zero upload limit", strings.Replace(validJSON(), "12345", "0", 1)},
		{"zero rps", strings.Replace(validJSON(), `"rps": 5`, `"rps": 0`, 1)},
		{"zero burst", strings.Replace(validJSON(), `"burst": 7`, `"burst": 0`, 1)},
		{"missing GET", strings.Replace(validJSON(), `["GET", "PUT"]`, `["PUT"]`, 1)},
		{"bogus method", strings.Replace(validJSON(), `["GET", "PUT"]`, `["GET", "PATCH"]`, 1)},
		{"empty methods", strings.Replace(validJSON(), `["GET", "PUT"]`, `[]`, 1)},
		{"whitespace cors origin", strings.Replace(validJSON(), `"https://app.example.com"`, `"bad origin"`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeFile(t, t.TempDir(), "config.json", tc.json)
			if _, err := Load(p); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}

func TestGenerateKey(t *testing.T) {
	a, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 64 || a == b {
		t.Fatalf("keys should be 64 hex chars and unique, got %q and %q", a, b)
	}
	if _, err := hex.DecodeString(a); err != nil {
		t.Fatalf("key is not hex: %v", err)
	}
}
