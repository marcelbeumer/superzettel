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

// Columns shown for queries that don't set any.
var (
	DefaultColumns     = []string{"id", "title"}
	DefaultListColumns = []string{"id", "title", "query"}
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
	// List selects the searches embedded in notes instead of notes. It has no
	// filters.
	List    bool
	Include []Filter
	Exclude []Filter
	// Columns are the fields to show: "id", "title", any frontmatter key, or
	// "tags/" and a tag to show only the parts of tags below that tag.
	// With List also "query". Each can be followed by "=" and a default to use
	// for empty values, such as "tags/todo/priority=p4". See VisibleColumns for the defaults.
	Columns []string
	// Sort orders the results. Results that are equal by it, or all if it is
	// empty, have the newest ID first.
	Sort []SortKey
}

// SortKey is a column to sort by, which doesn't have to be shown. If it has no
// default for empty values, that of the same column in Query.Columns applies.
type SortKey struct {
	Column string
	// Order holds the values that sort before all others, in that order. Case is
	// ignored.
	Order []string
	Desc  bool // reverses the whole order, including that of Order
}

// parseSortOrder parses a comma separated list of values.
func parseSortOrder(s string) ([]string, error) {
	var order []string
	for v := range strings.SplitSeq(s, ",") {
		if v = oneLine(v); v != "" {
			order = append(order, v)
		}
	}
	if len(order) == 0 {
		return nil, errors.New("no values given")
	}
	return order, nil
}

// compare compares two results by k.
func (k SortKey) compare(a, b SearchResult) int {
	valueA, valueB := a.Column(k.Column), b.Column(k.Column)
	c := cmp.Or(cmp.Compare(k.rank(valueA), k.rank(valueB)), compareNatural(valueA, valueB))
	if k.Desc {
		return -c
	}
	return c
}

// rank returns the position of value in k.Order, or the position after the last
// one if it isn't listed.
func (k SortKey) rank(value string) int {
	i := slices.IndexFunc(k.Order, func(v string) bool { return strings.EqualFold(v, value) })
	if i < 0 {
		return len(k.Order)
	}
	return i
}

// parseSortKey parses a column optionally followed by a direction, such as
// "title", "date:desc" or "tags/todo/priority=p4:desc".
func parseSortKey(s string) (SortKey, error) {
	column, desc := strings.CutSuffix(s, ":desc")
	if !desc {
		column = strings.TrimSuffix(s, ":asc")
	}
	if column == "" || strings.HasPrefix(column, "-") {
		return SortKey{}, fmt.Errorf("invalid sort column %q", s)
	}
	if err := validateColumn(column); err != nil {
		return SortKey{}, err
	}
	if strings.Contains(column, ":") {
		return SortKey{}, fmt.Errorf("invalid sort direction in %q, want :asc or :desc", s)
	}
	return SortKey{Column: column, Desc: desc}, nil
}

// String returns k in the syntax accepted by parseSortKey, which leaves out Order.
func (k SortKey) String() string {
	if k.Desc {
		return k.Column + ":desc"
	}
	return k.Column
}

// sortKeys returns q.Sort, completed with the defaults of the shown columns.
func (q Query) sortKeys() []SortKey {
	keys := slices.Clone(q.Sort)
	for i, k := range keys {
		if strings.Contains(k.Column, "=") {
			continue
		}
		for _, c := range q.Columns {
			if name, _ := cutDefault(c); name == k.Column {
				keys[i].Column = c
				break
			}
		}
	}
	return keys
}

// VisibleColumns returns the columns to show, which are the default ones if q
// doesn't set any.
func (q Query) VisibleColumns() []string {
	switch {
	case len(q.Columns) > 0:
		return q.Columns
	case q.List:
		return DefaultListColumns
	}
	return DefaultColumns
}

