package gonotes

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Frontmatter keys that turn a note into a saved search.
const (
	searchKey        = "search"
	searchColumnsKey = "search-columns"
	searchFormatKey  = "search-format"
)

// Marker lines delimiting the generated result block in a search note.
const (
	searchBlockBegin = "<!-- search:begin -->"
	searchBlockEnd   = "<!-- search:end -->"
)

// Query selects notes by tag. Tags match hierarchically: "todo" matches both
// "todo" and "todo/item". The zero Query matches every note.
type Query struct {
	// Include holds groups of tags. A note must match at least one tag of
	// every group.
	Include [][]string
	// Exclude holds tags of which a note must match none.
	Exclude []string
}

// ParseQuery parses a query string such as "todo/item a,b -todo/hidden".
// Spaces mean AND, commas mean OR and a leading dash excludes.
func ParseQuery(s string) (Query, error) {
	var q Query
	for _, term := range strings.Fields(s) {
		list, exclude := strings.CutPrefix(term, "-")
		tags := strings.Split(list, ",")
		for i, tag := range tags {
			tags[i] = strings.Trim(tag, "/")
			if tags[i] == "" {
				return Query{}, fmt.Errorf("parse query: empty tag in %q (no spaces around commas)", term)
			}
		}
		if exclude {
			q.Exclude = append(q.Exclude, tags...)
		} else {
			q.Include = append(q.Include, tags)
		}
	}
	return q, nil
}

// IsEmpty reports whether q has no conditions.
func (q Query) IsEmpty() bool {
	return len(q.Include) == 0 && len(q.Exclude) == 0
}

// String returns q in the syntax accepted by ParseQuery.
func (q Query) String() string {
	var terms []string
	for _, group := range q.Include {
		terms = append(terms, strings.Join(group, ","))
	}
	for _, tag := range q.Exclude {
		terms = append(terms, "-"+tag)
	}
	return strings.Join(terms, " ")
}

// Match reports whether a note with the given tags satisfies q.
func (q Query) Match(tags []string) bool {
	has := func(want string) bool {
		return slices.ContainsFunc(tags, func(tag string) bool {
			return tag == want || strings.HasPrefix(tag, want+"/")
		})
	}
	for _, group := range q.Include {
		if !slices.ContainsFunc(group, has) {
			return false
		}
	}
	return !slices.ContainsFunc(q.Exclude, has)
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
	// Name is the directory name under notes/by/search/: the slug of the
	// note title, or the note ID for untitled notes.
	Name     string
	NoteID   string
	Filename string
	Query    Query
	Columns  []string
	Format   string
}

// Search returns the notes matching q, newest ID first.
func Search(baseDir string, q Query) ([]SearchResult, []ScanError, error) {
	files, errs, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil {
		return nil, nil, fmt.Errorf("search: %w", err)
	}
	return searchFiles(files, q, ""), errs, nil
}

// RunSavedSearch runs the saved search with the given name.
func RunSavedSearch(baseDir, name string) (*SavedSearch, []SearchResult, []ScanError, error) {
	files, errs, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("saved search: %w", err)
	}
	searches, searchErrs := savedSearches(files)
	errs = append(errs, searchErrs...)
	for i := range searches {
		if s := &searches[i]; s.Name == name {
			return s, searchFiles(files, s.Query, s.Filename), errs, nil
		}
	}
	return nil, nil, errs, fmt.Errorf("no valid saved search named %q", name)
}

