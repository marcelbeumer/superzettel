package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withTempCWD(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd() err = %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir(tmp) err = %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Fatalf("Chdir(old) err = %v", err)
		}
	})
	return tmp
}

func TestRunNewValidations(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "stdin and file conflict",
			args: []string{"-", "-f", "draft.md"},
			want: "cannot use both stdin (-) and -f",
		},
		{
			name: "frontmatter key-value pair mismatch",
			args: []string{"-Fk", "href"},
			want: "-Fk and -Fv must be provided in equal counts",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := runNew(tt.args)
			if err == nil {
				t.Fatalf("runNew(%v) err = <nil>, want error", tt.args)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("runNew(%v) err = %q, want substring %q", tt.args, err.Error(), tt.want)
			}
		})
	}
}

func TestRunNewDryRunInEmptyWorkspace(t *testing.T) {
	tmp := withTempCWD(t)
	idDir := filepath.Join(tmp, "notes", "by", "id")
	if err := os.MkdirAll(idDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() err = %v", err)
	}

	err := runNew([]string{"-n", "-t", "Test Note"})
	if err != nil {
		t.Fatalf("runNew() err = %v", err)
	}
}

func TestRunSearch(t *testing.T) {
	tmp := withTempCWD(t)
	idDir := filepath.Join(tmp, "notes", "by", "id")
	if err := os.MkdirAll(idDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() err = %v", err)
	}
	for name, content := range map[string]string{
		"20260101-1-one.md":     "---\ntitle: One\ntags: todo/new\ndate: 2026-01-01 10:00:00\n---\n",
		"20260101-10-longer.md": "---\ntitle: Longer title\ntags: todo/doing\n---\n",
		"20260101-2-hidden.md":  "---\ntitle: Hidden\ntags: todo/new, hidden\n---\n",
	} {
		if err := os.WriteFile(filepath.Join(idDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile() err = %v", err)
		}
	}

	run := func(args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		if err := runSearch(args, &buf); err != nil {
			t.Fatalf("runSearch(%v) err = %v", args, err)
		}
		return buf.String()
	}

	wantTable := "ID           TITLE         TAGS\n" +
		"20260101-10  Longer title  todo/doing\n" +
		"20260101-1   One           todo/new\n"
	query := []string{"-T", "todo/new,todo/doing", "-X", "-T", "hidden", "-c", "id,title,tags"}
	if got := run(query...); got != wantTable {
		t.Errorf("table = %q, want %q", got, wantTable)
	}

	wantMarkdown := "| id | title |\n|---|---|\n| [[20260101-2]] | Hidden |\n"
	if got := run("-md", "-T", "hidden"); got != wantMarkdown {
		t.Errorf("markdown = %q, want %q", got, wantMarkdown)
	}

	var items []struct {
		ID          string
		Frontmatter map[string]any
	}
	if err := json.Unmarshal([]byte(run("--json", "-T", "todo/new", "-X", "-T", "hidden")), &items); err != nil {
		t.Fatalf("Unmarshal() err = %v", err)
	}
	if len(items) != 1 || items[0].ID != "20260101-1" || items[0].Frontmatter["date"] != "2026-01-01 10:00:00" {
		t.Errorf("json items = %v", items)
	}
	if got := run("-json", "-T", "nope"); got != "[]\n" {
		t.Errorf("empty json = %q, want []", got)
	}

	wantFiles := "notes/by/id/20260101-10-longer.md\nnotes/by/id/20260101-1-one.md\n"
	if got := run("-files", "-T", "todo", "-X", "-T", "hidden"); got != wantFiles {
		t.Errorf("files = %q, want %q", got, wantFiles)
	}

	// Empty cells are kept, so that columns can be split reliably.
	wantTSV := "\tLonger title\n2026-01-01 10:00:00\tOne\n"
	if got := run("-tsv", "-T", "todo", "-X", "-T", "hidden", "-c", "date,title"); got != wantTSV {
		t.Errorf("tsv = %q, want %q", got, wantTSV)
	}

	// All filters after -X exclude, including repeated ones.
	wantOne := "notes/by/id/20260101-1-one.md\n"
	for _, args := range [][]string{
		{"-files", "-t", "one"},
		{"-files", "-Fk", "title", "-Fv", "^one$"},
		{"-files", "-i", "20260101-1"},
		{"-T", "todo", "-X", "-t", "LONGER title", "-T", "hidden", "-files"},
		{"-X", "-t", "longer|hidden", "-files"},
	} {
		if got := run(args...); got != wantOne {
			t.Errorf("runSearch(%v) = %q, want %q", args, got, wantOne)
		}
	}

	// A saved search gives the same output, including its columns.
	run(append([]string{"-s", "My Search"}, query...)...)
	if got := run("my-search"); got != wantTable {
		t.Errorf("saved search = %q, want %q", got, wantTable)
	}
	if got := run("-files", "my-search"); got != wantFiles {
		t.Errorf("saved search files = %q, want %q", got, wantFiles)
	}

	// Search notes can be listed with their filters.
	want := "| title | search |\n|---|---|\n| My Search | -T todo/new,todo/doing -X -T hidden -c id,title,tags |\n"
	if got := run("-md", "-Fk", "search", "-c", "title,search"); got != want {
		t.Errorf("list of searches = %q, want %q", got, want)
	}

	// Columns given on the command line replace the saved ones.
	if got, want := run("-c", "title", "my-search"), "TITLE\nLonger title\nOne\n"; got != want {
		t.Errorf("saved search with -c = %q, want %q", got, want)
	}

	// Flags work before, after and around the name.
	for _, args := range [][]string{
		{"-tsv", "-c", "title", "my-search"},
		{"my-search", "-tsv", "-c", "title"},
		{"-c", "title", "my-search", "-tsv"},
	} {
		if got, want := run(args...), "Longer title\nOne\n"; got != want {
			t.Errorf("runSearch(%v) = %q, want %q", args, got, want)
		}
	}

	// Every filter survives saving. The link comes from outside the results.
	linker := "---\ntitle: Linker\n---\n[[20260101-1]]\n"
	if err := os.WriteFile(filepath.Join(idDir, "20260101-3-linker.md"), []byte(linker), 0o644); err != nil {
		t.Fatalf("WriteFile() err = %v", err)
	}
	run("-s", "Links", "-L", "20260101-1", "-i", "2026", "-X", "-t", "some thing", "-T", "hidden")
	if got, want := run("-files", "links"), "notes/by/id/20260101-3-linker.md\n"; got != want {
		t.Errorf("saved link search = %q, want %q", got, want)
	}
}

func TestRunSearchValidations(t *testing.T) {
	withTempCWD(t)
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"-md", "-json"}, "use only one of"},
		{[]string{"-json", "-files"}, "use only one of"},
		{[]string{"-tsv", "-md"}, "use only one of"},
		{[]string{"-s", "Title", "-T", "a", "-tsv"}, "cannot combine -s"},
		{[]string{"-s", "Title", "-T", "a", "-files"}, "cannot combine -s"},
		{[]string{"-T", "a", "name"}, "cannot combine"},
		{[]string{"one", "-json", "two"}, "expected one saved search name, got: one two"},
		{[]string{"name", "-T", "a"}, "cannot combine"},
		{[]string{"-s", "Title"}, "empty query"},
		{[]string{"-s", "", "-T", "a"}, "title must contain"},
		{[]string{"-T", ""}, "empty tag"},
		{[]string{"-T", "a,"}, "empty tag"},
		{[]string{"-T", "a b"}, "contains spaces"},
		{[]string{"-T", "a", "-X"}, "-X must be followed"},
		{[]string{"-T", "a", "-X", "b"}, "-X must be followed"},
	}
	for _, tt := range tests {
		err := runSearch(tt.args, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("runSearch(%v) err = %v, want substring %q", tt.args, err, tt.want)
		}
	}
}
