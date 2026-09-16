package store

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/db"
)

// UpstreamRelease is where the pattern files under db/grok came from. It is one
// string, used by the seed generator, by the tests and by the interface, so that
// nothing can name a different release from the files it is reading.
const UpstreamRelease = "logstash-patterns-core v4.3.4"

// ShippedPattern is one line of one pattern file, with where it was read from.
type ShippedPattern struct {
	Library    string
	Name       string
	Definition string
	Citation   string
	File       string
	Line       int
}

// ReadShippedLibraries reads db/grok out of the binary.
//
// The files are embedded as well as seeded so that this can be done at all: the
// seeded rows are meant to be edited, and a definition that has been edited can
// no longer say whether it still matches the file it was copied from. Two tests
// use this -- one that holds every seeded definition to its file, and one that
// runs the whole library through the engine.
//
// A name that appears in two files of the same library is returned once, from
// the first file in sorted order, exactly as the seed generator writes it. The
// duplicates are returned separately so a test can assert nothing was lost.
func ReadShippedLibraries() (patterns []ShippedPattern, duplicates []ShippedPattern, err error) {
	libraries, err := fs.ReadDir(db.GrokLibrary, db.GrokDir)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", db.GrokDir, err)
	}
	names := []string{}
	for _, e := range libraries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, library := range names {
		dir := path.Join(db.GrokDir, library)
		files, readErr := fs.ReadDir(db.GrokLibrary, dir)
		if readErr != nil {
			return nil, nil, fmt.Errorf("read %s: %w", dir, readErr)
		}
		fileNames := []string{}
		for _, f := range files {
			if !f.IsDir() {
				fileNames = append(fileNames, f.Name())
			}
		}
		sort.Strings(fileNames)

		seen := map[string]bool{}
		for _, name := range fileNames {
			body, readErr := fs.ReadFile(db.GrokLibrary, path.Join(dir, name))
			if readErr != nil {
				return nil, nil, fmt.Errorf("read %s/%s: %w", dir, name, readErr)
			}
			for i, line := range strings.Split(string(body), "\n") {
				line = strings.TrimRight(line, "\r")
				if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
					continue
				}
				space := strings.IndexByte(line, ' ')
				if space < 0 {
					return nil, nil, fmt.Errorf("%s/%s line %d is not NAME<space>DEFINITION", dir, name, i+1)
				}
				p := ShippedPattern{
					Library:    library,
					Name:       line[:space],
					Definition: line[space+1:],
					Citation:   fmt.Sprintf("%s, patterns/%s/%s", UpstreamRelease, library, name),
					File:       path.Join(dir, name),
					Line:       i + 1,
				}
				if seen[p.Name] {
					duplicates = append(duplicates, p)
					continue
				}
				seen[p.Name] = true
				patterns = append(patterns, p)
			}
		}
	}
	return patterns, duplicates, nil
}

// ShippedLibrary builds one domain.Library straight out of the files, with no
// database involved. It is what the corpus-compiles fixture runs through the
// engine.
func ShippedLibrary(name string) (domain.Library, error) {
	all, _, err := ReadShippedLibraries()
	if err != nil {
		return domain.Library{}, err
	}
	out := make([]domain.GrokPattern, 0, len(all))
	for _, p := range all {
		if p.Library != name {
			continue
		}
		out = append(out, domain.GrokPattern{
			Library:    p.Library,
			Name:       p.Name,
			Definition: p.Definition,
			Citation:   p.Citation,
			Active:     true,
			Source:     domain.SourceSeed,
		})
	}
	return domain.NewLibrary(name, out), nil
}
