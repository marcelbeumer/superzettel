package superzettel

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// searchKey is the frontmatter key that turns a note into a saved search.
const searchKey = "search"

// DefaultColumns are the columns shown for queries that don't set any.
var DefaultColumns = []string{"id", "title"}

// Marker lines delimiting the generated result block in a search note.
const (
	searchBlockBegin = "<!-- search:begin -->"
	searchBlockEnd   = "<!-- search:end -->"
)

// Fields that a Filter can match on.
const (
	FieldTag   = "tag"
	FieldTitle = "title"
	FieldID    = "id"
	FieldLink  = "link"
	FieldDate  = "date"
	FieldKey   = "key"
)

// Filter matches notes of which a field matches at least one of the values or,
// for text, a pattern.
type Filter struct {
	Field  string
	Values []string
	// Pattern is what the title must match for FieldTitle. For FieldKey it is
	// optional, and is what the value of the frontmatter field must match.
	Pattern *regexp.Regexp
}

// NewFilter returns a filter for a comma separated list of values or, for
// titles, a regular expression. How values match depends on the field:
//
//   - tag: the tag itself or any tag below it; "todo" matches "todo/item"
//   - title: a regular expression for text in the title, ignoring case
//   - id: a full note ID, or the start of one such as "202603"
//   - link: the ID of a note that is linked to
//   - date: a year, month or day such as "2026-03", or a range of those such as
//     "2026-03..2026-05", "2026-03.." or "..2026-05"; both ends are included
//   - key: the name of a frontmatter field that the note has, even if empty
func NewFilter(field, values string) (Filter, error) {
	if field == FieldTitle {
		re, err := compilePattern(values)
		return Filter{Field: field, Pattern: re}, err
	}

	f := Filter{Field: field}
	for _, raw := range strings.Split(values, ",") {
		v := strings.TrimSpace(raw)
		switch field {
		case FieldTag:
			v = strings.Trim(v, "/")
		case FieldID, FieldLink:
			v = linkTargetID(v)
		case FieldKey:
			// Used as is.
		case FieldDate:
			if err := validateDateRange(v); err != nil {
				return Filter{}, err
			}
		default:
			return Filter{}, fmt.Errorf("unknown search field %q", field)
		}
		if v == "" {
			return Filter{}, fmt.Errorf("empty %s in %q", field, values)
		}
		if strings.ContainsAny(v, " \t\r\n") {
			return Filter{}, fmt.Errorf("invalid %s %q: contains spaces", field, v)
		}
		if strings.HasPrefix(v, "-") {
			// Most likely a flag following one that lacks its value.
			return Filter{}, fmt.Errorf("invalid %s %q: starts with a dash", field, v)
		}
		f.Values = append(f.Values, v)
	}
	return f, nil
}

const ignoreCase = "(?i)"

// compilePattern compiles a regular expression that ignores case.
func compilePattern(s string) (*regexp.Regexp, error) {
	if s == "" {
		return nil, errors.New("empty pattern")
	}
	if strings.HasPrefix(s, "-") {
		return nil, fmt.Errorf("invalid pattern %q: starts with a dash", s)
	}
	if _, err := regexp.Compile(s); err != nil {
		return nil, err // without the added prefix in the message
	}
	return regexp.Compile(ignoreCase + s)
}

// patternText returns the text that re was compiled from by compilePattern.
func patternText(re *regexp.Regexp) string {
	return strings.TrimPrefix(re.String(), ignoreCase)
}

// cutDateRange splits a date range into its ends, which are empty when open. A
// single date is a range from and to itself.
func cutDateRange(s string) (from, to string) {
	from, to, isRange := strings.Cut(s, "..")
	if !isRange {
		return s, s
	}
	return from, to
}

func validateDateRange(s string) error {
	from, to := cutDateRange(s)
	if from == "" && to == "" {
		return fmt.Errorf("empty date in %q", s)
	}
	for _, date := range []string{from, to} {
		if date != "" && !isPartialDate(date) {
			return fmt.Errorf("invalid date %q, want yyyy, yyyy-mm or yyyy-mm-dd", date)
		}
	}
	// Compare at the precision both ends have: 2026-03-28..2026 is valid.
	if n := min(len(from), len(to)); from[:n] > to[:n] {
		return fmt.Errorf("invalid date range %q: ends before it starts", s)
	}
	return nil
}

func isPartialDate(s string) bool {
	return slices.ContainsFunc([]string{"2006", "2006-01", time.DateOnly}, func(layout string) bool {
		_, err := time.Parse(layout, s)
		return err == nil
	})
}

