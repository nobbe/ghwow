package search

import (
	"context"
	"strings"

	"ghwow/internal/github"
	"ghwow/internal/icon"
	"ghwow/internal/install"
)

const iconSide = 48 // the pixels of the longest side of a kept icon

// describe fills in what the addon's own .toc says about it: its title, author, notes and version,
// and the picture its IconTexture names, if that is a file of the repository. It is best effort: an
// addon without these, or a file that cannot be read, simply has no such details.
func (s *Searcher) describe(ctx context.Context, info *Info, folder string, tocs []string, tree []github.TreeEntry) {
	stem := folder[strings.LastIndex(folder, "/")+1:]
	if stem == "" {
		stem = info.Repo[strings.LastIndex(info.Repo, "/")+1:]
	}
	var fields map[string]string
	for _, p := range sortTocs(tocs, stem)[:min(len(tocs), maxTocs)] {
		text, err := s.Src.RawFile(ctx, info.Repo, p, info.Branch)
		if err == nil {
			fields = install.TocFields(string(text))
			break
		}
	}
	if fields == nil {
		return
	}
	info.Title, info.Author, info.Notes, info.Version = fields["title"], fields["author"], fields["notes"], fields["version"]
	s.loadIcon(ctx, info, fields["icontexture"], folder, tree)
}

func (s *Searcher) loadIcon(ctx context.Context, info *Info, texture, folder string, tree []github.TreeEntry) {
	if texture == "" {
		return
	}
	files := make([]string, 0, len(tree))
	for _, t := range tree {
		if t.Type == "blob" {
			files = append(files, t.Path)
		}
	}
	name := icon.Resolve(texture, folder, files)
	if name == "" {
		return
	}
	data, err := s.Src.RawFile(ctx, info.Repo, name, info.Branch)
	if err != nil {
		return
	}
	info.Icon = icon.Thumb(name, data, iconSide)
}