// QueryFlags defines the filter and column flags on fs. The returned function gives the
// resulting query and must be called after parsing.
func QueryFlags(fs *flag.FlagSet) func() (Query, error) {
	var q Query
	excluding := false
	var fieldFilter *Filter // set directly after -Fk, for -Fv to complete
	sortColumns := 0        // number of columns in the -s directly before, for -so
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
			sortColumns = 0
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
		sortColumns = 0
		return nil
	})
	fs.BoolVar(&q.List, "l", false, "list the searches embedded in notes, instead of notes")
	fs.Func("c", "show only these `columns`: id, title, any frontmatter field, tags/todo/topic for the part of tags below todo/topic, and with -l also query; add =value to show that for empty cells (default id,title or id,title,query)", func(v string) error {
		columns := ParseTags(v)
		if len(columns) == 0 {
			return errors.New("no columns given")
		}
		for _, c := range columns {
			if err := validateColumn(c); err != nil {
				return err
			}
		}
		q.Columns = append(q.Columns, columns...)
		fieldFilter = nil
		sortColumns = 0
		return nil
	})
	fs.Func("s", "sort by these `columns`, which can be any that -c accepts, each optionally followed by =value for what empty cells sort as, and then :asc or :desc (date:desc,tags/todo/priority=p4)", func(v string) error {
		columns := ParseTags(v)
		if len(columns) == 0 {
			return errors.New("no columns given")
		}
		for _, c := range columns {
			key, err := parseSortKey(c)
			if err != nil {
				return err
			}
			q.Sort = append(q.Sort, key)
		}
		fieldFilter = nil
		sortColumns = len(columns)
		return nil
	})
	fs.Func("so", "with -s directly before it: sort these comma separated `values` of its columns before all others, in this order", func(v string) error {
		if sortColumns == 0 {
			return errors.New("must directly follow -s")
		}
		order, err := parseSortOrder(v)
		if err != nil {
			return err
		}
		for i := len(q.Sort) - sortColumns; i < len(q.Sort); i++ {
			q.Sort[i].Order = order
		}
		sortColumns = 0
		return nil
	})
	return func() (Query, error) {
		if excluding && len(q.Exclude) == 0 {
			return Query{}, errors.New("-X must be followed by the filters to exclude, such as -X -T tag")
		}
		if q.List && len(q.Include)+len(q.Exclude) > 0 {
			return Query{}, errors.New("cannot combine -l with filters")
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

// IsEmpty reports whether q has no filters and doesn't list searches.
func (q Query) IsEmpty() bool {
	return !q.List && len(q.Include) == 0 && len(q.Exclude) == 0
}

// String returns q in the syntax accepted by ParseQuery.
func (q Query) String() string {
	var terms []string
	if q.List {
		terms = append(terms, "-l")
	}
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
	for rest := q.Sort; len(rest) > 0; {
		// An order applies to all columns of the -s before it.
		order := rest[0].Order
		var keys []string
		for len(rest) > 0 && slices.Equal(rest[0].Order, order) {
			keys = append(keys, rest[0].String())
			rest = rest[1:]
		}
		terms = append(terms, "-s "+quoteArg(strings.Join(keys, ",")))
		if len(order) > 0 {
			terms = append(terms, "-so "+quoteArg(strings.Join(order, ",")))
		}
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

// SearchResult is a note matched by a search or, when listing the embedded
// searches, a search together with the note it is in.
type SearchResult struct {
	ID          string
	Title       string
	Filename    string
	Tags        []string
	Frontmatter *Frontmatter
	// Query is only set when listing the embedded searches.
	Query *Query
}

// Search returns the notes matching q, or the searches embedded in notes if q
// lists those. The newest ID comes first, unless q sorts differently.
func Search(baseDir string, q Query) ([]SearchResult, []ScanError, error) {
	files, errs, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil {
		return nil, nil, fmt.Errorf("search: %w", err)
	}
	results, searchErrs := runQuery(files, q, "")
	return results, append(errs, searchErrs...), nil
}

// runQuery returns the sorted results of q, leaving out the note in the file
// named exclude unless q lists searches. When listing, invalid searches are
// reported.
func runQuery(files []noteFile, q Query, exclude string) ([]SearchResult, []ScanError) {
	var results []SearchResult
	var errs []ScanError
	if q.List {
		results, errs = listSearches(files)
	} else {
		results = searchFiles(files, q, exclude)
	}
	keys := q.sortKeys()
	slices.SortStableFunc(results, func(a, b SearchResult) int {
		for _, k := range keys {
			if c := k.compare(a, b); c != 0 {
				return c
			}
		}
		return 0
	})
	return results, errs
}

// UpdateSearchNotes regenerates the results of all valid searches embedded in
// notes and returns the filenames of the notes that changed. With dryRun,
// nothing is written. ScanNotes reports the invalid searches.
func UpdateSearchNotes(baseDir string, dryRun bool) ([]string, error) {
	idDir := filepath.Join(baseDir, "notes", "by", "id")
	files, _, err := readNoteFiles(idDir)
	if err != nil {
		return nil, fmt.Errorf("update search notes: %w", err)
	}

	var updated []string
	for i := range files {
		nf := &files[i]
		if queries, _ := embeddedQueries(&nf.Note); len(queries) == 0 {
			continue
		}
		// The raw file is edited, rather than the parsed note, to leave
		// everything outside the results byte for byte intact.
		path := filepath.Join(idDir, nf.Filename)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("update search notes: %w", err)
		}
		content, err := replaceSearchResults(string(data), func(q Query) string {
			results, _ := runQuery(files, q, nf.Filename)
			return MarkdownTable(results, q.VisibleColumns())
		})
		if err != nil {
			return nil, fmt.Errorf("update search notes: %s: %w", nf.Filename, err)
		}
		if content == string(data) {
			continue
		}
		if !dryRun {
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return nil, fmt.Errorf("update search notes: %w", err)
			}
		}
		updated = append(updated, nf.Filename)
	}
	slices.SortFunc(updated, func(a, b string) int {
		return cmp.Or(compareIDs(a, b), strings.Compare(a, b))
	})
	return updated, nil
}

// listSearches returns the valid searches embedded in files, newest note first
// and then in the order of the note. Invalid searches are reported.
func listSearches(files []noteFile) ([]SearchResult, []ScanError) {
	var results []SearchResult
	var errs []ScanError
	for i := range files {
		queries, queryErrs := embeddedQueries(&files[i].Note)
		for _, err := range queryErrs {
			errs = append(errs, ScanError{Filename: files[i].Filename, Message: err.Error()})
		}
		for _, q := range queries {
			r := newSearchResult(&files[i])
			r.Query = &q
			results = append(results, r)
		}
	}
	sortResults(results)
	return results, errs
}

// embeddedQueries returns the searches in the body of note, and an error for
// each invalid one.
func embeddedQueries(note *Note) ([]Query, []error) {
	blocks, err := findSearchBlocks(note.Body)
	if err != nil {
		return nil, []error{err}
	}
	var queries []Query
	var errs []error
	for _, block := range blocks {
		q, err := parseBlockQuery(block.query)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		queries = append(queries, q)
	}
	return queries, errs
}

func newSearchResult(nf *noteFile) SearchResult {
	return SearchResult{
		ID:          nf.ID,
		Title:       nf.Title,
		Filename:    nf.Filename,
		Tags:        nf.Tags,
		Frontmatter: nf.Frontmatter,
	}
}

// sortResults orders results by newest ID first.
func sortResults(results []SearchResult) {
	slices.SortStableFunc(results, func(a, b SearchResult) int {
		return cmp.Or(compareIDs(b.ID, a.ID), strings.Compare(a.Filename, b.Filename))
	})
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
		results = append(results, newSearchResult(nf))
	}
	sortResults(results)
	return results
}

// compareNatural compares strings ignoring case, and with the numbers in them
// compared by value: "p2" sorts before "p10". The empty string sorts first.
func compareNatural(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		numA, restA := cutNumber(a)
		numB, restB := cutNumber(b)
		if numA != "" && numB != "" {
			numA, numB = strings.TrimLeft(numA, "0"), strings.TrimLeft(numB, "0")
			// Without leading zeros, a longer number is a larger one.
			if c := cmp.Or(cmp.Compare(len(numA), len(numB)), strings.Compare(numA, numB)); c != 0 {
				return c
			}
			a, b = restA, restB
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

// cutNumber splits s after the digits it starts with, if any.
func cutNumber(s string) (number, rest string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i], s[i:]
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

// tagColumn returns the tag of a column such as "tags/todo/topic".
func tagColumn(column string) (tag string, ok bool) {
	tag, ok = strings.CutPrefix(column, "tags/")
	return strings.Trim(tag, "/"), ok
}

// cutDefault splits a column such as "tags/todo/priority=p4" into its name and
// the default for empty values.
func cutDefault(column string) (name, value string) {
	name, value, _ = strings.Cut(column, "=")
	return name, value
}

func validateColumn(column string) error {
	name, value := cutDefault(column)
	if name == "" {
		return fmt.Errorf("missing name in column %q", column)
	}
	if value == "" && name != column {
		return fmt.Errorf("missing default after = in column %q", column)
	}
	if tag, ok := tagColumn(name); ok && tag == "" {
		return fmt.Errorf("missing tag in column %q, want for example tags/todo/topic", column)
	}
	// The former notation, which would silently give empty values.
	if tag, ok := strings.CutPrefix(column, "tags:"); ok {
		return fmt.Errorf("invalid column %q, use tags/%s", column, tag)
	}
	return nil
}

// ColumnHeader returns the text to show above a query column. For columns such
// as "tags/todo/topic" that is the last part of the tag.
func ColumnHeader(column string) string {
	name, _ := cutDefault(column)
	if tag, ok := tagColumn(name); ok {
		return tag[strings.LastIndex(tag, "/")+1:]
	}
	return name
}

// Column returns the value of a query column, or else its default, on a single
// line without tabs.
func (r SearchResult) Column(column string) string {
	name, value := cutDefault(column)
	return cmp.Or(r.value(name), value)
}

func (r SearchResult) value(name string) string {
	if name == "query" && r.Query != nil {
		return oneLine(r.Query.String())
	}
	switch name {
	case "id":
		return r.ID
	case "title":
		return oneLine(r.Title)
	}
	if tag, ok := tagColumn(name); ok {
		var below []string
		for _, t := range r.Tags {
			if rest, ok := strings.CutPrefix(t, tag+"/"); ok {
				below = append(below, rest)
			}
		}
		return FormatTags(below)
	}
	v, _ := r.Frontmatter.Get(name)
	return oneLine(v)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// MarkdownTable renders results as a markdown table, with IDs as wiki-links and
// queries as code.
func MarkdownTable(results []SearchResult, columns []string) string {
	var b strings.Builder
	row := func(cell func(column string) string) {
		b.WriteString("|")
		for _, c := range columns {
			b.WriteString(" " + strings.ReplaceAll(cell(c), "|", `\|`) + " |")
		}
		b.WriteString("\n")
	}

	row(ColumnHeader)
	b.WriteString(strings.Repeat("|---", len(columns)) + "|\n")
	for _, r := range results {
		row(func(column string) string {
			name, _ := cutDefault(column)
			if name == "id" {
				return "[[" + r.ID + "]]"
			}
			if name == "query" && r.Query != nil {
				return inlineCode(r.Column(column))
			}
			return r.Column(column)
		})
	}
	return b.String()
}

// inlineCode formats s as markdown code.
func inlineCode(s string) string {
	if !strings.Contains(s, "`") {
		return "`" + s + "`"
	}
	fence := "``"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	return fence + " " + s + " " + fence
}
