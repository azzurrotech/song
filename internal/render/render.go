// Package render executes stored Go templates and exposes the
// {{component "name" .}} tag, which makes any component template reusable
// from any stored HTML file.
package render

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/template"

	"github.com/azzurrotech/song/internal/store"
)

// MaxComponentDepth bounds component nesting to protect against cyclic templates.
const MaxComponentDepth = 16

// Renderer renders stored templates with the component tag available.
type Renderer struct {
	store *store.Store
}

// New returns a Renderer backed by st.
func New(st *store.Store) *Renderer { return &Renderer{store: st} }

// Funcs returns the template function map for top-level documents.
func (r *Renderer) Funcs() template.FuncMap { return r.funcsAt(0) }

func (r *Renderer) funcsAt(depth int) template.FuncMap {
	return template.FuncMap{
		"component": func(name string, data ...any) (string, error) {
			if depth >= MaxComponentDepth {
				return "", fmt.Errorf("component %q: nesting too deep (cycle?)", name)
			}
			d := any(nil)
			if len(data) > 0 {
				d = data[0]
			}
			return r.renderComponent(name, d, depth+1)
		},
	}
}

func (r *Renderer) renderComponent(name string, data any, depth int) (string, error) {
	if !store.ComponentNameValid(name) {
		return "", fmt.Errorf("component %q: invalid name", name)
	}
	full, err := r.store.Resolve(store.ComponentsDir + "/" + name + ".html")
	if err != nil {
		return "", fmt.Errorf("component %q: %v", name, err)
	}
	b, err := os.ReadFile(full)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("component %q: not found", name)
	}
	if err != nil {
		return "", fmt.Errorf("component %q: %v", name, err)
	}
	t, err := template.New(filepath.Base(full)).Funcs(r.funcsAt(depth)).Parse(string(b))
	if err != nil {
		return "", fmt.Errorf("component %q: parse: %v", name, err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("component %q: execute: %v", name, err)
	}
	return buf.String(), nil
}

// RenderFile parses and executes a stored .html resource as a Go template.
func (r *Renderer) RenderFile(rel string, w io.Writer, data any) error {
	b, err := r.store.ReadFile(rel)
	if err != nil {
		return err
	}
	t, err := template.New(filepath.Base(rel)).Funcs(r.Funcs()).Parse(string(b))
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	if err := t.Execute(w, data); err != nil {
		return fmt.Errorf("execute: %w", err)
	}
	return nil
}