// SaveSearch creates a note that defines a saved search, including its current
// results and symlinks. Later changes are picked up by a rebuild.
func SaveSearch(baseDir, title string, q Query, columns []string) (*Note, error) {
	name := slugify(title)
	if name == "" {
		return nil, errors.New("save search: title must contain letters or digits")
	}
	if q.IsEmpty() {
		return nil, errors.New("save search: empty query")
	}

	files, _, err := readNoteFiles(filepath.Join(baseDir, "notes", "by", "id"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("save search: %w", err)
	}
	for i := range files {
		if _, ok := files[i].Frontmatter.Get(searchKey); ok && searchName(&files[i]) == name {
			return nil, fmt.Errorf("save search: %q already exists in %s", name, files[i].Filename)
		}
	}

	opts := PrepareOptions{
		Title:            title,
		ExtraFrontmatter: []FrontmatterField{{Key: searchKey, Value: q.String()}},
	}
	if len(columns) > 0 {
		opts.ExtraFrontmatter = append(opts.ExtraFrontmatter,
			FrontmatterField{Key: searchColumnsKey, Value: FormatTags(columns)})
	}
	block := MarkdownTable(searchFiles(files, q, ""), columns)
	body := strings.NewReader("\n" + searchBlockBegin + "\n" + block + searchBlockEnd + "\n")
	note, _, err := CreateNote(baseDir, body, opts, false)
	if err != nil {
		return nil, fmt.Errorf("save search: %w", err)
	}
	if err := createSearchLinks(baseDir, files, SavedSearch{Name: name, Query: q}); err != nil {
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
		block := MarkdownTable(results, s.Columns)
		if s.Format == "list" {
			block = MarkdownList(results, s.Columns)
		}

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
	dir := filepath.Join("notes", "by", "search", s.Name)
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
		if nf.Filename == exclude || !q.Match(nf.Tags) {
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
// When names collide the oldest note wins and the others are reported.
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
		s.Name = searchName(nf)
		s.Filename = nf.Filename
		searches = append(searches, s)
	}
	slices.SortFunc(searches, func(a, b SavedSearch) int {
		return cmp.Or(compareIDs(a.NoteID, b.NoteID), strings.Compare(a.Filename, b.Filename))
	})

	owners := make(map[string]string, len(searches))
	searches = slices.DeleteFunc(searches, func(s SavedSearch) bool {
		if owner, ok := owners[s.Name]; ok {
			errs = append(errs, ScanError{
				Filename: s.Filename,
				Message:  fmt.Sprintf("duplicate search name %q, already used by %s", s.Name, owner),
			})
			return true
		}
		owners[s.Name] = s.Filename
		return false
	})
	return searches, errs
}

func searchName(nf *noteFile) string {
	return cmp.Or(nf.Slug, nf.ID)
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
	columns, _ := note.Frontmatter.Get(searchColumnsKey)
	format, _ := note.Frontmatter.Get(searchFormatKey)
	format = cmp.Or(format, "table")
	if format != "table" && format != "list" {
		return SavedSearch{}, fmt.Errorf("invalid %s %q, want table or list", searchFormatKey, format)
	}
	return SavedSearch{
		NoteID:  note.ID,
		Query:   q,
		Columns: ParseTags(columns),
		Format:  format,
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

// Column returns the frontmatter value for key on a single line.
func (r SearchResult) Column(key string) string {
	v, _ := r.Frontmatter.Get(key)
	return oneLine(v)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// MarkdownTable renders results as a markdown table with wiki-links.
func MarkdownTable(results []SearchResult, columns []string) string {
	var b strings.Builder
	row := func(cells []string) {
		for i, c := range cells {
			cells[i] = strings.ReplaceAll(c, "|", `\|`)
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}

	row(append([]string{"Note"}, columns...))
	b.WriteString(strings.Repeat("|---", len(columns)+1) + "|\n")
	for _, r := range results {
		cells := []string{noteRef(r)}
		for _, c := range columns {
			cells = append(cells, r.Column(c))
		}
		row(cells)
	}
	return b.String()
}

// MarkdownList renders results as a markdown bullet list with wiki-links.
func MarkdownList(results []SearchResult, columns []string) string {
	var b strings.Builder
	for _, r := range results {
		b.WriteString("- " + noteRef(r))
		var extra []string
		for _, c := range columns {
			if v := r.Column(c); v != "" {
				extra = append(extra, c+": "+v)
			}
		}
		if len(extra) > 0 {
			b.WriteString(" (" + strings.Join(extra, "; ") + ")")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func noteRef(r SearchResult) string {
	return strings.TrimSpace("[[" + r.ID + "]] " + oneLine(r.Title))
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
