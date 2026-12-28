package superzettel

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// comparePatterns lets cmp compare queries by the text of their patterns.
var comparePatterns = cmp.Comparer(func(a, b *regexp.Regexp) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.String() == b.String()
})

func titleFilter(pattern string) Filter {
	return Filter{Field: FieldTitle, Pattern: regexp.MustCompile("(?i)" + pattern)}
}

func TestParseQuery(t *testing.T) {
	tests := []struct {
		in      string
		want    Query
		wantErr bool
	}{
		{in: "", want: Query{}},
		{in: "-T a -T b,c/d -X -T x,y -T z", want: Query{
			Include: []Filter{{Field: FieldTag, Values: []string{"a"}}, {Field: FieldTag, Values: []string{"b", "c/d"}}},
			Exclude: []Filter{{Field: FieldTag, Values: []string{"x", "y"}}, {Field: FieldTag, Values: []string{"z"}}},
		}},
		{in: `-t "Foo Bar, baz" -i 202603 -X -L 20260328-1-slug`, want: Query{
			Include: []Filter{titleFilter("Foo Bar, baz"), {Field: FieldID, Values: []string{"202603"}}},
			Exclude: []Filter{{Field: FieldLink, Values: []string{"20260328-1"}}},
		}},
		{in: `-t "it's" -t 'say "hi"' -T title:x`, want: Query{Include: []Filter{
			titleFilter("it's"), titleFilter(`say "hi"`), {Field: FieldTag, Values: []string{"title:x"}},
		}}},
		{in: "-T a/", want: Query{Include: []Filter{{Field: FieldTag, Values: []string{"a"}}}}},
		{in: "-T a, b", wantErr: true},
		{in: "-T 'a b'", wantErr: true},
		{in: "-T", wantErr: true},
		{in: "-T -X -T a", wantErr: true},
		{in: "-T a -X", wantErr: true},
		{in: `-X -Fk a,b -Fv '^x{1,2}\.y$'`, want: Query{
			Exclude: []Filter{{Field: FieldKey, Values: []string{"a", "b"}, Pattern: regexp.MustCompile(`(?i)^x{1,2}\.y$`)}},
		}},
		{in: "-t (", wantErr: true},
		{in: "-t ''", wantErr: true},
		{in: "-Fk a -Fv (", wantErr: true},
		{in: "-Fk a -Fv ''", wantErr: true},
		{in: "-Fv x", wantErr: true},
		{in: "-Fv x -Fk a", wantErr: true},
		{in: "-Fk a -T b -Fv x", wantErr: true},
		{in: "-Fk a -X -Fv x", wantErr: true},
		{in: "-Fk a -Fv x -Fv y", wantErr: true},
		{in: `-t "open`, wantErr: true},
		{in: "-T a -json", wantErr: true},
		{in: "todo/item", wantErr: true},
		{in: "-d 2026-03..,..2025", want: Query{Include: []Filter{{Field: FieldDate, Values: []string{"2026-03..", "..2025"}}}}},
		{in: "-X -Fk search-columns", want: Query{Exclude: []Filter{{Field: FieldKey, Values: []string{"search-columns"}}}}},
		{in: "-Fk 'a b'", wantErr: true},
		{in: "-c id,tags -T a -c 'x, y'", want: Query{
			Include: []Filter{{Field: FieldTag, Values: []string{"a"}}},
			Columns: []string{"id", "tags", "x", "y"},
		}},
		{in: "-c ,", wantErr: true},
		{in: "-d ..", wantErr: true},
		{in: "-d 2026-3", wantErr: true},
		{in: "-d 2026-02-30", wantErr: true},
		{in: "-d 2026-05..2026-03", wantErr: true},
		{in: "-d 2026-03..2026-04..2026-05", wantErr: true},
	}
	for _, tt := range tests {
		got, err := ParseQuery(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseQuery(%q) err = %v, wantErr %t", tt.in, err, tt.wantErr)
			continue
		}
		if diff := cmp.Diff(tt.want, got, comparePatterns); diff != "" {
			t.Errorf("ParseQuery(%q) mismatch (-want +got):\n%s", tt.in, diff)
		}
		if again, err := ParseQuery(got.String()); err != nil || !cmp.Equal(got, again, comparePatterns) {
			t.Errorf("ParseQuery(%q.String()) = %v, %v, want %v", tt.in, again, err, got)
		}
	}
}

