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
		{in: "-c id,tags/todo/topic", want: Query{Columns: []string{"id", "tags/todo/topic"}}},
		{in: "-c tags/", wantErr: true},
		{in: "-T a -s tags/todo/priority,date:desc -s title:asc,tags:desc", want: Query{
			Include: []Filter{{Field: FieldTag, Values: []string{"a"}}},
			Sort:    []SortKey{{Column: "tags/todo/priority"}, {Column: "date", Desc: true}, {Column: "title"}, {Column: "tags", Desc: true}},
		}},
		{in: "-c id=x,tags/a=p4 -s tags/a=p5:desc,title=z", want: Query{
			Columns: []string{"id=x", "tags/a=p4"},
			Sort:    []SortKey{{Column: "tags/a=p5", Desc: true}, {Column: "title=z"}},
		}},
		{in: "-c =x", wantErr: true},
		{in: "-c title=", wantErr: true},
		{in: "-c tags/=x", wantErr: true},
		{in: "-s title=:desc", wantErr: true},
		{in: "-s title=x:dsc", wantErr: true},
		{in: "-s ,", wantErr: true},
		{in: "-s :desc", wantErr: true},
		{in: "-s date:dsc", wantErr: true},
		{in: "-s tags/", wantErr: true},
		{in: "-s tags/todo/priority:dsc", wantErr: true},
		{in: "-s tags:todo/priority:desc", wantErr: true},
		{in: "-s tags:desc,tags/desc,tags/desc:desc", want: Query{
			Sort: []SortKey{{Column: "tags", Desc: true}, {Column: "tags/desc"}, {Column: "tags/desc", Desc: true}},
		}},
		{in: "-s -T a", wantErr: true},
		{in: "-s id -s tags/a,title:desc -so 'x, in progress' -s date", want: Query{
			Sort: []SortKey{
				{Column: "id"},
				{Column: "tags/a", Order: []string{"x", "in progress"}},
				{Column: "title", Order: []string{"x", "in progress"}, Desc: true},
				{Column: "date"},
			},
		}},
		{in: "-s id -so x -s title -so y", want: Query{
			Sort: []SortKey{{Column: "id", Order: []string{"x"}}, {Column: "title", Order: []string{"y"}}},
		}},
		{in: "-so x", wantErr: true},
		{in: "-s id -so ,", wantErr: true},
		{in: "-s id -T a -so x", wantErr: true},
		{in: "-s id -c id -so x", wantErr: true},
		{in: "-s id -X -so x -T a", wantErr: true},
		{in: "-s id -so x -so y", wantErr: true},
		{in: "-c tags//", wantErr: true},
		{in: "-c tags:todo/topic", wantErr: true},
		{in: "-c tags:todo", wantErr: true},
		{in: "-l -c id,query", want: Query{List: true, Columns: []string{"id", "query"}}},
		{in: "-l -T a", wantErr: true},
		{in: "-X -T a -l", wantErr: true},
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
		{"-s a,b:desc -so 'x,y z' -s c -s d", `-s a,b:desc -so "x,y z" -s c,d`},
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

func TestListSearches(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	writeTestNote(t, idDir, "20260101-2.md", "<!-- search:begin -T b -->\n"+searchBlockEnd+"\n<!-- search:begin -T a -->\n"+searchBlockEnd+"\n")
	writeTestNote(t, idDir, "20260101-10.md", "<!-- search:begin -l -->\n"+searchBlockEnd+"\n")
	writeTestNote(t, idDir, "20260101-11.md", "No search\n")

	results, errs, err := Search(baseDir, Query{List: true})
	if err != nil || len(errs) != 0 {
		t.Fatalf("Search() errs = %v, err = %v", errs, err)
	}
	var got []string
	for _, r := range results {
		got = append(got, r.Column("id")+" "+r.Column("query"))
	}
	want := []string{"20260101-10 -l", "20260101-2 -T b", "20260101-2 -T a"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Search() mismatch (-want +got):\n%s", diff)
	}
}

