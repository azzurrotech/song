// Package config defines the song JSON configuration format and loader.
//
// The config file is the single, documented way to configure song at runtime,
// including all security-relevant settings. If the file does not exist on
// first start it is auto-generated with secure defaults (see Load), so a
// fresh deployment always yields a working, validated configuration.
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// RateLimit configures the per-client token-bucket rate limiter.
type RateLimit struct {
	RPS   float64 `json:"rps"`   // sustained requests per second per client IP
	Burst int     `json:"burst"` // maximum burst size (bucket capacity)
}

// Config is the on-disk JSON configuration format for song.
type Config struct {
	Listen         string    `json:"listen"`           // address to listen on, e.g. ":8080"
	Root           string    `json:"root"`             // directory holding stored resources and components
	APIKey         string    `json:"api_key"`          // 256-bit hex secret required for mutating API calls (X-Song-Key header)
	CORSOrigins    []string  `json:"cors_origins"`     // allowed CORS origins; empty disables cross-origin access
	MaxUploadBytes int64     `json:"max_upload_bytes"` // maximum size of a single upserted resource
	RateLimit      RateLimit `json:"rate_limit"`       // per-client rate limiting
	MethodsAllowed []string  `json:"methods_allowed"`  // HTTP methods the server accepts (GET is mandatory)
}

// Default returns secure defaults. The API key is freshly generated on every call.
func Default() *Config {
	key, err := GenerateKey()
	if err != nil {
		panic(fmt.Sprintf("song: cannot generate API key: %v", err))
	}
	return &Config{
		Listen:         ":8080",
		Root:           "./data",
		APIKey:         key,
		CORSOrigins:    []string{},
		MaxUploadBytes: 10 << 20, // 10 MiB
		RateLimit:      RateLimit{RPS: 20, Burst: 40},
		MethodsAllowed: []string{"GET", "HEAD", "PUT", "DELETE"},
	}
}

// Load reads and validates the config at path. If the file does not exist,
// Default() is written there (mode 0600) and returned instead, so a first
// start always yields a working, documented configuration.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg := Default()
		if werr := cfg.Save(path); werr != nil {
			return nil, fmt.Errorf("song: writing default config: %w", werr)
		}
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("song: reading config: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	cfg := &Config{}
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("song: parsing config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("song: invalid config: %w", err)
	}
	return cfg, nil
}

// Save writes the config as JSON with mode 0600 (it contains a secret).
func (c *Config) Save(path string) error {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}

// GenerateKey returns a fresh 256-bit random API key as lowercase hex.
func GenerateKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

var allowedMethods = map[string]bool{
	"GET": true, "HEAD": true, "PUT": true, "DELETE": true,
}

func (c *Config) validate() error {
	if _, port, err := net.SplitHostPort(c.Listen); err != nil || port == "" {
		return errors.New(`listen: must be a host:port address such as ":8080"`)
	}
	if c.Root == "" {
		return errors.New("root: must not be empty")
	}
	if keyBytes, err := hex.DecodeString(c.APIKey); err != nil || len(keyBytes) < 32 {
		return errors.New("api_key: must be at least 64 lowercase hex characters (256 bits)")
	}
	if c.MaxUploadBytes <= 0 {
		return errors.New("max_upload_bytes: must be positive")
	}
	if c.RateLimit.RPS <= 0 {
		return errors.New("rate_limit.rps: must be positive")
	}
	if c.RateLimit.Burst < 1 {
		return errors.New("rate_limit.burst: must be at least 1")
	}
	if len(c.MethodsAllowed) == 0 {
		return errors.New("methods_allowed: must not be empty")
	}
	hasGet := false
	for _, m := range c.MethodsAllowed {
		m = strings.ToUpper(m)
		if !allowedMethods[m] {
			return fmt.Errorf("methods_allowed: %q is not one of GET, HEAD, PUT, DELETE", m)
		}
		if m == "GET" {
			hasGet = true
		}
	}
	if !hasGet {
		return errors.New(`methods_allowed: must include "GET"`)
	}
	for _, o := range c.CORSOrigins {
		if o == "" || strings.ContainsAny(o, " \t\r\n") {
			return errors.New("cors_origins: entries must be non-empty origins without whitespace")
		}
	}
	return nil
}
