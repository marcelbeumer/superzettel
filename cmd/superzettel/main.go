package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/marcelbeumer/superzettel"
)

const usage = `Usage: superzettel <command> [flags]

Commands:
  new        Create a new note
  folder     Create a new folder for file storage
  rebuild    Scan notes, report issues, rename files, rebuild symlinks
             Use -r for reverse rebuild: sync tags from filesystem into notes
  search     Search notes by tag, title, date and more; save and run searches
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(1)
	}

	var err error
	switch os.Args[1] {
	case "new":
		err = runNew(os.Args[2:])
	case "folder":
		err = runFolder(os.Args[2:])
	case "rebuild":
		err = runRebuild(os.Args[2:])
	case "search":
		err = runSearch(os.Args[2:], os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		fmt.Fprint(os.Stderr, usage)
		os.Exit(1)
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func runNew(args []string) error {
	readStdin := false
	var flagArgs []string
	for _, a := range args {
		if a == "-" {
			readStdin = true
		} else {
			flagArgs = append(flagArgs, a)
		}
	}

	fs := flag.NewFlagSet("new", flag.ContinueOnError)

	title := fs.String("t", "", "set title")
	var tags stringSliceFlag
	file := fs.String("f", "", "read note from file")
	var extraKeys stringSliceFlag
	var extraValues stringSliceFlag
	fs.Var(&tags, "T", "add tags (repeatable; comma or space separated)")
	fs.Var(&extraKeys, "Fk", "set custom frontmatter key (repeatable; pair with -Fv)")
	fs.Var(&extraValues, "Fv", "set custom frontmatter value (repeatable; pair with -Fk)")
	dryRun := fs.Bool("n", false, "dry run: print prepared note and plan, don't write")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Usage: superzettel new [flags] [-]

Create a new note. Writes the note to notes/by/id/ and creates symlinks
under notes/by/tags/.

Input sources (at most one):
  -           read from stdin
  -f file     read from file
  (none)      start with an empty note

Flags:
`)
		fs.PrintDefaults()
	}

	if err := fs.Parse(flagArgs); err != nil {
		return err
	}

	if readStdin && *file != "" {
		return fmt.Errorf("cannot use both stdin (-) and -f")
	}
	if len(extraKeys) != len(extraValues) {
		return fmt.Errorf("-Fk and -Fv must be provided in equal counts")
	}

	allTags := make([]string, 0)
	for _, t := range tags {
		allTags = append(allTags, superzettel.ParseTags(t)...)
	}
	extraFM := make([]superzettel.FrontmatterField, len(extraKeys))
	for i := range extraKeys {
		extraFM[i] = superzettel.FrontmatterField{Key: extraKeys[i], Value: extraValues[i]}
	}

	var r io.Reader
	switch {
	case readStdin:
		r = os.Stdin
	case *file != "":
		f, err := os.Open(*file)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}

	var setTitle bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "t" {
			setTitle = true
		}
	})

	opts := superzettel.PrepareOptions{
		Tags:             allTags,
		ExtraFrontmatter: extraFM,
	}
	if setTitle {
		opts.Title = *title
	}

	baseDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	note, plan, err := superzettel.CreateNote(baseDir, r, opts, *dryRun)
	if err != nil {
		return err
	}

	filename := superzettel.NoteFilename(note.ID, note.Slug)
	writePath := filepath.Join("notes", "by", "id", filename)

	if *dryRun {
		if _, err := fmt.Fprint(os.Stdout, note.Markdown()); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "write: %s\n", writePath)
		fmt.Fprint(os.Stderr, plan.String())
		return nil
	}

	fmt.Fprintln(os.Stdout, filepath.Join(baseDir, writePath))
	return nil
}

