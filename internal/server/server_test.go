package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/azzurrotech/song/internal/config"
)

const testKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newTestServer(t *testing.T, mutate func(*config.Config)) *httptest.Server {
	t.Helper()
	cfg := &config.Config{
		Listen:         ":0",
		Root:           filepath.Join(t.TempDir(), "data"),
		APIKey:         testKey,
		CORSOrigins:    []string{"https://app.example.com"},
		MaxUploadBytes: 1 << 20,
		RateLimit:      config.RateLimit{RPS: 1000, Burst: 100},
		MethodsAllowed: []string{"GET", "HEAD", "PUT", "DELETE"},
	}
	if mutate != nil {
		mutate(cfg)
	}
	s, err := New(cfg, []byte("openapi: 3.0.3\ninfo:\n  title: song test\n"))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		ts.Close()
		s.Shutdown(context.Background())
	})
	return ts
}

func do(t *testing.T, method, url string, body []byte, key string) (*http.Response, []byte) {
	t.Helper()
	var reqBody io.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("X-Song-Key", key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

func TestUpsertThenServeHTML(t *testing.T) {
	ts := newTestServer(t, nil)

	if res, _ := do(t, "PUT", ts.URL+"/api/components/greeting", []byte(`<b>hi {{.Name}}</b>`), testKey); res.StatusCode != http.StatusCreated {
		t.Fatalf("component PUT status = %d", res.StatusCode)
	}
	if res, _ := do(t, "PUT", ts.URL+"/api/resources/pages/hello.html", []byte(`{{component "greeting" .}}`), testKey); res.StatusCode != http.StatusCreated {
		t.Fatalf("resource PUT status = %d", res.StatusCode)
	}

	res, b := do(t, "GET", ts.URL+"/pages/hello.html", nil, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET status = %d", res.StatusCode)
	}
	if !strings.Contains(string(b), `<b>hi`) {
		t.Fatalf("rendered body missing component output: %q", b)
	}
}

func TestUpsertRequiresAuth(t *testing.T) {
	ts := newTestServer(t, nil)
	for _, key := range []string{"", "wrongkey"} {
		res, _ := do(t, "PUT", ts.URL+"/api/resources/x.txt", []byte("x"), key)
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("key=%q status = %d, want 401", key, res.StatusCode)
		}
	}
}

func TestDeleteResource(t *testing.T) {
	ts := newTestServer(t, nil)
	if res, _ := do(t, "PUT", ts.URL+"/api/resources/gone.txt", []byte("x"), testKey); res.StatusCode != http.StatusCreated {
		t.Fatal(res.StatusCode)
	}
	res, _ := do(t, "DELETE", ts.URL+"/api/resources/gone.txt", nil, testKey)
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204", res.StatusCode)
	}
	res, _ = do(t, "GET", ts.URL+"/gone.txt", nil, "")
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET after delete status = %d, want 404", res.StatusCode)
	}
}

func TestTraversalRejected(t *testing.T) {
	ts := newTestServer(t, nil)
	res, _ := do(t, "PUT", ts.URL+"/api/resources/%2e%2e/evil.txt", []byte("x"), testKey)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal PUT status = %d, want 400", res.StatusCode)
	}
}

func TestUploadTooLarge(t *testing.T) {
	ts := newTestServer(t, func(c *config.Config) { c.MaxUploadBytes = 16 })
	res, _ := do(t, "PUT", ts.URL+"/api/resources/big.bin", bytes.Repeat([]byte("a"), 20), testKey)
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized PUT status = %d, want 413", res.StatusCode)
	}
}

func TestOpenAPIAndDocs(t *testing.T) {
	ts := newTestServer(t, nil)
	res, b := do(t, "GET", ts.URL+"/openapi.yaml", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "openapi:") {
		t.Fatalf("openapi status/body = %d / %q", res.StatusCode, b)
	}
	res, b = do(t, "GET", ts.URL+"/docs", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "Endpoints") {
		t.Fatalf("docs status/body = %d / %q", res.StatusCode, b)
	}
}

func TestIndexServed(t *testing.T) {
	ts := newTestServer(t, nil)
	res, b := do(t, "GET", ts.URL+"/", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "song") {
		t.Fatalf("index status/body = %d / %q", res.StatusCode, b)
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts := newTestServer(t, nil)
	res, _ := do(t, "GET", ts.URL+"/healthz", nil, "")
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("nosniff = %q", got)
	}
	if got := res.Header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
		t.Fatalf("CSP = %q", got)
	}
	if got := res.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("XFO = %q", got)
	}
}

func TestCORS(t *testing.T) {
	ts := newTestServer(t, nil)
	req, _ := http.NewRequest("GET", ts.URL+"/healthz", nil)
	req.Header.Set("Origin", "https://app.example.com")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("ACAO = %q, want echo of allowed origin", got)
	}

	req, _ = http.NewRequest("GET", ts.URL+"/healthz", nil)
	req.Header.Set("Origin", "https://evil.example")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("ACAO = %q for disallowed origin, want empty", got)
	}
}

func TestRateLimit(t *testing.T) {
	ts := newTestServer(t, func(c *config.Config) { c.RateLimit = config.RateLimit{RPS: 1, Burst: 1} })
	res, _ := do(t, "GET", ts.URL+"/healthz", nil, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("first request status = %d", res.StatusCode)
	}
	res, _ = do(t, "GET", ts.URL+"/healthz", nil, "")
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want 429", res.StatusCode)
	}
}

func TestMethodFilter(t *testing.T) {
	ts := newTestServer(t, nil)
	res, _ := do(t, "POST", ts.URL+"/", []byte("{}"), "")
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", res.StatusCode)
	}
}

func TestComponentAPI(t *testing.T) {
	ts := newTestServer(t, nil)
	if res, _ := do(t, "PUT", ts.URL+"/api/components/card", []byte(`<div>card</div>`), testKey); res.StatusCode != http.StatusCreated {
		t.Fatal(res.StatusCode)
	}
	res, b := do(t, "GET", ts.URL+"/api/components", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"name":"card"`) {
		t.Fatalf("list = %d / %q", res.StatusCode, b)
	}
	res, b = do(t, "GET", ts.URL+"/api/components/card", nil, "")
	if res.StatusCode != http.StatusOK || string(b) != `<div>card</div>` {
		t.Fatalf("get component = %d / %q", res.StatusCode, b)
	}
	res, _ = do(t, "DELETE", ts.URL+"/api/components/card", nil, testKey)
	if res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}
	res, _ = do(t, "GET", ts.URL+"/api/components/card", nil, "")
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", res.StatusCode)
	}
}

func TestInvalidComponentNameRejected(t *testing.T) {
	ts := newTestServer(t, nil)
	res, _ := do(t, "PUT", ts.URL+"/api/components/not%20valid", []byte("x"), testKey)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.StatusCode)
	}
}
