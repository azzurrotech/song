package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestStore(t *testing.T, maxBytes int64) *Store {
	t.Helper()
	s, err := New(filepath.Join(t.TempDir(), "data"), maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUpsertReadRoundTrip(t *testing.T) {
	s := newTestStore(t, 1<<20)
	if err := s.Upsert("pages/hello.html", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	b, err := s.ReadFile("pages/hello.html")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hello" {
		t.Fatalf("content = %q, want hello", b)
	}
	// replace
	if err := s.Upsert("pages/hello.html", []byte("replaced")); err != nil {
		t.Fatal(err)
	}
	b, _ = s.ReadFile("pages/hello.html")
	if string(b) != "replaced" {
		t.Fatalf("content = %q, want replaced", b)
	}
}

func TestResolveRejectsTraversal(t *testing.T) {
	s := newTestStore(t, 1<<20)
	for _, bad := range []string{"../x", "a/../../x", "..", ".", "", "a//b", "a\\..\\b", "a/./b"} {
		if _, err := s.Resolve(bad); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Resolve(%q) error = %v, want ErrInvalidPath", bad, err)
		}
	}
	full, err := s.Resolve("pages/hello.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(full, s.Root()+string(os.PathSeparator)) {
		t.Fatalf("resolved path %q escapes root", full)
	}
}

func TestUpsertRejectsBadPath(t *testing.T) {
	s := newTestStore(t, 1<<20)
	for _, bad := range []string{"../evil.txt", "a/../../b.txt"} {
		if err := s.Upsert(bad, []byte("x")); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Upsert(%q) error = %v, want ErrInvalidPath", bad, err)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Root(), "..", "evil.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file was written outside the root")
	}
}

func TestUpsertTooLarge(t *testing.T) {
	s := newTestStore(t, 10)
	if err := s.Upsert("big.bin", make([]byte, 11)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("error = %v, want ErrTooLarge", err)
	}
}

func TestDeleteAndPruneDirs(t *testing.T) {
	s := newTestStore(t, 1<<20)
	if err := s.Upsert("a/b/c.txt", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("a/b/c.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Root(), "a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory a not pruned: %v", err)
	}
	if err := s.Delete("a/b/c.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second delete error = %v, want ErrNotExist", err)
	}
}

func TestListResourcesSkipsComponents(t *testing.T) {
	s := newTestStore(t, 1<<20)
	_ = s.Upsert("static/app.js", []byte("js"))
	_ = s.Upsert(ComponentsDir+"/card.html", []byte("tpl"))
	res, err := s.ListResources()
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Path != "static/app.js" {
		t.Fatalf("unexpected resources: %+v", res)
	}
}

func TestListComponents(t *testing.T) {
	s := newTestStore(t, 1<<20)
	_ = s.Upsert(ComponentsDir+"/card.html", []byte("a"))
	_ = os.MkdirAll(filepath.Join(s.Root(), ComponentsDir), 0o755)
	_ = os.WriteFile(filepath.Join(s.Root(), ComponentsDir, "bad name.html"), []byte("b"), 0o644)
	_ = os.WriteFile(filepath.Join(s.Root(), ComponentsDir, "notes.txt"), []byte("c"), 0o644)
	comps, err := s.ListComponents()
	if err != nil {
		t.Fatal(err)
	}
	if len(comps) != 1 || comps[0].Name != "card" {
		t.Fatalf("unexpected components: %+v", comps)
	}
}

func TestComponentNameValid(t *testing.T) {
	for _, good := range []string{"card", "a-b_c.d2"} {
		if !ComponentNameValid(good) {
			t.Errorf("%q should be valid", good)
		}
	}
	for _, bad := range []string{"", "-lead", "../x", "a b", "a/b"} {
		if ComponentNameValid(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}