func runFolder(args []string) error {
	fs := flag.NewFlagSet("folder", flag.ContinueOnError)
	title := fs.String("t", "", "set title (optional)")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Usage: superzettel folder [flags]

Create a new folder under files/ for file storage. The folder name follows
the same ID format as notes: yyyymmdd-N-slug.

Flags:
`)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	baseDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	path, err := superzettel.CreateFolder(baseDir, *title, time.Now)
	if err != nil {
		return err
	}

	fmt.Fprintln(os.Stdout, path)
	return nil
}

func runRebuild(args []string) error {
	fs := flag.NewFlagSet("rebuild", flag.ContinueOnError)
	reverse := fs.Bool("r", false, "reverse rebuild: sync tags from filesystem into note files")
	confirm := fs.Bool("y", false, "skip confirmation prompts")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Usage: superzettel rebuild [-y] [-r]

Scan notes/by/id/, report broken links and filename mismatches,
rename files, and rebuild symlink structures.

With -r, scan tags from the symlink structure and update
note frontmatter to match, replacing the normal rebuild flow.

Flags:
`)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	baseDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	if *reverse {
		return runReverseRebuild(baseDir, *confirm)
	}

	idDir := filepath.Join(baseDir, "notes", "by", "id")

	report, err := superzettel.ScanNotes(baseDir)
	if err != nil {
		return err
	}

	fmt.Fprint(os.Stderr, report.String())

	if len(report.Renames) > 0 {
		if !*confirm && !promptYN("Perform renames?") {
			fmt.Fprintln(os.Stderr, "Skipping renames.")
		} else {
			if err := superzettel.ExecuteRenames(idDir, report.Renames); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Renamed %d file(s).\n", len(report.Renames))
		}
	}

	if err := updateSearchNotes(baseDir, *confirm); err != nil {
		return err
	}

	if !*confirm && !promptYN("Rebuild symlinks?") {
		fmt.Fprintln(os.Stderr, "Skipping symlink rebuild.")
		return nil
	}

	if err := superzettel.RebuildSymlinks(baseDir); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Symlinks rebuilt.")

	return nil
}

func runReverseRebuild(baseDir string, confirm bool) error {
	report, err := superzettel.ReverseRebuild(baseDir)
	if err != nil {
		return err
	}

	fmt.Fprint(os.Stderr, report.String())

	if len(report.Changes) == 0 {
		return nil
	}

	if !confirm && !promptYN("Apply tag changes?") {
		fmt.Fprintln(os.Stderr, "Skipping tag changes.")
		return nil
	}

	if err := superzettel.ExecuteReverseRebuild(baseDir, report.Changes); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Updated %d note(s).\n", len(report.Changes))

	return updateSearchNotes(baseDir, confirm)
}

// updateSearchNotes refreshes the generated result blocks of search notes,
// asking first unless confirm is set.
func updateSearchNotes(baseDir string, confirm bool) error {
	stale, errs, err := superzettel.UpdateSearchNotes(baseDir, true)
	if err != nil {
		return err
	}
	printScanErrors(errs)
	if len(stale) == 0 {
		return nil
	}

	fmt.Fprintf(os.Stderr, "Outdated search results (%d):\n", len(stale))
	for _, name := range stale {
		fmt.Fprintf(os.Stderr, "  %s\n", name)
	}
	if !confirm && !promptYN("Update search results in notes?") {
		fmt.Fprintln(os.Stderr, "Skipping search results.")
		return nil
	}

	updated, _, err := superzettel.UpdateSearchNotes(baseDir, false)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Updated search results in %d note(s).\n", len(updated))
	return nil
}

func printScanErrors(errs []superzettel.ScanError) {
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "warning: %s: %s\n", e.Filename, e.Message)
	}
}