// matchDateRange reports whether date is within the valid date range s.
func matchDateRange(date time.Time, s string) bool {
	if date.IsZero() {
		return false
	}
	day := date.Format(time.DateOnly)
	from, to := cutDateRange(s)
	// Dates order as strings. Cutting day to the length of to makes a partial
	// end date include the whole month or year.
	return day >= from && (to == "" || day[:len(to)] <= to)
}

// filterFlags are the command line flags for each field.
var filterFlags = []struct{ name, field, usage string }{
	{"T", FieldTag, "filter by `tag`, including the tags below it"},
	{"t", FieldTitle, "filter by `regex` in the title, ignoring case"},
	{"i", FieldID, "filter by `id`, or the start of one (202603)"},
	{"L", FieldLink, "filter by notes that link to `id`"},
	{"d", FieldDate, "filter by `date` (2026, 2026-03, 2026-03-28) or range (2026-03..2026-05, 2026-03.., ..2026-05)"},
	{"Fk", FieldKey, "filter by notes that have the frontmatter `field`"},
}

// String returns f as a command line flag with its value.
func (f Filter) String() string {
	for _, ff := range filterFlags {
		if ff.field == f.Field {
			if f.Field == FieldTitle {
				return "-" + ff.name + " " + quoteArg(patternText(f.Pattern))
			}
			s := "-" + ff.name + " " + quoteArg(strings.Join(f.Values, ","))
			if f.Pattern != nil {
				s += " -Fv " + quoteArg(patternText(f.Pattern))
			}
			return s
		}
	}
	return ""
}

// Match reports whether note matches f.
func (f Filter) Match(note *Note) bool {
	if f.Field == FieldTitle {
		return f.Pattern.MatchString(note.Title)
	}
	return slices.ContainsFunc(f.Values, func(v string) bool {
		switch f.Field {
		case FieldTag:
			return slices.ContainsFunc(note.Tags, func(tag string) bool {
				return tag == v || strings.HasPrefix(tag, v+"/")
			})
		case FieldID:
			if reIDPrefix.MatchString(v) {
				return note.ID == v // so that 20260328-1 doesn't match 20260328-10
			}
			return strings.HasPrefix(note.ID, v)
		case FieldLink:
			return note.ID != v && slices.ContainsFunc(note.InternalLinks, func(target string) bool {
				return linkTargetID(target) == v
			})
		case FieldDate:
			return matchDateRange(note.Date, v)
		case FieldKey:
			value, ok := note.Frontmatter.Get(v)
			return ok && (f.Pattern == nil || f.Pattern.MatchString(value))
		}
		return false
	})
}

// Query selects the notes that match every Include filter and none of the
// Exclude filters. The zero Query matches every note.
type Query struct {
	Include []Filter
	Exclude []Filter
	// Columns are the fields to show: "id", "title" or any frontmatter key.
	// If empty, DefaultColumns apply.
	Columns []string
}

// QueryFlags defines the filter and column flags on fs. The returned function gives the
// resulting query and must be called after parsing.
func QueryFlags(fs *flag.FlagSet) func() (Query, error) {
	var q Query
	excluding := false
	var fieldFilter *Filter // set directly after -Fk, for -Fv to complete
	for _, ff := range filterFlags {
		fs.Func(ff.name, ff.usage, func(v string) error {
			f, err := NewFilter(ff.field, v)
			if err != nil {
				return err
			}
			filters := &q.Include
			if excluding {
				filters = &q.Exclude
			}
			*filters = append(*filters, f)
			fieldFilter = nil
			if f.Field == FieldKey {
				fieldFilter = &(*filters)[len(*filters)-1]
			}
			return nil
		})
	}
	fs.Func("Fv", "with -Fk directly before it: the field's value must match `regex`, ignoring case", func(v string) error {
		if fieldFilter == nil {
			return errors.New("must directly follow -Fk")
		}
		re, err := compilePattern(v)
		if err != nil {
			return err
		}
		fieldFilter.Pattern = re
		fieldFilter = nil
		return nil
	})
	fs.BoolFunc("X", "exclude: all filters after this flag must not match", func(string) error {
		excluding = true
		fieldFilter = nil
		return nil
	})
	fs.Func("c", "show only these `columns`: id, title or any frontmatter field (default id,title)", func(v string) error {
		columns := ParseTags(v)
		if len(columns) == 0 {
			return errors.New("no columns given")
		}
		q.Columns = append(q.Columns, columns...)
		fieldFilter = nil
		return nil
	})
	return func() (Query, error) {
		if excluding && len(q.Exclude) == 0 {
			return Query{}, errors.New("-X must be followed by the filters to exclude, such as -X -T tag")
		}
		return q, nil
	}
}

