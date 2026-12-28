# superzettel

A zettelkasten-like note-taking system backed by plain markdown files and symlinks.

## Install

```
go install github.com/marcelbeumer/superzettel/cmd/superzettel@latest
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
  search     Search notes by tag, title, date and more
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

**search** lists matching notes, newest first unless sorted with `-s`:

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

To show only a part of the tags, use `tags/` with the tag to look below:

```
superzettel search -T todo/item -c id,title,tags/todo/topic,tags/todo/status
```

For a note tagged `todo/topic/study`, the column `tags/todo/topic` is titled `topic`
and shows `study`. Several matching tags are separated by commas, and the column is
empty if there are none.

Add `=` and a value to any column to show that instead of an empty cell:

```
superzettel search -T todo/item -c id,title,tags/todo/priority=p4
```

The value can't contain spaces or commas. It doesn't affect filters or `-json`.

`-s` sorts by one or more columns, each optionally followed by `:asc` (the default)
or `:desc`:

```
superzettel search -T todo/item -s tags/todo/priority,date:desc
```

It accepts the same columns as `-c`, also ones that aren't shown. Later columns
decide between results that are equal by the earlier ones, and after that the newest
comes first. Case is ignored, numbers are compared by value (`p2` comes before
`p10`), and empty values come first, or last with `:desc`.

To sort empty values as something else, give the column a default in `-c`, or in
`-s` before the direction. The one in `-s` wins:

```
superzettel search -T todo/item -c title,tags/todo/priority=p4 -s tags/todo/priority
superzettel search -T todo/item -s tags/todo/priority=p4:desc
```

To choose the order of values yourself, add `-so` directly after `-s`, with the values
to put first:

```
superzettel search -T todo/item -s tags/todo/status,title -so next,doing,hold
```

This shows the items with status `next`, `doing` and `hold` first, in that order, and
then all others in their normal order. With `:desc` everything is reversed, so the
others come first.

- It only sorts. Use filters to leave out results.
- Values are separated by commas and must match the whole cell, ignoring case.
- It applies to all columns of the `-s` before it. For a different order per column,
  repeat both: `-s tags/todo/status -so next,doing -s tags/todo/topic -so home`.

### Searches in notes

To embed a search in a note, add these two lines to its body and run `rebuild`:

```
<!-- search:begin -T todo/item -T todo/status/doing,todo/status/new -c id,title,tags -->
<!-- search:end -->
```

The first line takes filters, columns and sorting, written exactly as on the command line.
The results are written between the two lines as a markdown table, leaving out the
note itself. Text outside them is never changed. A note can have several searches.

- The begin line can't be split over several lines. Quote values with spaces:
  `-t "loop engineering"`. A value can't contain `-->`.
- Lines in fenced code blocks are ignored.
- Results are updated by `rebuild` (which asks before changing notes), not by `new`.

To update the results and print a note:

```
superzettel rebuild -y && cat notes/by/id/20260328-2-*.md
```

`-l` lists the embedded searches instead of notes. It works with `-c`, `-s` and the
output flags, but not with filters. The columns are `id`, `title` and `query` by default,
and any frontmatter field of the note can be shown too:

```
superzettel search -l
superzettel search -l -c title,query -tsv
```

Such a list can be embedded as well, for an overview of all searches:

```
<!-- search:begin -l -->
<!-- search:end -->
```