func TestQueryString(t *testing.T) {
	tests := []struct{ in, want string }{
		{"-T a/b,c -X -L 20260328-1", "-T a/b,c -X -L 20260328-1"},
		{"-t 'loop engineering'", `-t "loop engineering"`},
		{"-c id,tags -T a -X -T b", "-T a -X -T b -c id,tags"},
		{"-Fk a -Fv 'x|y' -Fk b", `-Fk a -Fv "x|y" -Fk b`},
		{`-t '\.go$'`, `-t '\.go$'`},
		{`-t "it's #1"`, `-t "it's #1"`},
		{`-t '$5 "deal"'`, `-t '$5 "deal"'`},
	}
	for _, tt := range tests {
		q, err := ParseQuery(tt.in)
		if err != nil {
			t.Fatalf("ParseQuery(%q) err = %v", tt.in, err)
		}
		if got := q.String(); got != tt.want {
			t.Errorf("ParseQuery(%q).String() = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestQueryMatch(t *testing.T) {
	const board = "-T todo/item -T todo/status/doing,todo/status/new -X -T todo/hidden"
	tests := []struct {
		query string
		tags  []string
		want  bool
	}{
		{board, []string{"todo/item", "todo/status/new"}, true},
		{board, []string{"todo/item", "todo/status/doing"}, true},
		{board, []string{"todo/item", "todo/status/done"}, false},
		{board, []string{"todo/status/new"}, false},
		{board, []string{"todo/item", "todo/status/new", "todo/hidden/x"}, false},
		{"-T todo", []string{"todo/item"}, true},
		{"-T todo", []string{"todos"}, false},
		{"-T todo/item", []string{"todo"}, false},
		{"-X -T todo", nil, true},
		{"-d ..2030", nil, false}, // no date
		{"-X -d ..2030", nil, true},
		{"", nil, true},
	}
	for _, tt := range tests {
		q, err := ParseQuery(tt.query)
		if err != nil {
			t.Fatalf("ParseQuery(%q) err = %v", tt.query, err)
		}
		if got := q.Match(&Note{Tags: tt.tags}); got != tt.want {
			t.Errorf("Query(%q).Match(%v) = %t, want %t", tt.query, tt.tags, got, tt.want)
		}
	}
}

func TestQueryMatchFields(t *testing.T) {
	note, err := ReadNote("20260328-10", strings.NewReader(
		"---\ntitle: \"Loop Engineering: the principles\"\ntags: a\ndate: 2026-03-28 23:59:59\nstatus: Doing\nempty:\n---\n"+
			"[[20260101-1-old-title]] [[20260101-20]] [[20260328-10]] [[20260102-1-docs/a.pdf]]"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		query string
		want  bool
	}{
		{"-t loop", true},
		{"-t '^loop.*principles$'", true},
		{"-t 'engineering: the'", true},
		{"-t 'the loop'", false},
		{"-t 'nope|PRINCIPLES'", true},
		{"-t '(?-i)PRINCIPLES'", false},
		{"-t ^engineering", false},
		{"-t loop -t nope", false},
		{"-i 20260328-10", true},
		{"-i 20260328-10-loop-engineering", true},
		{"-i 20260328-1", false},
		{"-i 202603", true},
		{"-i 202604", false},
		{"-L 20260101-1", true},
		{"-L 20260101-2", false},
		{"-L 20260328-10", false},
		{"-L 20260102-1-docs/a.pdf", true},
		{"-d 2026", true},
		{"-d 2026-03", true},
		{"-d 2026-03-28", true},
		{"-d 2026-03-27", false},
		{"-d 2025,2026-03", true},
		{"-d 2026-03..2026-05", true},
		{"-d 2026-01..2026-03", true},
		{"-d 2026-03-28..2026-03-28", true},
		{"-d 2026-03-29..2026", false},
		{"-d 2026-03..", true},
		{"-d 2026-04..", false},
		{"-d ..2026-03", true},
		{"-d ..2026-02", false},
		{"-d 2026 -X -d 2026-04..2026-05 -d 2026-08", true},
		{"-d 2026 -X -d 2026-04..2026-05 -d 2026-03", false},
		{"-Fk tags", true},
		{"-Fk status -Fv '^(new|DOING)$'", true},
		{"-Fk status -Fv '^do$'", false},
		{"-Fk title,status -Fv doing", true},
		{"-Fk empty", true},
		{"-Fk empty -Fv .", false},
		{"-Fk nope -Fv .", false},
		{"-Fk tags -Fk status -Fv nope", false},
		{"-T a -X -Fk status -Fv done", true},
		{"-T a -X -Fk status -Fv doing", false},
		{"-Fk href,date", true},
		{"-Fk href", false},
		{"-Fk tag", false},
		{"-T a -X -Fk date", false},
		{"-T a -t loop -L 20260101-1", true},
		{"-T a -X -t loop", false},
		{"-T a -X -t nope -L 20260101-9", true},
		{"-T a -X -t nope -L 20260101-1", false},
	}
	for _, tt := range tests {
		q, err := ParseQuery(tt.query)
		if err != nil {
			t.Fatalf("ParseQuery(%q) err = %v", tt.query, err)
		}
		if got := q.Match(note); got != tt.want {
			t.Errorf("Query(%q).Match() = %t, want %t", tt.query, got, tt.want)
		}
	}
}

func TestSearchOrdersNewestFirst(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	for _, name := range []string{"20260328-2.md", "20260328-10.md", "20260401-1.md"} {
		writeTestNote(t, idDir, name, "---\ntags: a\n---\n")
	}
	writeTestNote(t, idDir, "20260402-1.md", "---\ntags: b\n---\n")

	results, _, err := Search(baseDir, Query{Include: []Filter{{Field: FieldTag, Values: []string{"a"}}}})
	if err != nil {
		t.Fatalf("Search() err = %v", err)
	}
	var got []string
	for _, r := range results {
		got = append(got, r.ID)
	}
	if diff := cmp.Diff([]string{"20260401-1", "20260328-10", "20260328-2"}, got); diff != "" {
		t.Errorf("Search() IDs mismatch (-want +got):\n%s", diff)
	}
}

func TestSavedSearchLifecycle(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	searchDir := filepath.Join(baseDir, "notes", "by", "search")

	createNote := func(title string) *Note {
		t.Helper()
		note, _, err := CreateNote(baseDir, nil, PrepareOptions{
			Title:            title,
			Tags:             []string{"todo/item"},
			ExtraFrontmatter: []FrontmatterField{{Key: "href", Value: "https://example.com"}},
		}, false)
		if err != nil {
			t.Fatalf("CreateNote() err = %v", err)
		}
		return note
	}
	q := Query{Include: []Filter{{Field: FieldTag, Values: []string{"todo"}}}, Columns: []string{"id", "title", "href"}}

	// Saving fills in the current results and symlinks.
	note := createNote("A | B")
	board, err := SaveSearch(baseDir, "Todo board", q)
	if err != nil {
		t.Fatalf("SaveSearch() err = %v", err)
	}
	linkDir := filepath.Join(searchDir, board.ID+"-todo-board")
	nothing, err := SaveSearch(baseDir, "Nothing", Query{Include: []Filter{{Field: FieldTag, Values: []string{"nope"}}}})
	if err != nil {
		t.Fatalf("SaveSearch() without results err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(searchDir, nothing.ID+"-nothing")); err != nil {
		t.Errorf("directory of search without results: %v", err)
	}

	filename := NoteFilename(note.ID, note.Slug)
	resolved, err := filepath.EvalSymlinks(filepath.Join(linkDir, filename))
	if err != nil {
		t.Fatalf("search symlink: %v", err)
	}
	want, err := filepath.EvalSymlinks(filepath.Join(idDir, filename))
	if err != nil {
		t.Fatal(err)
	}
	if resolved != want {
		t.Errorf("search symlink resolves to %q, want %q", resolved, want)
	}

	boardPath := filepath.Join(idDir, NoteFilename(board.ID, board.Slug))
	data, err := os.ReadFile(boardPath)
	if err != nil {
		t.Fatal(err)
	}
	wantRow := "| id | title | href |\n|---|---|---|\n| [[" + note.ID + `]] | A \| B | https://example.com |` + "\n" + searchBlockEnd
	if !strings.Contains(string(data), wantRow) {
		t.Errorf("board note = %q, want substring %q", data, wantRow)
	}

	// Creating a note leaves searches alone until the next rebuild.
	later := createNote("Later")
	laterLink := filepath.Join(linkDir, NoteFilename(later.ID, later.Slug))
	if _, err := os.Lstat(laterLink); !os.IsNotExist(err) {
		t.Errorf("search symlink before rebuild: err = %v, want not exist", err)
	}
	after, err := os.ReadFile(boardPath)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(string(data), string(after)); diff != "" {
		t.Errorf("CreateNote() changed the search note (-want +got):\n%s", diff)
	}

	// Once the note is gone, its generated link isn't reported as broken.
	if err := os.Remove(filepath.Join(idDir, filename)); err != nil {
		t.Fatal(err)
	}
	report, err := ScanNotes(baseDir)
	if err != nil {
		t.Fatalf("ScanNotes() err = %v", err)
	}
	if len(report.BrokenLinks) != 0 {
		t.Errorf("BrokenLinks = %v, want none", report.BrokenLinks)
	}

	if err := RebuildSymlinks(baseDir); err != nil {
		t.Fatalf("RebuildSymlinks() err = %v", err)
	}
	if _, err := os.Stat(laterLink); err != nil {
		t.Errorf("search symlink after rebuild: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(linkDir, filename)); !os.IsNotExist(err) {
		t.Errorf("stale search symlink: err = %v, want not exist", err)
	}
}

func TestSavedSearchesWithSameName(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	writeTestNote(t, idDir, "20260101-1-x.md", "---\ntags: a\n---\n")
	writeTestNote(t, idDir, "20260101-2-s.md", "---\ntitle: S\nsearch: -T a\n---\n")
	writeTestNote(t, idDir, "20260101-3-s.md", "---\ntitle: S\nsearch: -X -T a\n---\n")

	report, err := ScanNotes(baseDir)
	if err != nil {
		t.Fatalf("ScanNotes() err = %v", err)
	}
	if len(report.Errors) != 0 {
		t.Errorf("ScanNotes() errors = %v, want none", report.Errors)
	}
	if err := RebuildSymlinks(baseDir); err != nil {
		t.Fatalf("RebuildSymlinks() err = %v", err)
	}
	for _, path := range []string{"20260101-2-s/20260101-1-x.md", "20260101-3-s/20260101-2-s.md"} {
		if _, err := os.Stat(filepath.Join(baseDir, "notes", "by", "search", path)); err != nil {
			t.Errorf("search symlink: %v", err)
		}
	}

	_, _, _, err = RunSavedSearch(baseDir, "s")
	if err == nil || !strings.Contains(err.Error(), "20260101-2-s") || !strings.Contains(err.Error(), "20260101-3-s") {
		t.Errorf("RunSavedSearch(s) err = %v, want both candidates", err)
	}
	for _, name := range []string{"20260101-3", "20260101-3-s", "20260101-3-old-title"} {
		s, _, _, err := RunSavedSearch(baseDir, name)
		if err != nil {
			t.Errorf("RunSavedSearch(%q) err = %v", name, err)
			continue
		}
		if s.NoteID != "20260101-3" {
			t.Errorf("RunSavedSearch(%q) ID = %q, want 20260101-3", name, s.NoteID)
		}
	}
	if _, _, _, err := RunSavedSearch(baseDir, "nope"); err == nil {
		t.Error("RunSavedSearch(nope) err = <nil>, want error")
	}
}

func TestUpdateSearchNotes(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	writeTestNote(t, idDir, "20260101-1-x.md", "---\ntitle: X\ntags: a\n---\n")

	const head = "---\ntitle: S\ntags: a\nsearch:   '-T a -c title,tags' # comment\n---\nBefore\n" + searchBlockBegin + "\n"
	const tail = searchBlockEnd + "\nAfter\n\n"
	writeTestNote(t, idDir, "20260101-2-s.md", head+"old\n"+tail)
	const noMarkers = "---\ntitle: Plain\nsearch: -T a\n---\nBody\n"
	writeTestNote(t, idDir, "20260101-3-plain.md", noMarkers)
	writeTestNote(t, idDir, "20260101-4-bad.md", "---\ntitle: Bad\nsearch: -T a\n---\n"+searchBlockBegin+"\nkeep\n")

	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(idDir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	for _, dryRun := range []bool{true, false} {
		updated, errs, err := UpdateSearchNotes(baseDir, dryRun)
		if err != nil {
			t.Fatalf("UpdateSearchNotes(dryRun=%t) err = %v", dryRun, err)
		}
		if diff := cmp.Diff([]string{"20260101-2-s.md"}, updated); diff != "" {
			t.Errorf("UpdateSearchNotes(dryRun=%t) mismatch (-want +got):\n%s", dryRun, diff)
		}
		if len(errs) != 1 || errs[0].Filename != "20260101-4-bad.md" {
			t.Errorf("UpdateSearchNotes(dryRun=%t) errs = %v, want one for the bad note", dryRun, errs)
		}
		if dryRun && read("20260101-2-s.md") != head+"old\n"+tail {
			t.Error("dry run changed the note")
		}
	}

	// Everything outside the block is intact, and the note doesn't list itself.
	want := head + "| title | tags |\n|---|---|\n| X | a |\n" + tail
	if diff := cmp.Diff(want, read("20260101-2-s.md")); diff != "" {
		t.Errorf("note mismatch (-want +got):\n%s", diff)
	}
	if got := read("20260101-3-plain.md"); got != noMarkers {
		t.Errorf("note without markers = %q, want unchanged", got)
	}

	updated, _, err := UpdateSearchNotes(baseDir, false)
	if err != nil || len(updated) != 0 {
		t.Errorf("second UpdateSearchNotes() = %v, %v, want no changes", updated, err)
	}
}

func TestScanNotesReportsInvalidSearches(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	writeTestNote(t, idDir, "20260101-1-s.md", "---\ntitle: S\nsearch: -T a\n---\n")
	writeTestNote(t, idDir, "20260101-3-empty.md", "---\ntitle: Empty\nsearch:\n---\n")
	writeTestNote(t, idDir, "20260101-4-flag.md", "---\ntitle: Flag\nsearch: -T a -files\n---\n")

	report, err := ScanNotes(baseDir)
	if err != nil {
		t.Fatalf("ScanNotes() err = %v", err)
	}
	got := map[string]string{}
	for _, e := range report.Errors {
		got[e.Filename] = e.Message
	}
	for name, want := range map[string]string{
		"20260101-3-empty.md": "empty",
		"20260101-4-flag.md":  "not defined: -files",
	} {
		if !strings.Contains(got[name], want) {
			t.Errorf("error for %s = %q, want substring %q", name, got[name], want)
		}
	}
	if len(got) != 2 {
		t.Errorf("Errors = %v, want 2", report.Errors)
	}
}

func TestCreateNoteRejectsInvalidSearch(t *testing.T) {
	_, _, err := CreateNote(t.TempDir(), strings.NewReader("---\nsearch: old/style\n---\n"), PrepareOptions{}, false)
	if err == nil {
		t.Error("CreateNote() err = <nil>, want error")
	}
}