// ParseQuery parses a query written as command line flags, such as
// `-T todo/item -t "some title" -X -T todo/hidden -c id,tags`.
func ParseQuery(s string) (Query, error) {
	args, err := splitArgs(s)
	if err != nil {
		return Query{}, fmt.Errorf("parse query: %w", err)
	}
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	query := QueryFlags(fs)
	if err := fs.Parse(args); err != nil {
		// Not wrapped, as callers treat flag.ErrHelp as a request for help.
		return Query{}, fmt.Errorf("parse query: %v", err)
	}
	q, err := query()
	if err != nil {
		return Query{}, fmt.Errorf("parse query: %w", err)
	}
	if fs.NArg() > 0 {
		return Query{}, fmt.Errorf("parse query: unexpected %q, filters need a flag such as -T", fs.Arg(0))
	}
	return q, nil
}

// splitArgs splits s into arguments like a shell does, supporting single and
// double quotes but no escapes.
func splitArgs(s string) ([]string, error) {
	var args []string
	var arg strings.Builder
	var quote rune
	inArg := false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			arg.WriteRune(r)
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case unicode.IsSpace(r):
			if inArg {
				args = append(args, arg.String())
				arg.Reset()
				inArg = false
			}
		default:
			arg.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("missing closing %c", quote)
	}
	if inArg {
		args = append(args, arg.String())
	}
	return args, nil
}

// quoteArg quotes s, if needed, for splitArgs and shells.
func quoteArg(s string) string {
	const safe = "/,.:_-+@%"
	if !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(safe, r)
	}) {
		return s
	}
	if !strings.ContainsAny(s, "\"$`\\!") { // special within double quotes in shells
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// IsEmpty reports whether q has no filters.
func (q Query) IsEmpty() bool {
	return len(q.Include) == 0 && len(q.Exclude) == 0
}

// String returns q in the syntax accepted by ParseQuery.
func (q Query) String() string {
	var terms []string
	for _, f := range q.Include {
		terms = append(terms, f.String())
	}
	if len(q.Exclude) > 0 {
		terms = append(terms, "-X")
	}
	for _, f := range q.Exclude {
		terms = append(terms, f.String())
	}
	if len(q.Columns) > 0 {
		terms = append(terms, "-c "+quoteArg(strings.Join(q.Columns, ",")))
	}
	return strings.Join(terms, " ")
}

// Match reports whether note satisfies q.
func (q Query) Match(note *Note) bool {
	matches := func(f Filter) bool { return f.Match(note) }
	for _, f := range q.Include {
		if !matches(f) {
			return false
		}
	}
	return !slices.ContainsFunc(q.Exclude, matches)
}

// SearchResult is a note matched by a search.
type SearchResult struct {
	ID          string
	Title       string
	Filename    string
	Tags        []string
	Frontmatter *Frontmatter
}

// SavedSearch is a search defined in the frontmatter of a note.
type SavedSearch struct {
	// Name is the slug of the note title. Names are not necessarily unique.
	Name     string
	NoteID   string
	Filename string
	Query    Query
}

// dirName returns the name of the symlink directory under notes/by/search/.
func (s SavedSearch) dirName() string {
	return strings.TrimSuffix(s.Filename, ".md")
}

// Search returns the notes matching q, newest ID first.
func Search(baseDir string, q Query) ([]SearchResult, []ScanError, error) {
	files, errs, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil {
		return nil, nil, fmt.Errorf("search: %w", err)
	}
	return searchFiles(files, q, ""), errs, nil
}

// RunSavedSearch runs the saved search with the given name or note ID. It fails
// if several searches have that name.
func RunSavedSearch(baseDir, name string) (*SavedSearch, []SearchResult, []ScanError, error) {
	files, errs, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("saved search: %w", err)
	}
	searches, searchErrs := savedSearches(files)
	errs = append(errs, searchErrs...)
	searches = slices.DeleteFunc(searches, func(s SavedSearch) bool {
		return s.Name != name && s.NoteID != linkTargetID(name)
	})
	switch len(searches) {
	case 0:
		return nil, nil, errs, fmt.Errorf("no valid saved search named %q", name)
	case 1:
		s := &searches[0]
		return s, searchFiles(files, s.Query, s.Filename), errs, nil
	}
	var b strings.Builder
	for _, s := range searches {
		b.WriteString("\n  " + s.dirName())
	}
	return nil, nil, errs, fmt.Errorf("multiple saved searches named %q, use an ID instead:%s", name, b.String())
}

