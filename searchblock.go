package superzettel

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Marker lines delimiting a search in the body of a note. The begin marker holds
// the query, and the results are written between them.
var (
	reSearchBegin = regexp.MustCompile(`^<!--\s*search:begin(\s.*)?-->$`)
	reSearchEnd   = regexp.MustCompile(`^<!--\s*search:end\s*-->$`)
	reCodeFence   = regexp.MustCompile("^(`{3,}|~{3,})(.*)$")
)

const searchBlockEnd = "<!-- search:end -->"

// searchBlock is the location of a search in a text, as byte offsets.
type searchBlock struct {
	query                   string // as written, see ParseQuery
	start, end              int    // including the marker lines
	resultStart, resultStop int    // between the marker lines
}

// findSearchBlocks returns the search blocks in text, in order. Markers in
// fenced code are ignored, so that notes can document them.
func findSearchBlocks(text string) ([]searchBlock, error) {
	var blocks []searchBlock
	var open *searchBlock
	fence := ""
	offset := 0
	for raw := range strings.Lines(text) {
		lineStart := offset
		offset += len(raw)
		line := strings.TrimSpace(raw)

		if m := reCodeFence.FindStringSubmatch(line); m != nil && open == nil {
			switch {
			case fence == "":
				if m[1][0] != '`' || !strings.Contains(m[2], "`") { // else it is inline code
					fence = m[1]
				}
			case strings.HasPrefix(m[1], fence) && strings.TrimSpace(m[2]) == "":
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}

		if m := reSearchBegin.FindStringSubmatch(line); m != nil {
			if open != nil {
				return nil, fmt.Errorf("missing %s marker for search %q", searchBlockEnd, open.query)
			}
			open = &searchBlock{query: strings.TrimSpace(m[1]), start: lineStart, resultStart: offset}
		} else if reSearchEnd.MatchString(line) {
			if open == nil {
				return nil, fmt.Errorf("unexpected %s marker", searchBlockEnd)
			}
			open.resultStop, open.end = lineStart, offset
			blocks = append(blocks, *open)
			open = nil
		}
	}
	if open != nil {
		return nil, fmt.Errorf("missing %s marker for search %q", searchBlockEnd, open.query)
	}
	return blocks, nil
}

// parseBlockQuery parses the query from a begin marker.
func parseBlockQuery(s string) (Query, error) {
	if strings.Contains(s, "-->") {
		return Query{}, fmt.Errorf("search %q: cannot contain -->", s)
	}
	q, err := ParseQuery(s)
	if err != nil {
		return Query{}, fmt.Errorf("search %q: %w", s, err)
	}
	if q.IsEmpty() {
		return Query{}, errors.New("search without filters, want: <!-- search:begin -T tag -->")
	}
	return q, nil
}

// stripSearchBlocks returns text without its search blocks. Text with invalid
// markers is returned unchanged.
func stripSearchBlocks(text string) string {
	blocks, err := findSearchBlocks(text)
	if err != nil {
		return text
	}
	var b strings.Builder
	pos := 0
	for _, block := range blocks {
		b.WriteString(text[pos:block.start])
		pos = block.end
	}
	b.WriteString(text[pos:])
	return b.String()
}

// replaceSearchResults replaces the results of the valid searches in the content
// of a note file by what render returns for them. Everything else is left byte
// for byte intact.
func replaceSearchResults(content string, render func(Query) string) (string, error) {
	bodyStart := bodyOffset(content)
	body := content[bodyStart:]
	blocks, err := findSearchBlocks(body)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(content[:bodyStart])
	pos := 0
	for _, block := range blocks {
		q, err := parseBlockQuery(block.query)
		if err != nil {
			continue
		}
		b.WriteString(body[pos:block.resultStart])
		b.WriteString(render(q))
		pos = block.resultStop
	}
	b.WriteString(body[pos:])
	return b.String(), nil
}

// bodyOffset returns where the text after the frontmatter starts in content.
func bodyOffset(content string) int {
	offset, separators := 0, 0
	for line := range strings.Lines(content) {
		offset += len(line)
		if strings.TrimRight(line, "\r\n") == frontmatterSep {
			separators++
			if separators == 2 {
				return offset
			}
		}
	}
	return 0
}
