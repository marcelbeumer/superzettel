# Handoff: `gonotes search`

Working document for the `search` branch. Delete it before merging.

## Goal

Query notes by tag from the CLI, and save queries as notes that generate
`notes/by/search/<name>/` symlinks and an optional result block in their body.

## Decisions (agreed with the user)

- Command is `search`, not `find`. Tag filter is `-T`, exclusion is `-X`.
- Repeated `-T` = AND, comma within one `-T` = OR, `-X` excludes any listed tag.
  Tags match hierarchically: `todo` also matches `todo/item`, not `todos`.
- Saved searches are ordinary notes in `notes/by/id/`. Queries are never encoded
  in directory names, because tags contain `/` and paths must survive edits.
- Frontmatter of a search note:
  - `search`: spaces = AND, commas = OR, leading `-` = exclude
  - `search-columns`: extra frontmatter fields to show (default none)
  - `search-format`: `table` (default) or `list`
- The generated block sits between `<!-- search:begin -->` and
  `<!-- search:end -->`. The markers are the on/off switch; text outside them is
  never touched. Files are only written when the block changed.
- Only `rebuild` updates symlinks and blocks; it asks before editing notes unless
  `-y` is given. `new` deliberately doesn't, to stay fast and not touch other
  notes. `search -s` fills in the search it creates, and nothing else. Running a
  search never writes.
- Results are newest ID first (numeric). A search note never lists itself.
- Two searches with the same name are an error in `rebuild`.
- Output: aligned table by default, `-md`, `-json`, `-c` for extra columns.
  No short aliases.
- Out of scope for now: full-text search, frontmatter value filters
  (`-Fk`/`-Fv` are kept free for those).

## Status

Implemented, tested, documented and committed on the `search` branch.

- `search.go`: query parsing/matching, saved searches, symlinks, result blocks,
  markdown rendering. Tests in `search_test.go`.
- `create.go`: `CreateNote` rejects notes with an invalid search.
- `scan.go`: `ScanNotes` reports invalid searches, `RebuildSymlinks` rebuilds
  `notes/by/search/`.
- `note.go`: links inside a generated block are not checked as broken links.
- `frontmatter.go`: `Values` for JSON output.
- `cmd/gonotes/main.go`: `runSearch`, `updateSearchNotes` (also run after `-r`).
- `README.md`: usage and saved search docs.

## Things to know

- `Frontmatter.Get` returns "" for YAML lists, so those show as empty columns.
- Result blocks are replaced in the raw file, not via `Note.Markdown()`, which
  would reformat frontmatter and drop the trailing newline.

## Next steps

- User review, then merge into `main`.
- Delete this file before merging.