// SaveSearch creates a note that defines a saved search, including its current
// results and symlinks. Later changes are picked up by a rebuild.
func SaveSearch(baseDir, title string, q Query) (*Note, error) {
	if slugify(title) == "" {
		return nil, errors.New("save search: title must contain letters or digits")
	}
	if q.IsEmpty() {
		return nil, errors.New("save search: empty query")
	}

	files, _, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("save search: %w", err)
	}
	opts := PrepareOptions{
		Title:            title,
		ExtraFrontmatter: []FrontmatterField{{Key: searchKey, Value: q.String()}},
	}
	block := MarkdownTable(searchFiles(files, q, ""), q.Columns)
	body := strings.NewReader("\n" + searchBlockBegin + "\n" + block + searchBlockEnd + "\n")
	note, _, err := CreateNote(baseDir, body, opts, false)
	if err != nil {
		return nil, fmt.Errorf("save search: %w", err)
	}
	if err := createSearchLinks(baseDir, files, SavedSearch{Filename: NoteFilename(note.ID, note.Slug), Query: q}); err != nil {
		return nil, fmt.Errorf("save search: %w", err)
	}
	return note, nil
}

// UpdateSearchNotes regenerates the result blocks of all search notes and
// returns the filenames of the notes that changed. With dryRun, nothing is
// written. Notes without block markers are left alone.
func UpdateSearchNotes(baseDir string, dryRun bool) ([]string, []ScanError, error) {
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	files, _, err := readNoteFiles(idDir)
	if err != nil {
		return nil, nil, fmt.Errorf("update search notes: %w", err)
	}

	var updated []string
	var errs []ScanError
	searches, _ := savedSearches(files)
	for _, s := range searches {
		path := filepath.Join(idDir, s.Filename)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("update search notes: %w", err)
		}

		results := searchFiles(files, s.Query, s.Filename)
		block := MarkdownTable(results, s.Query.Columns)

		// The raw file is edited, rather than the parsed note, to leave
		// everything outside the block byte for byte intact.
		content, err := replaceSearchBlock(string(data), block)
		if err != nil {
			errs = append(errs, ScanError{Filename: s.Filename, Message: err.Error()})
			continue
		}
		if content == string(data) {
			continue
		}
		if !dryRun {
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return nil, nil, fmt.Errorf("update search notes: %w", err)
			}
		}
		updated = append(updated, s.Filename)
	}
	return updated, errs, nil
}

// rebuildSearchLinks recreates notes/by/search/ from the saved searches in files.
func rebuildSearchLinks(baseDir string, files []noteFile) error {
	if err := os.RemoveAll(filepath.Join(baseDir, "notes", "by", "search")); err != nil {
		return fmt.Errorf("rebuild search links: %w", err)
	}

	searches, _ := savedSearches(files)
	for _, s := range searches {
		if err := createSearchLinks(baseDir, files, s); err != nil {
			return fmt.Errorf("rebuild search links: %w", err)
		}
	}
	return nil
}

// createSearchLinks recreates the symlink directory of a single saved search.
func createSearchLinks(baseDir string, files []noteFile, s SavedSearch) error {
	dir := filepath.Join("notes", "by", "search", s.dirName())
	if err := os.RemoveAll(filepath.Join(baseDir, dir)); err != nil {
		return err
	}
	// Created explicitly so that searches without results exist too.
	if err := os.MkdirAll(filepath.Join(baseDir, dir), 0o755); err != nil {
		return err
	}
	var plan Plan
	for _, r := range searchFiles(files, s.Query, s.Filename) {
		plan.Links = append(plan.Links, Link{
			Path:   filepath.Join(dir, r.Filename),
			Target: filepath.Join("..", "..", "id", r.Filename),
		})
	}
	return plan.CreateLinks(baseDir)
}

