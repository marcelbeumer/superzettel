package gonotes

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// linkTargetID returns the note ID that a wiki-link target refers to. Targets
// may include a slug, as in "20260328-1-my-note". Other targets are returned
// unchanged.
func linkTargetID(target string) string {
	if !strings.Contains(target, "/") {
		if m := reIDPrefix.FindStringSubmatch(target); m != nil {
			return m[1] + "-" + m[2]
		}
	}
	return target
}

// rebuildBacklinks recreates notes/by/link/, which has a directory for every
// linked note with symlinks to the notes that link to it.
func rebuildBacklinks(baseDir string, files []noteFile) error {
	root := filepath.Join("notes", "by", "link")
	if err := os.RemoveAll(filepath.Join(baseDir, root)); err != nil {
		return fmt.Errorf("rebuild backlinks: %w", err)
	}

	ids := make(map[string]struct{}, len(files))
	for i := range files {
		ids[files[i].ID] = struct{}{}
	}

	var plan Plan
	for i := range files {
		nf := &files[i]
		seen := map[string]struct{}{nf.ID: {}} // a note is no backlink of itself
		for _, target := range nf.InternalLinks {
			id := linkTargetID(target)
			if _, ok := ids[id]; !ok {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			// Folders have their own ID sequence, so a link to a folder
			// can look like a link to a note with the same ID.
			if target != id {
				if _, err := os.Stat(filepath.Join(baseDir, "files", target)); err == nil {
					continue
				}
			}
			seen[id] = struct{}{}
			plan.Links = append(plan.Links, Link{
				Path:   filepath.Join(root, id, nf.Filename),
				Target: filepath.Join("..", "..", "id", nf.Filename),
			})
		}
	}
	if err := plan.CreateLinks(baseDir); err != nil {
		return fmt.Errorf("rebuild backlinks: %w", err)
	}
	return nil
}
