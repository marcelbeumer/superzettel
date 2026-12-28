# superzettel

A zettelkasten-like note-taking system backed by plain markdown files and symlinks.

## Install

```
go install github.com/marcelbeumer/superzettel/cmd/superzettel@latest
```

The name is long to avoid clashes with other tools. For daily use, consider an
alias in your shell configuration:

```
alias sz=superzettel
```

## Note format

Notes are markdown files with optional YAML frontmatter. No fields are mandatory.

```
---
title: My Note
date: 2026-03-28 14:30:00
tags: programming/go, tools
---

Body text with [[20260328-2]] wiki-style internal links.
```

Recognized frontmatter fields:

- **title** -- used for the filename slug and symlinks
- **date** -- used by `search -d`, in the format `yyyy-mm-dd hh:mm:ss`
- **tags** -- comma- or space-separated, may be hierarchical (`foo/bar`); used for `notes/by/tags/` symlinks
- **ignore-links** -- comma-separated glob patterns; matching `[[link]]` targets
  are excluded from broken-link checking during `rebuild`. Patterns use
  `filepath.Match` syntax (`*` matches within a single path segment, `?` matches
  one character). Example: `ignore-links: 20260403-99, drafts/*`
- **search** -- turns the note into a saved search, see [Saved searches](#saved-searches)

All other frontmatter fields are preserved but ignored.

## ID format

IDs follow the format `yyyymmdd-N` (e.g. `20260328-1`). The date prefix groups
notes by day; the number is sequential but allows gaps. Once assigned, an ID
never changes and no date information is inferred from it.

## Directory structure

Source of truth is `notes/by/id/`. Symlinks are derived from frontmatter:

```
notes/by/id/20260328-1-my-note.md                   # the actual file
notes/by/tags/programming/go/20260328-1-my-note.md  # symlink
notes/by/search/20260328-2-go-notes/20260328-1-my-note.md  # symlink (saved search)
```

Files are stored in `files/` using ID-based folder names:

```
files/20260403-1-contract-pdfs/doc1.pdf
files/20260403-1-contract-pdfs/doc2.pdf
```

## Usage

```
superzettel <command> [flags]

Commands:
  new        Create a new note
  folder     Create a new folder for file storage
  rebuild    Scan notes, report issues, rename files, rebuild symlinks
             Use -r for reverse rebuild: sync tags from filesystem into notes
  search     Search notes by tag, title, date and more; save and run searches
```

**new** creates a note, writes it to `notes/by/id/`, and sets up symlinks:

```
superzettel new -t "My Note" -T programming/go -T tools
superzettel new -f draft.md
cat draft.md | superzettel new -                          # read note from stdin
superzettel new -t "My Note" -T 'programming/go tools'    # space-separated tags
superzettel new -Fk href -Fv 'https://example.com' -Fk author -Fv 'Alice'
superzettel new -n                                        # dry run
```

Flags: `-t` title, `-T` add tags (repeatable, comma or space separated),
`-Fk/-Fv` frontmatter key/value pairs (repeatable), `-f` file,
`-` read from stdin, `-n` dry run.

`-T` adds tags to the note. If the input already has tags, the new tags are
appended (duplicates are removed). Tags can be comma- or space-separated:
`-T 'tag1/to/add, tag2/to/add'` or `-T 'tag1/to/add tag2/to/add'`.

**folder** creates a new directory under `files/` for storing files. The folder
name follows the same ID format as notes (`yyyymmdd-N-slug`):

```
superzettel folder -t "Contract PDFs"  # creates files/20260403-1-contract-pdfs/
superzettel folder                     # creates files/20260403-1/
```

Files can be referenced from notes using wiki-links:

```
See [[20260403-1-contract-pdfs/doc1.pdf]].
```

**rebuild** scans `notes/by/id/`, reports broken links and filename mismatches,
renames files, and rebuilds all symlinks. Link targets are checked against both
note IDs and files under `files/`:

```
superzettel rebuild     # interactive prompts
superzettel rebuild -y  # skip prompts
```

With `-r`, scan tags from the symlink structure and update note frontmatter to
match:

```
superzettel rebuild -r     # interactive prompts
superzettel rebuild -r -y  # skip prompts
```

**search** lists matching notes, newest first:

```
superzettel search -T todo/item -T todo/status/doing,todo/status/new -X -T todo/hidden
superzettel search -t '^loop|engineering'     # title (regex)
superzettel search -d 2026-03                 # date: a year, month or day
superzettel search -d 2026-03..2026-05        # date range
superzettel search -i 202603                  # ID, or the start of one
superzettel search -L 20260328-1              # notes linking to 20260328-1 (backlinks)
superzettel search -Fk href                   # notes that have a href field
superzettel search -Fk status -Fv 'new|doing' # value of a field (regex)
superzettel search -T bookmark -X -t draft -T archive
superzettel search -T bookmark -c title,href  # choose the columns
superzettel search -T bookmark -md            # markdown table
superzettel search -T bookmark -json          # JSON with all frontmatter
superzettel search -T bookmark -tsv           # tab separated without header, for pipes
superzettel search -T bookmark -files         # only file paths, one per line
superzettel search                            # all notes
```

| Filter | Matches |
|---|---|
| `-T` | tag |
| `-d` | date |
| `-i` | ID |
| `-L` | links to ID |
| `-Fk` | has frontmatter field |
| `-t` | title (regex) |
| `-Fk` + `-Fv` | value of frontmatter field (regex) |

Filters can be repeated and combined, and all of them must match. Filters after
`-X` exclude instead: a note matching any of them is left out. For alternatives
within one filter use commas or, in a regex, `|`.

- A tag also matches the tags below it: `todo` matches `todo/item`.
- Regexes match any part of the text and ignore case, so plain words work too. Use
  `^` and `$` for the start and end. The
  [syntax](https://pkg.go.dev/regexp/syntax) is that of Go.
- `-Fv` applies to the `-Fk` directly before it, and together they are one filter.
- Date ranges include both ends, so `2026-03..2026-05` runs through 31 May. Leave
  out one end for an open range: `2026-03..` or `..2026-05`. Notes without a valid
  `date` never match.

`-c` sets the columns to show, in that order: `id`, `title` or any frontmatter
field. The default is `id,title`. Together with `-tsv` this works well with tools
like `cut` and `fzf`:

```
superzettel search -Fk href -c href -tsv      # just the URLs
superzettel search -c id,title,href -tsv | fzf
```

### Saved searches

`-s` saves a search as a note, which can then be run by name:

```
superzettel search -s "Todo board" -T todo/item -T todo/status/doing,todo/status/new -c id,title,tags
superzettel search todo-board
superzettel search todo-board -json
superzettel search 20260328-2                 # by ID
```

The name is the slug of the note title. If several searches share a name, use the
ID instead. Any note with a `search` field is a saved search:

```
---
title: Todo board
search: -T todo/item -T todo/status/doing,todo/status/new -X -T todo/hidden -c id,title,tags
---

My own text.

<!-- search:begin -->
<!-- search:end -->
```

The `search` field holds filters and columns, written exactly as on the command
line. Quote values with spaces: `-t "loop engineering"`. If a value contains `: `
or ` #`, YAML needs quotes around the whole line too:
`search: '-t "loop: engineering"'`

To list all saved searches with their filters, or save that as an overview note:

```
superzettel search -Fk search -c id,title,search
superzettel search -s "All searches" -Fk search -c id,title,search
```

Each saved search gets a directory in `notes/by/search/`, named like its note, with
symlinks to the matching notes. If the note contains the two marker lines, the
results are also written between them; text outside the markers is never changed.
Remove the markers to turn this off.

Saving a search fills in its symlinks and results. After that they are updated by
`rebuild` (which asks before changing notes), not by `new`. `superzettel search`
itself always reads the notes directly, so its output is never outdated.
