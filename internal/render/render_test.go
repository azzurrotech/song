package render

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/azzurrotech/song/internal/store"
)

func newTestRenderer(t *testing.T) (*Renderer, *store.Store) {
	t.Helper()
	s, err := store.New(filepath.Join(t.TempDir(), "data"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return New(s), s
}

func TestComponentInResource(t *testing.T) {
	r, s := newTestRenderer(t)
	if err := s.Upsert("components/card.html", []byte(`<div class="card"><h2>{{.Title}}</h2><p>{{.Body}}</p></div>`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Upsert("index.html", []byte(`{{component "card" .}}`)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	err := r.RenderFile("index.html", &buf, map[string]any{"Title": "Hi", "Body": "Hello world"})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`<div class="card">`, `<h2>Hi</h2>`, `Hello world`} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q missing %q", out, want)
		}
	}
}

func TestNestedComponents(t *testing.T) {
	r, s := newTestRenderer(t)
	_ = s.Upsert("components/leaf.html", []byte(`[{{.Word}}]`))
	_ = s.Upsert("components/mid.html", []byte(`<i>{{component "leaf" .}}</i>`))
	_ = s.Upsert("top.html", []byte(`{{component "mid" .}}`))
	var buf bytes.Buffer
	if err := r.RenderFile("top.html", &buf, map[string]any{"Word": "x"}); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != `<i>[x]</i>` {
		t.Fatalf("nested render = %q", got)
	}
}

func TestComponentCycleDetected(t *testing.T) {
	r, s := newTestRenderer(t)
	_ = s.Upsert("components/a.html", []byte(`A{{component "b" .}}`))
	_ = s.Upsert("components/b.html", []byte(`B{{component "a" .}}`))
	var buf bytes.Buffer
	err := r.RenderFile("components/a.html", &buf, nil)
	if err == nil || !strings.Contains(err.Error(), "too deep") {
		t.Fatalf("expected cycle/depth error, got %v", err)
	}
}

func TestInvalidComponentName(t *testing.T) {
	r, s := newTestRenderer(t)
	if err := s.Upsert("index.html", []byte(`{{component "../evil"}}`)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := r.RenderFile("index.html", &buf, nil); err == nil || !strings.Contains(err.Error(), "invalid name") {
		t.Fatalf("expected invalid name error, got %v", err)
	}
}

func TestMissingComponent(t *testing.T) {
	r, s := newTestRenderer(t)
	if err := s.Upsert("index.html", []byte(`{{component "nope" .}}`)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := r.RenderFile("index.html", &buf, nil); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
}
