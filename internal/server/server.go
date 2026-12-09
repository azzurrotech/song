package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/azzurrotech/song/internal/config"
	"github.com/azzurrotech/song/internal/render"
	"github.com/azzurrotech/song/internal/store"
)

// Version is the semantic version of song.
const Version = "0.1.0"

const (
	apiKeyHeader = "X-Song-Key"
	cspDirective = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
)

// Server is the song application server.
type Server struct {
	cfg      *config.Config
	store    *store.Store
	renderer *render.Renderer
	limiter  *rateLimiter
	cancel   context.CancelFunc
	spec     []byte

	indexTmpl *template.Template
	docsTmpl  *template.Template
}

// New builds a Server from a validated config. openapiSpec is the raw YAML
// document served at /openapi.yaml.
func New(cfg *config.Config, openapiSpec []byte) (*Server, error) {
	st, err := store.New(cfg.Root, cfg.MaxUploadBytes)
	if err != nil {
		return nil, fmt.Errorf("song: opening store: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())

	indexTmpl, err := template.ParseFS(assets, "templates/index.html")
	if err != nil {
		cancel()
		return nil, fmt.Errorf("song: parsing index template: %w", err)
	}
	docsTmpl, err := template.ParseFS(assets, "templates/docs.html")
	if err != nil {
		cancel()
		return nil, fmt.Errorf("song: parsing docs template: %w", err)
	}

	return &Server{
		cfg:       cfg,
		store:     st,
		renderer:  render.New(st),
		limiter:   newRateLimiter(cfg.RateLimit.RPS, cfg.RateLimit.Burst, ctx),
		cancel:    cancel,
		spec:      openapiSpec,
		indexTmpl: indexTmpl,
		docsTmpl:  docsTmpl,
	}, nil
}

// Shutdown releases background resources held by the Server.
func (s *Server) Shutdown(_ context.Context) { s.cancel() }

// Handler returns the fully-middleware-wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Built-in pages and metadata. (The catch-all below also matches "/";
	// handleServeResource dispatches the root to the index page.)
	mux.HandleFunc("GET /docs", s.handleDocs)
	mux.HandleFunc("GET /openapi.yaml", s.handleOpenAPI)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /style.css", s.serveAsset("web/style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /app.js", s.serveAsset("web/app.js", "text/javascript; charset=utf-8"))

	// Resource API.
	mux.HandleFunc("GET /api/resources", s.handleListResources)
	mux.HandleFunc("PUT /api/resources/{path...}", s.auth(s.handleUpsertResource))
	mux.HandleFunc("DELETE /api/resources/{path...}", s.auth(s.handleDeleteResource))

	// Component API.
	mux.HandleFunc("GET /api/components", s.handleListComponents)
	mux.HandleFunc("GET /api/components/{name}", s.handleGetComponent)
	mux.HandleFunc("PUT /api/components/{name}", s.auth(s.handleUpsertComponent))
	mux.HandleFunc("DELETE /api/components/{name}", s.auth(s.handleDeleteComponent))

	// Stored resources (templates + static files), catch-all.
	mux.HandleFunc("GET /{path...}", s.handleServeResource)

	var h http.Handler = mux
	h = s.rateLimit(h)
	h = s.methodFilter(h)
	h = s.cors(h)
	h = s.securityHeaders(h)
	return h
}

// --- middleware -----------------------------------------------------------

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", cspDirective)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) methodFilter(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(s.cfg.MethodsAllowed)+1)
	for _, m := range s.cfg.MethodsAllowed {
		allowed[strings.ToUpper(m)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Method] {
			w.Header().Set("Allow", strings.Join(s.cfg.MethodsAllowed, ", "))
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(s.cfg.CORSOrigins)+1)
	for _, o := range s.cfg.CORSOrigins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (allowed["*"] || allowed[origin]) {
			h := w.Header()
			if allowed["*"] {
				h.Set("Access-Control-Allow-Origin", "*")
			} else {
				h.Set("Access-Control-Allow-Origin", origin)
			}
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, HEAD, PUT, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, "+apiKeyHeader)
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow(clientIP(r)) {
			writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get(apiKeyHeader)
		if subtle.ConstantTimeCompare([]byte(key), []byte(s.cfg.APIKey)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "missing or invalid "+apiKeyHeader+" header")
			return
		}
		next(w, r)
	}
}

// --- handlers -------------------------------------------------------------

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	resources, _ := s.store.ListResources()
	components, _ := s.store.ListComponents()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.indexTmpl.ExecuteTemplate(w, "index.html", map[string]any{
		"Version":    Version,
		"Resources":  resources,
		"Components": components,
	}); err != nil {
		// Headers already sent; nothing sensible left to do.
	}
}

func (s *Server) handleDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.docsTmpl.ExecuteTemplate(w, "docs.html", map[string]any{"Version": Version}); err != nil {
		// Headers already sent.
	}
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	io.WriteString(w, string(s.spec))
}

func (s *Server) serveAsset(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := assets.ReadFile(name)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Write(b)
	}
}