func runSearch(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)

	parsedQuery := superzettel.QueryFlags(fs)
	save := fs.String("s", "", "save the search as a note with this title")
	asMarkdown := fs.Bool("md", false, "print a markdown table")
	asJSON := fs.Bool("json", false, "print JSON, including all frontmatter")
	asTSV := fs.Bool("tsv", false, "print tab separated columns without a header, for use in pipes")
	asFiles := fs.Bool("files", false, "print only file paths, one per line")

	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `Usage: superzettel search [flags] [name]

Search notes, or run the saved search with the given name or ID.

The filters -T, -t, -d, -i, -L and -Fk can be repeated and combined. All must
match. Filters after -X exclude notes instead: a note matching any of them is
left out. For alternatives within one filter, use commas or, in a regex, "|".

  superzettel search -T todo/item -T todo/status/doing,todo/status/new -X -T todo/hidden
  superzettel search -T bookmark -X -t draft -T archive
  superzettel search -T bookmark -d 2026-03..2026-05
  superzettel search -Fk status -Fv '^(new|doing)$'

Flags:
`)
		fs.PrintDefaults()
	}

	names, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}

	saving := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "s" {
			saving = true
		}
	})
	formats := 0
	for _, set := range []bool{*asMarkdown, *asJSON, *asTSV, *asFiles} {
		if set {
			formats++
		}
	}

	query, err := parsedQuery()
	if err != nil {
		return err
	}

	switch {
	case len(names) > 1:
		return fmt.Errorf("expected one saved search name, got: %s", strings.Join(names, " "))
	case len(names) == 1 && (saving || !query.IsEmpty()):
		return fmt.Errorf("cannot combine the saved search name %q with -s or filters", names[0])
	case formats > 1:
		return fmt.Errorf("use only one of -md, -json, -tsv and -files")
	case saving && formats > 0:
		return fmt.Errorf("cannot combine -s with -md, -json, -tsv or -files")
	}

	baseDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	if saving {
		note, err := superzettel.SaveSearch(baseDir, *save, query)
		if err != nil {
			return err
		}
		filename := superzettel.NoteFilename(note.ID, note.Slug)
		_, err = fmt.Fprintln(w, filepath.Join(baseDir, "notes", "by", "id", filename))
		return err
	}

	columns := query.Columns
	var results []superzettel.SearchResult
	var errs []superzettel.ScanError
	if len(names) == 1 {
		var saved *superzettel.SavedSearch
		saved, results, errs, err = superzettel.RunSavedSearch(baseDir, names[0])
		if saved != nil && len(columns) == 0 {
			columns = saved.Query.Columns
		}
	} else {
		results, errs, err = superzettel.Search(baseDir, query)
	}
	printScanErrors(errs)
	if err != nil {
		return err
	}

	if len(columns) == 0 {
		columns = superzettel.DefaultColumns
	}

	switch {
	case *asJSON:
		return writeJSON(w, results)
	case *asTSV:
		return writeTSV(w, results, columns)
	case *asFiles:
		for _, r := range results {
			if _, err := fmt.Fprintln(w, notePath(r)); err != nil {
				return err
			}
		}
		return nil
	case *asMarkdown:
		_, err := fmt.Fprint(w, superzettel.MarkdownTable(results, columns))
		return err
	default:
		return writeTable(w, results, columns)
	}
}

// notePath returns the path of a result relative to the working directory.
func notePath(r superzettel.SearchResult) string {
	return filepath.Join("notes", "by", "id", r.Filename)
}

// parseInterspersed parses args with fs and returns the arguments that aren't
// flags. Unlike fs.Parse, it accepts flags after those arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return rest, nil
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func writeTable(w io.Writer, results []superzettel.SearchResult, columns []string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.ToUpper(strings.Join(columns, "\t")))
	if err := writeTSV(tw, results, columns); err != nil {
		return err
	}
	return tw.Flush()
}

// writeTSV writes one line per result with tab separated columns.
func writeTSV(w io.Writer, results []superzettel.SearchResult, columns []string) error {
	for _, r := range results {
		cells := make([]string, len(columns))
		for i, c := range columns {
			cells[i] = r.Column(c)
		}
		if _, err := fmt.Fprintln(w, strings.Join(cells, "\t")); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(w io.Writer, results []superzettel.SearchResult) error {
	type item struct {
		ID          string         `json:"id"`
		Title       string         `json:"title"`
		Path        string         `json:"path"`
		Tags        []string       `json:"tags"`
		Frontmatter map[string]any `json:"frontmatter"`
	}
	items := make([]item, 0, len(results))
	for _, r := range results {
		items = append(items, item{
			ID:          r.ID,
			Title:       r.Title,
			Path:        notePath(r),
			Tags:        append([]string{}, r.Tags...),
			Frontmatter: r.Frontmatter.Values(),
		})
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(items)
}

var stdinScanner = bufio.NewScanner(os.Stdin)

func promptYN(question string) bool {
	fmt.Fprintf(os.Stderr, "%s [y/N] ", question)
	if !stdinScanner.Scan() {
		return false
	}
	ans := strings.TrimSpace(strings.ToLower(stdinScanner.Text()))
	return ans == "y" || ans == "yes"
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}