func TestUpdateSearchNotes(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	writeTestNote(t, idDir, "20260101-1-x.md", "---\ntitle: X\ntags: a\n---\n")

	// One note with several searches, an invalid one and an example in code.
	const (
		one    = "---\ntitle: S\ntags:   'a' # comment\n---\nBefore\n<!-- search:begin -T a -c title,tags -->\n"
		middle = searchBlockEnd + "\nMiddle\n```\n<!-- search:begin -T a -->\n```\n<!-- search:begin -nope -->\nkeep\n" +
			searchBlockEnd + "\n<!-- search:begin -l -->\n"
		after = searchBlockEnd + "\nAfter\n\n"
	)
	writeTestNote(t, idDir, "20260101-2-s.md", one+"old\n"+middle+after)
	const unclosed = "<!-- search:begin -T a -->\nkeep\n"
	writeTestNote(t, idDir, "20260101-3.md", unclosed)

	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(idDir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	for _, dryRun := range []bool{true, false} {
		updated, err := UpdateSearchNotes(baseDir, dryRun)
		if err != nil {
			t.Fatalf("UpdateSearchNotes(dryRun=%t) err = %v", dryRun, err)
		}
		if diff := cmp.Diff([]string{"20260101-2-s.md"}, updated); diff != "" {
			t.Errorf("UpdateSearchNotes(dryRun=%t) mismatch (-want +got):\n%s", dryRun, diff)
		}
		if dryRun && read("20260101-2-s.md") != one+"old\n"+middle+after {
			t.Error("dry run changed the note")
		}
	}

	// Everything outside the results is intact, and the note doesn't list itself
	// except in the list of searches.
	want := one + "| title | tags |\n|---|---|\n| X | a |\n" + middle +
		"| id | title | query |\n|---|---|---|\n" +
		"| [[20260101-2]] | S | `-T a -c title,tags` |\n" +
		"| [[20260101-2]] | S | `-l` |\n" + after
	if diff := cmp.Diff(want, read("20260101-2-s.md")); diff != "" {
		t.Errorf("note mismatch (-want +got):\n%s", diff)
	}
	if got := read("20260101-3.md"); got != unclosed {
		t.Errorf("note without end marker = %q, want unchanged", got)
	}

	updated, err := UpdateSearchNotes(baseDir, false)
	if err != nil || len(updated) != 0 {
		t.Errorf("second UpdateSearchNotes() = %v, %v, want no changes", updated, err)
	}
}

func TestInvalidSearches(t *testing.T) {
	const end = "\n" + searchBlockEnd + "\n"
	tests := []struct{ body, want string }{
		{"<!-- search:begin -->" + end, "without filters"},
		{"<!-- search:begin -c id -->" + end, "without filters"},
		{"<!-- search:begin name -T a -->" + end, `unexpected "name"`},
		{"<!-- search:begin -T a -files -->" + end, "not defined: -files"},
		{"<!-- search:begin -T a --> x -->" + end, "cannot contain -->"},
		{"<!-- search:begin -T a -->", "missing " + searchBlockEnd},
		{"<!-- search:begin -T a -->\n<!-- search:begin -T b -->" + end, "missing " + searchBlockEnd},
		{end, "unexpected " + searchBlockEnd},
	}
	for _, tt := range tests {
		baseDir := t.TempDir()
		writeTestNote(t, filepath.Join(baseDir, "notes", "by", "id"), "20260101-1.md", tt.body)
		report, err := ScanNotes(baseDir)
		if err != nil {
			t.Fatalf("ScanNotes() err = %v", err)
		}
		if len(report.Errors) != 1 || !strings.Contains(report.Errors[0].Message, tt.want) {
			t.Errorf("ScanNotes() errors for %q = %v, want substring %q", tt.body, report.Errors, tt.want)
		}
		if _, _, err := CreateNote(t.TempDir(), strings.NewReader(tt.body), PrepareOptions{}, false); err == nil {
			t.Errorf("CreateNote(%q) err = <nil>, want error", tt.body)
		}
	}
}

func TestFindSearchBlocksIgnoresCode(t *testing.T) {
	const block = "<!-- search:begin -T a -->\n" + searchBlockEnd + "\n"
	tests := []struct {
		text string
		want int
	}{
		{block, 1},
		{strings.ReplaceAll(block, "\n", "\r\n"), 1},
		{"```\n" + block + "```\n", 0},
		{"```\n" + block + "```\n" + block, 1},
		{"~~~md\n```\n" + block + "~~~\n" + block, 1},
		{"````\n```\n" + block + "````\n" + block, 1},
		{"```inline```\n" + block, 1},
		{"<!-- search:beginning -->\n", 0},
	}
	for _, tt := range tests {
		blocks, err := findSearchBlocks(tt.text)
		if err != nil || len(blocks) != tt.want {
			t.Errorf("findSearchBlocks(%q) = %v, %v, want %d blocks", tt.text, blocks, err, tt.want)
		}
	}
}

func TestSearchBlockLinksAreIgnored(t *testing.T) {
	note, err := ReadNote("", strings.NewReader("[[a]]\n<!-- search:begin -t '[[:alpha:]]' -->\n[[b]]\n"+searchBlockEnd+"\n[[c]]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"a", "c"}, note.InternalLinks); diff != "" {
		t.Errorf("InternalLinks mismatch (-want +got):\n%s", diff)
	}
}

func TestCompareNatural(t *testing.T) {
	// Each sorts before the next.
	ordered := []string{"", "2", "10", "20260328-2", "20260328-10", "a10", "p", "P2", "p2a", "p10", "p10-1", "q"}
	for i, a := range ordered {
		for j, b := range ordered {
			if got, want := compareNatural(a, b), cmpInt(i, j); got != want {
				t.Errorf("compareNatural(%q, %q) = %d, want %d", a, b, got, want)
			}
		}
	}
	if got := compareNatural("P02", "p2"); got != 0 {
		t.Errorf("compareNatural(P02, p2) = %d, want 0", got)
	}
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestSearchSort(t *testing.T) {
	baseDir := t.TempDir()
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	for name, content := range map[string]string{
		"20260101-1.md": "---\ntitle: b\ntags: x, prio/p10\n---\n",
		"20260101-2.md": "---\ntitle: C\ntags: x, prio/p2\n---\n",
		"20260101-3.md": "---\ntitle: a\ntags: x, prio/p2\n---\n",
		"20260101-4.md": "---\ntitle: d\ntags: x\n---\n",
		"20260102-1.md": "---\ntitle: Board\n---\n<!-- search:begin -T x -c title -s title -->\n" + searchBlockEnd + "\n",
	} {
		writeTestNote(t, idDir, name, content)
	}
	tests := []struct{ query, want string }{
		{"-T x", "d a C b"},
		{"-T x -s title", "a b C d"},
		{"-T x -s title:desc", "d C b a"},
		{"-T x -s tags/prio", "d a C b"}, // empty first, ties newest first
		{"-T x -s tags/prio:desc", "b a C d"},
		{"-T x -s tags/prio,title:desc", "d C a b"},
		{"-T x -s id:asc", "b C a d"},
		{"-T x -s tags/prio=p3", "a C d b"},
		{"-T x -s tags/prio=p3:desc", "b d a C"},
		{"-T x -c tags/prio=p3 -s tags/prio", "a C d b"},          // default of the shown column
		{"-T x -c tags/prio=p1 -s tags/prio=p99:desc", "d b a C"}, // own default wins
		{"-T x -s tags/prio -so p10", "b d a C"},                  // others in normal order
		{"-T x -s tags/prio:desc -so p10", "a C d b"},
		{"-T x -s title -so c,nope,D", "C d a b"},
		{"-T x -s title:desc -so c,D", "b a d C"},
		{"-T x -s tags/prio=p10 -so p10", "d b a C"},
		{"-T x -s tags/prio,title -so p10,c", "b d C a"}, // applies to both columns
		{"-T x -s tags/prio -so p10 -s title", "b d a C"},
	}
	for _, tt := range tests {
		q, err := ParseQuery(tt.query)
		if err != nil {
			t.Fatalf("ParseQuery(%q) err = %v", tt.query, err)
		}
		results, _, err := Search(baseDir, q)
		if err != nil {
			t.Fatalf("Search(%q) err = %v", tt.query, err)
		}
		var titles []string
		for _, r := range results {
			titles = append(titles, r.Title)
		}
		if got := strings.Join(titles, " "); got != tt.want {
			t.Errorf("Search(%q) = %q, want %q", tt.query, got, tt.want)
		}
	}

	if _, err := UpdateSearchNotes(baseDir, false); err != nil {
		t.Fatalf("UpdateSearchNotes() err = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(idDir, "20260102-1.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "| a |\n| b |\n| C |\n| d |\n"; !strings.Contains(string(data), want) {
		t.Errorf("note = %q, want substring %q", data, want)
	}
}

func TestTagColumns(t *testing.T) {
	fm := NewFrontmatter()
	fm.Set("empty", "")
	r := SearchResult{Frontmatter: fm, Tags: []string{"todo/item", "todo/topic", "todo/topic/study", "todo/topics/x", "todo/topic/home/garden"}}
	tests := []struct{ column, header, want string }{
		{"tags/todo/topic", "topic", "study, home/garden"},
		{"tags/todo/topic/", "topic", "study, home/garden"},
		{"tags/todo/topic/home", "home", "garden"},
		{"tags/todo", "todo", "item, topic, topic/study, topics/x, topic/home/garden"},
		{"tags/todo/status", "status", ""},
		{"tags/todo/status=new", "status", "new"},
		{"tags/todo/topic/home=x", "home", "garden"},
		{"due=a=b", "due", "a=b"},
		{"empty=-", "empty", "-"},
	}
	for _, tt := range tests {
		if got := r.Column(tt.column); got != tt.want {
			t.Errorf("Column(%q) = %q, want %q", tt.column, got, tt.want)
		}
		if got := ColumnHeader(tt.column); got != tt.header {
			t.Errorf("ColumnHeader(%q) = %q, want %q", tt.column, got, tt.header)
		}
	}
	want := "| topic |\n|---|\n| study, home/garden |\n"
	if got := MarkdownTable([]SearchResult{r}, []string{"tags/todo/topic"}); got != want {
		t.Errorf("MarkdownTable() = %q, want %q", got, want)
	}
}

func TestMarkdownTableQuery(t *testing.T) {
	r := SearchResult{Query: &Query{Include: []Filter{titleFilter("a|`b")}}}
	want := "| query |\n|---|\n| `` -t 'a\\|`b' `` |\n"
	if got := MarkdownTable([]SearchResult{r}, []string{"query"}); got != want {
		t.Errorf("MarkdownTable() = %q, want %q", got, want)
	}
}
