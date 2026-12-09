// Package store persists song resources and components on the local file
// system. Every path is validated so stored content can never escape the
// configured root directory.
package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ErrInvalidPath indicates a path that is malformed or escapes the store root.
var ErrInvalidPath = errors.New("invalid path")

// ErrTooLarge indicates a resource larger than the configured maximum.
var ErrTooLarge = errors.New("resource exceeds max size")

var componentNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ComponentsDir is the sub-directory inside the store root holding component templates.
const ComponentsDir = "components"

// Resource describes a stored file (path relative to the store root).
type Resource struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// Component describes a reusable template component.
type Component struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// Store is a file-backed store rooted at an absolute directory.
type Store struct {
	root     string
	maxBytes int64
}

// New opens (creating if necessary) the store rooted at root.
func New(root string, maxBytes int64) (*Store, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: abs, maxBytes: maxBytes}, nil
}

// Root returns the absolute root directory of the store.
func (s *Store) Root() string { return s.root }

// ComponentNameValid reports whether name may be used as a component tag.
func ComponentNameValid(name string) bool {
	return componentNameRe.MatchString(name)
}

// Resolve maps a relative resource path to an absolute path that is
// guaranteed to lie inside the store root. It rejects empty paths,
// backslashes, and any "."/".." segment.
func (s *Store) Resolve(rel string) (string, error) {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
	if rel == "" || strings.ContainsRune(rel, '\\') {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", ErrInvalidPath
		}
	}
	full := filepath.Join(s.root, filepath.FromSlash(filepath.Clean("/"+rel)))
	if full == s.root || !strings.HasPrefix(full, s.root+string(os.PathSeparator)) {
		return "", ErrInvalidPath
	}
	return full, nil
}

// Stat returns file info for a stored resource.
func (s *Store) Stat(rel string) (fs.FileInfo, error) {
	full, err := s.Resolve(rel)
	if err != nil {
		return nil, err
	}
	return os.Stat(full)
}

// ReadFile returns the content of a stored resource.
func (s *Store) ReadFile(rel string) ([]byte, error) {
	st, err := s.Stat(rel)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("is a directory")
	}
	if st.Size() > s.maxBytes {
		return nil, ErrTooLarge
	}
	full, _ := s.Resolve(rel)
	return os.ReadFile(full)
}

// Upsert creates or replaces the resource at rel.
func (s *Store) Upsert(rel string, data []byte) error {
	if int64(len(data)) > s.maxBytes {
		return ErrTooLarge
	}
	full, err := s.Resolve(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o644)
}

// Delete removes the resource at rel and prunes directories left empty.
func (s *Store) Delete(rel string) error {
	full, err := s.Resolve(rel)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil {
		return err
	}
	dir := filepath.Dir(full)
	for dir != s.root && strings.HasPrefix(dir, s.root+string(os.PathSeparator)) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			break
		}
		if err := os.Remove(dir); err != nil {
			break
		}
		dir = filepath.Dir(dir)
	}
	return nil
}

// ListResources lists every stored file except those under the components dir.
func (s *Store) ListResources() ([]Resource, error) {
	var out []Resource
	err := filepath.WalkDir(s.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel, err := filepath.Rel(s.root, path); err == nil && rel == ComponentsDir {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, Resource{
			Path:    filepath.ToSlash(rel),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// ListComponents lists component templates stored under the components dir.
func (s *Store) ListComponents() ([]Component, error) {
	dir := filepath.Join(s.root, ComponentsDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Component{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Component
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".html")
		if !ComponentNameValid(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Component{Name: name, Size: info.Size(), ModTime: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