func (s *Server) handleServeResource(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	if rel == "" {
		s.handleIndex(w, r)
		return
	}
	if strings.HasSuffix(strings.ToLower(rel), ".html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := s.renderer.RenderFile(rel, w, map[string]any{"Version": Version}); err != nil {
			http.Error(w, "template error: "+err.Error(), http.StatusBadRequest)
		}
		return
	}
	b, err := s.store.ReadFile(rel)
	if errors.Is(err, os.ErrNotExist) {
		notFound(w)
		return
	}
	if errors.Is(err, store.ErrTooLarge) {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "resource exceeds max size")
		return
	}
	if err != nil {
		if strings.Contains(err.Error(), "directory") {
			notFound(w)
			return
		}
		internalError(w, err)
		return
	}
	st, statErr := s.store.Stat(rel)
	var modTime time.Time
	if statErr == nil {
		modTime = st.ModTime()
	}
	http.ServeContent(w, r, filepath.Base(rel), modTime, bytes.NewReader(b))
}

func (s *Server) handleListResources(w http.ResponseWriter, _ *http.Request) {
	res, err := s.store.ListResources()
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpsertResource(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	body, err := s.readBody(r)
	if err != nil {
		s.writeBodyError(w, err)
		return
	}
	existed := false
	if _, serr := s.store.Stat(rel); serr == nil {
		existed = true
	}
	if uerr := s.store.Upsert(rel, body); uerr != nil {
		s.writeUpsertError(w, uerr)
		return
	}
	code := http.StatusCreated
	if existed {
		code = http.StatusOK
	}
	writeJSON(w, code, map[string]any{"path": rel, "size": len(body)})
}

func (s *Server) handleDeleteResource(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	if err := s.store.Delete(rel); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			notFound(w)
			return
		}
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListComponents(w http.ResponseWriter, _ *http.Request) {
	comps, err := s.store.ListComponents()
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, comps)
}

func (s *Server) handleGetComponent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !store.ComponentNameValid(name) {
		writeJSONError(w, http.StatusBadRequest, "invalid component name")
		return
	}
	b, err := s.store.ReadFile(store.ComponentsDir + "/" + name + ".html")
	if errors.Is(err, os.ErrNotExist) {
		notFound(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, string(b))
}

func (s *Server) handleUpsertComponent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !store.ComponentNameValid(name) {
		writeJSONError(w, http.StatusBadRequest, "invalid component name")
		return
	}
	body, err := s.readBody(r)
	if err != nil {
		s.writeBodyError(w, err)
		return
	}
	rel := store.ComponentsDir + "/" + name + ".html"
	existed := false
	if _, serr := s.store.Stat(rel); serr == nil {
		existed = true
	}
	if uerr := s.store.Upsert(rel, body); uerr != nil {
		s.writeUpsertError(w, uerr)
		return
	}
	code := http.StatusCreated
	if existed {
		code = http.StatusOK
	}
	writeJSON(w, code, map[string]any{"name": name, "size": len(body)})
}

func (s *Server) handleDeleteComponent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !store.ComponentNameValid(name) {
		writeJSONError(w, http.StatusBadRequest, "invalid component name")
		return
	}
	if err := s.store.Delete(store.ComponentsDir + "/" + name + ".html"); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			notFound(w)
			return
		}
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- helpers ---------------------------------------------------------------

func (s *Server) readBody(r *http.Request) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, s.cfg.MaxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading body: %w", err)
	}
	if int64(len(b)) > s.cfg.MaxUploadBytes {
		return nil, store.ErrTooLarge
	}
	return b, nil
}

func (s *Server) writeUpsertError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidPath):
		writeJSONError(w, http.StatusBadRequest, "invalid path")
	case errors.Is(err, store.ErrTooLarge):
		writeJSONError(w, http.StatusRequestEntityTooLarge, "payload exceeds max_upload_bytes")
	default:
		internalError(w, err)
	}
}

func (s *Server) writeBodyError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrTooLarge) {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "payload exceeds max_upload_bytes")
		return
	}
	writeJSONError(w, http.StatusBadRequest, err.Error())
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func notFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	http.Error(w, "not found\n", http.StatusNotFound)
}

func internalError(w http.ResponseWriter, err error) {
	// Do not leak internal details to clients.
	http.Error(w, "internal server error\n", http.StatusInternalServerError)
	_ = err
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// --- per-client token-bucket rate limiter ----------------------------------

type bucket struct {
	tokens float64
	last   time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	rps     float64
	burst   int
	buckets map[string]*bucket
	ctx     context.Context
}

func newRateLimiter(rps float64, burst int, ctx context.Context) *rateLimiter {
	l := &rateLimiter{rps: rps, burst: burst, buckets: make(map[string]*bucket), ctx: ctx}
	go l.janitor()
	return l
}

func (l *rateLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: float64(l.burst), last: now}
		l.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.rps
	if b.tokens > float64(l.burst) {
		b.tokens = float64(l.burst)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *rateLimiter) janitor() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-ticker.C:
			l.mu.Lock()
			now := time.Now()
			for k, b := range l.buckets {
				if now.Sub(b.last) > 10*time.Minute {
					delete(l.buckets, k)
				}
			}
			l.mu.Unlock()
		}
	}
}