// searchFiles returns the files matching q, newest ID first, leaving out the
// file named exclude.
func searchFiles(files []noteFile, q Query, exclude string) []SearchResult {
	var results []SearchResult
	for i := range files {
		nf := &files[i]
		if nf.Filename == exclude || !q.Match(&nf.Note) {
			continue
		}
		results = append(results, SearchResult{
			ID:          nf.ID,
			Title:       nf.Title,
			Filename:    nf.Filename,
			Tags:        nf.Tags,
			Frontmatter: nf.Frontmatter,
		})
	}
	slices.SortFunc(results, func(a, b SearchResult) int {
		return cmp.Or(compareIDs(b.ID, a.ID), strings.Compare(a.Filename, b.Filename))
	})
	return results
}

// savedSearches returns the valid saved searches in files, oldest ID first.
// Invalid searches are reported.
func savedSearches(files []noteFile) ([]SavedSearch, []ScanError) {
	var searches []SavedSearch
	var errs []ScanError
	for i := range files {
		nf := &files[i]
		if _, ok := nf.Frontmatter.Get(searchKey); !ok {
			continue
		}
		s, err := parseSavedSearch(&nf.Note)
		if err != nil {
			errs = append(errs, ScanError{Filename: nf.Filename, Message: err.Error()})
			continue
		}
		s.Name = nf.Slug
		s.Filename = nf.Filename
		searches = append(searches, s)
	}
	slices.SortFunc(searches, func(a, b SavedSearch) int {
		return cmp.Or(compareIDs(a.NoteID, b.NoteID), strings.Compare(a.Filename, b.Filename))
	})
	return searches, errs
}

// parseSavedSearch reads the search settings from the frontmatter of note.
func parseSavedSearch(note *Note) (SavedSearch, error) {
	raw, _ := note.Frontmatter.Get(searchKey)
	q, err := ParseQuery(raw)
	if err != nil {
		return SavedSearch{}, err
	}
	if q.IsEmpty() {
		return SavedSearch{}, fmt.Errorf("empty %q query", searchKey)
	}
	return SavedSearch{
		NoteID: note.ID,
		Query:  q,
	}, nil
}

// compareIDs orders note IDs by date and then numerically by sequence number.
// Names that are not IDs sort first.
func compareIDs(a, b string) int {
	ma, mb := reIDPrefix.FindStringSubmatch(a), reIDPrefix.FindStringSubmatch(b)
	switch {
	case ma == nil && mb == nil:
		return strings.Compare(a, b)
	case ma == nil:
		return -1
	case mb == nil:
		return 1
	}
	na, _ := strconv.Atoi(ma[2])
	nb, _ := strconv.Atoi(mb[2])
	return cmp.Or(strings.Compare(ma[1], mb[1]), cmp.Compare(na, nb))
}

// Column returns the value of a query column on a single line without tabs.
func (r SearchResult) Column(name string) string {
	switch name {
	case "id":
		return r.ID
	case "title":
		return oneLine(r.Title)
	}
	v, _ := r.Frontmatter.Get(name)
	return oneLine(v)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// MarkdownTable renders results as a markdown table, with IDs as wiki-links.
func MarkdownTable(results []SearchResult, columns []string) string {
	if len(columns) == 0 {
		columns = DefaultColumns
	}
	var b strings.Builder
	row := func(cell func(column string) string) {
		b.WriteString("|")
		for _, c := range columns {
			b.WriteString(" " + strings.ReplaceAll(cell(c), "|", `\|`) + " |")
		}
		b.WriteString("\n")
	}

	row(func(column string) string { return column })
	b.WriteString(strings.Repeat("|---", len(columns)) + "|\n")
	for _, r := range results {
		row(func(column string) string {
			if column == "id" {
				return "[[" + r.ID + "]]"
			}
			return r.Column(column)
		})
	}
	return b.String()
}

// replaceSearchBlock replaces the text between the block markers in content.
// Content without markers is returned unchanged.
func replaceSearchBlock(content, block string) (string, error) {
	begin, end := -1, -1 // offsets of the text between the markers
	offset := 0
	for line := range strings.Lines(content) {
		switch strings.TrimSpace(line) {
		case searchBlockBegin:
			if begin >= 0 {
				return "", fmt.Errorf("multiple %s markers", searchBlockBegin)
			}
			begin = offset + len(line)
		case searchBlockEnd:
			if begin < 0 || end >= 0 {
				return "", fmt.Errorf("unexpected %s marker", searchBlockEnd)
			}
			end = offset
		}
		offset += len(line)
	}
	if begin < 0 {
		return content, nil
	}
	if end < 0 {
		return "", fmt.Errorf("missing %s marker", searchBlockEnd)
	}
	return content[:begin] + block + content[end:], nil
}
