package gonotes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestRebuildSymlinksCreatesBacklinks(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	linkDir := filepath.Join(baseDir, "notes", "by", "link")

	writeTestNote(t, idDir, "20260101-1-target.md", "---\ntitle: Target\ntags: a\n---\nSelf [[20260101-1]]")
	writeTestNote(t, idDir, "20260101-2-twice.md", "[[20260101-1]] and [[20260101-1-old-title]]")
	writeTestNote(t, idDir, "20260101-3-slug.md", "[[20260101-1-target]] [[20260101-2]]")
	writeTestNote(t, idDir, "20260101-4-other.md", "[[20260101-99]] [[20260101-1-docs]] [[20260101-1-docs/a.pdf]]")
	writeTestNote(t, idDir, "20260101-10-search.md",
		"---\ntitle: Search\nsearch: -T a\n---\n[[20260101-3]]\n"+searchBlockBegin+"\n- [[20260101-1]] Target\n"+searchBlockEnd+"\n")
	writeTestNote(t, filepath.Join(baseDir, "files", "20260101-1-docs"), "a.pdf", "")

	rebuild := func() map[string][]string {
		t.Helper()
		if err := RebuildSymlinks(baseDir); err != nil {
			t.Fatalf("RebuildSymlinks() err = %v", err)
		}
		paths, err := filepath.Glob(filepath.Join(linkDir, "*", "*"))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]string{}
		for _, path := range paths {
			target, err := os.Readlink(path)
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Base(path)
			if want := filepath.Join("..", "..", "id", name); target != want {
				t.Errorf("symlink %s -> %q, want %q", path, target, want)
			}
			if _, err := os.Stat(path); err != nil {
				t.Errorf("symlink does not resolve: %v", err)
			}
			dir := filepath.Base(filepath.Dir(path))
			got[dir] = append(got[dir], name)
		}
		return got
	}

	want := map[string][]string{
		"20260101-1-target": {"20260101-2-twice.md", "20260101-3-slug.md"},
		"20260101-2-twice":  {"20260101-3-slug.md"},
		"20260101-3-slug":   {"20260101-10-search.md"},
	}
	if diff := cmp.Diff(want, rebuild()); diff != "" {
		t.Errorf("backlinks mismatch (-want +got):\n%s", diff)
	}

	// Removed links disappear on the next rebuild.
	writeTestNote(t, idDir, "20260101-3-slug.md", "no links")
	want = map[string][]string{
		"20260101-1-target": {"20260101-2-twice.md"},
		"20260101-3-slug":   {"20260101-10-search.md"},
	}
	if diff := cmp.Diff(want, rebuild()); diff != "" {
		t.Errorf("backlinks after edit mismatch (-want +got):\n%s", diff)
	}
}
