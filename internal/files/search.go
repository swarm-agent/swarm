package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	searchTime = 30 * time.Second
	mostHits   = 1000
	mostLines  = 100 // of one file
)

// Search gives lines as file:line:text, with full paths. names can narrow it, such as *.md.
func (f *Folder) Search(ctx context.Context, pattern, below, names string) (found []string, err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, searchTime, errors.New("the search took too long: narrow it down"))
	defer cancel()
	want, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	names = strings.TrimPrefix(names, "**/")
	if _, err := path.Match(names, ""); err != nil {
		return nil, err
	}
	var all []string
	if err := f.Walk(ctx, func(string) {}, func(p string, _ fs.FileInfo) {
		fits := names == ""
		if !fits {
			fits, _ = path.Match(names, path.Base(p))
		}
		if fits && (below == "." || p == below || strings.HasPrefix(p, below+"/")) {
			all = append(all, p)
		}
	}); err != nil && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	slices.Sort(all)
	for _, p := range all {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		text, err := f.Read(p)
		if err != nil || !utf8.ValidString(text) {
			continue // gone meanwhile, too big or no text
		}
		n, hits := 0, 0
		for l := range strings.Lines(text) {
			n++
			if l = strings.TrimRight(l, "\r\n"); want.MatchString(l) {
				found = append(found, fmt.Sprintf("%s/%s:%d:%s", f.Dir, p, n, l))
				if hits++; hits == mostLines || len(found) == mostHits {
					break
				}
			}
		}
		if len(found) == mostHits {
			break
		}
	}
	return found, nil
}
