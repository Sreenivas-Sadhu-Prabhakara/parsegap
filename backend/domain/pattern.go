package domain

import (
	"sort"
	"strings"
	"time"
)

// Library names. Logstash ships two sets of grok patterns and a pattern set
// written for one does not resolve against the other: in ecs-v1 the capture
// names are ECS field paths ([source][ip]), in legacy they are the older short
// ones (clientip). Both ship here, and which one a run uses is part of the run.
const (
	LibraryECSv1  = "ecs-v1"
	LibraryLegacy = "legacy"
)

// DefaultLibrary is the one a run uses when nobody says otherwise.
const DefaultLibrary = LibraryECSv1

// KnownLibraries are the two that ship. A run may name another one if somebody
// has seeded it themselves; this list is what the interface offers, not a
// constraint on the column.
var KnownLibraries = []string{LibraryECSv1, LibraryLegacy}

// GrokPattern is one named piece a grok expression can be built out of: the
// name on the left of a line in a pattern file, and the regular expression on
// the right of it.
//
// Definition is that expression copied byte for byte, and Citation names the
// file it was copied from, so a reader can go and look. A test in backend/store
// reads the file back and fails if the two have drifted apart.
type GrokPattern struct {
	ID int64
	// Library is which of the shipped sets this row belongs to. It is part of
	// the natural key, because the same name means different things in the two.
	Library string
	// Name is what a pattern set writes inside %{ }.
	Name string
	// Definition is the regular expression, which may itself reference other
	// names.
	Definition string
	// Citation is where Definition was copied from.
	Citation string
	// Active is false for a pattern that has been retired. A retired pattern is
	// still stored and still readable, and an expression that names one is told
	// so rather than being told the name does not exist.
	Active    bool
	Source    Source
	UpdatedAt time.Time
}

// GrokPatternUpdate is an edit to one pattern. Library and Name are not here:
// together they are the row's identity.
type GrokPatternUpdate struct {
	Definition string
	Citation   string
}

// Field length limits, restated from the column CHECKs in db/migrations so a
// rejection arrives as a 400 naming the field rather than as a driver error.
const (
	MaxPatternNameChars       = 64
	MaxPatternDefinitionChars = 8000
	MaxPatternCitationChars   = 300
	MaxLibraryNameChars       = 40
)

// Validate checks a pattern edit.
func (u GrokPatternUpdate) Validate() FieldErrors {
	errs := FieldErrors{}
	if n := runeCount(u.Definition); n < 1 || n > MaxPatternDefinitionChars {
		errs.Add("definition", "the expression must be between 1 and 8000 characters")
	}
	if n := runeCount(u.Citation); n < 1 || n > MaxPatternCitationChars {
		errs.Add("citation", "say where this expression came from, in 1 to 300 characters")
	}
	return errs
}

// Library is the corpus as the expander uses it: patterns by name, for one
// library.
//
// A retired row stays in the map. An expression that names a retired pattern
// gets told that, which is a different and more useful answer than being told
// the name does not exist.
type Library struct {
	name   string
	byName map[string]GrokPattern
}

// NewLibrary indexes one library's patterns. Rows belonging to another library
// are ignored, so the caller can hand it everything.
func NewLibrary(name string, patterns []GrokPattern) Library {
	byName := make(map[string]GrokPattern, len(patterns))
	for _, p := range patterns {
		if p.Library != name {
			continue
		}
		byName[p.Name] = p
	}
	return Library{name: name, byName: byName}
}

// Name is which library this is.
func (l Library) Name() string { return l.name }

// Len is how many patterns it carries, retired ones included.
func (l Library) Len() int { return len(l.byName) }

// ActiveCount is how many of them an expression may use.
func (l Library) ActiveCount() int {
	n := 0
	for _, p := range l.byName {
		if p.Active {
			n++
		}
	}
	return n
}

// Names lists every name in the library, sorted, retired ones included.
func (l Library) Names() []string {
	out := make([]string, 0, len(l.byName))
	for n := range l.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// All returns every pattern in the library, ordered by name.
//
// It exists so that a caller building a second library out of this one does not
// have to look each row up and throw away the found flag: a discarded second
// return value reads like a discarded error to anything scanning the source, and
// this package would rather not have one at all.
func (l Library) All() []GrokPattern {
	out := make([]GrokPattern, 0, len(l.byName))
	for _, name := range l.Names() {
		out = append(out, l.byName[name])
	}
	return out
}

// Lookup returns a pattern by name whether or not it is retired, and whether it
// is there at all.
func (l Library) Lookup(name string) (GrokPattern, bool) {
	p, ok := l.byName[name]
	return p, ok
}

// ValidPatternName reports whether s is a name a grok reference may carry.
// Logstash's own pattern files use letters, digits, underscores and hyphens;
// this app accepts the same set plus '@', which appears in ECS metadata names.
func ValidPatternName(s string) bool {
	if s == "" || runeCount(s) > MaxPatternNameChars {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_', r == '-', r == '@':
		default:
			return false
		}
	}
	return true
}

// ValidLibraryName reports whether s is a usable library name.
func ValidLibraryName(s string) bool {
	if s == "" || runeCount(s) > MaxLibraryNameChars {
		return false
	}
	return strings.TrimSpace(s) == s
}
