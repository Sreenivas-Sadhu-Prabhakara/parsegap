package domain

import (
	"strings"
	"testing"
	"time"
)

// The expander is the half of this app that turns what somebody wrote into what
// an engine can run. Every case below states the exact expansion or the exact
// list of names that could not be resolved, because "it expanded to something"
// is not a claim worth making.
func TestExpand(t *testing.T) {
	lib := fixtureLibrary()

	tests := []struct {
		name       string
		expr       string
		wantSource string
		wantFields []string
		wantGroups []string
		wantUnknown,
		wantRetired,
		wantRecursive []string
	}{
		{
			name:       "a plain reference becomes a non-capturing group",
			expr:       "%{WORD}",
			wantSource: `(?:\b\w+\b)`,
		},
		{
			name:       "a named reference becomes a capture group with a synthetic name",
			expr:       "%{WORD:verb}",
			wantSource: `(?<g0>\b\w+\b)`,
			wantFields: []string{"verb"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "an ECS bracket path is reported dotted and grouped synthetically",
			expr:       "%{WORD:[http][request][method]}",
			wantSource: `(?<g0>\b\w+\b)`,
			wantFields: []string{"http.request.method"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "a converter is recorded and the field name keeps its own shape",
			expr:       "%{POSINT:source.port:int}",
			wantSource: `(?<g0>\b(?:[1-9][0-9]*)\b)`,
			wantFields: []string{"source.port"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "an unknown converter is read as part of the field name, not dropped",
			expr:       "%{WORD:a:b}",
			wantSource: `(?<g0>\b\w+\b)`,
			wantFields: []string{"a:b"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "a nested reference expands all the way down",
			expr:       "%{NUMBER:bytes}",
			wantSource: `(?<g0>(?:(?:(?<![0-9.+-])(?>[+-]?(?:(?:[0-9]+(?:\.[0-9]+)?)|(?:\.[0-9]+))))))`,
			wantFields: []string{"bytes"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "a literal named group in a definition is renamed and becomes a field",
			expr:       "%{PAIR}",
			wantSource: `(?:(?<g0>\w+)=(?<g1>\w+))`,
			wantFields: []string{"pair.left", "pair.right"},
			wantGroups: []string{"g0", "g1"},
		},
		{
			name:       "two fields whose names sanitise alike keep separate groups",
			expr:       "%{WORD:a.b} %{WORD:a_b}",
			wantSource: `(?<g0>\b\w+\b) (?<g1>\b\w+\b)`,
			wantFields: []string{"a.b", "a_b"},
			wantGroups: []string{"g0", "g1"},
		},
		{
			name:        "a name the library does not carry is reported, not silently dropped",
			expr:        "%{NOSUCHTHING:x} %{WORD:y}",
			wantSource:  `%{NOSUCHTHING} (?<g0>\b\w+\b)`,
			wantFields:  []string{"y"},
			wantGroups:  []string{"g0"},
			wantUnknown: []string{"NOSUCHTHING"},
		},
		{
			name:          "a name that expands into itself is reported",
			expr:          "%{SELFISH}",
			wantSource:    "(?:a%{SELFISH}b)",
			wantRecursive: []string{"SELFISH"},
		},
		{
			name:       "an escaped percent is not read as a reference",
			expr:       `\%{WORD}`,
			wantSource: `\%{WORD}`,
		},
		{
			name:       "a lookbehind is not a named group and is copied through",
			expr:       "(?<=x)%{WORD:w}",
			wantSource: `(?<=x)(?<g0>\b\w+\b)`,
			wantFields: []string{"w"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "an atomic group is copied through untouched",
			expr:       `(?>ab)+%{WORD:w}`,
			wantSource: `(?>ab)+(?<g0>\b\w+\b)`,
			wantFields: []string{"w"},
			wantGroups: []string{"g0"},
		},
		{
			name:       "a %{ that is not a reference is left where it is",
			expr:       "100%{of it",
			wantSource: "100%{of it",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Expand(tc.expr, lib)
			if got.Source != tc.wantSource {
				t.Errorf("source\n got %s\nwant %s", got.Source, tc.wantSource)
			}
			names := make([]string, 0, len(got.Fields))
			groups := make([]string, 0, len(got.Fields))
			for _, f := range got.Fields {
				names = append(names, f.Name)
				groups = append(groups, f.Group)
			}
			assertStrings(t, "fields", names, tc.wantFields)
			assertStrings(t, "groups", groups, tc.wantGroups)
			assertStrings(t, "unknown", got.UnknownNames, tc.wantUnknown)
			assertStrings(t, "retired", got.RetiredNames, tc.wantRetired)
			assertStrings(t, "recursive", got.RecursiveNames, tc.wantRecursive)
		})
	}
}

func TestExpandReportsARetiredNameSeparatelyFromAnUnknownOne(t *testing.T) {
	lib := fixtureLibrary("WORD")
	got := Expand("%{WORD:w} %{NOSUCHTHING}", lib)
	assertStrings(t, "retired", got.RetiredNames, []string{"WORD"})
	assertStrings(t, "unknown", got.UnknownNames, []string{"NOSUCHTHING"})
	if got.Resolved() {
		t.Error("an expansion with a retired and an unknown name reported itself resolved")
	}
}

// The measurement the whole engine choice rests on. Go's own regexp cannot
// build these; this one can, and a test that says so is the only reason to
// believe it.
func TestTheShippedLookaroundAndAtomicGroupsCompile(t *testing.T) {
	lib := fixtureLibrary()
	for _, name := range []string{"BASE10NUM", "NUMBER", "IPV4", "TIME", "TIMESTAMP_ISO8601", "QUOTEDSTRING", "YEAR"} {
		t.Run(name, func(t *testing.T) {
			exp := Expand("%{"+name+"}", lib)
			if !exp.Resolved() {
				t.Fatalf("%s did not resolve: %+v", name, exp)
			}
			if _, err := CompileExpanded(exp.Source, exp.Fields, time.Second); err != nil {
				t.Fatalf("%s did not compile on %s: %v", name, EngineName(), err)
			}
		})
	}
}

func TestDuplicateFieldNames(t *testing.T) {
	lib := fixtureLibrary()
	exp := Expand("%{WORD:a} %{WORD:a} %{WORD:b}", lib)
	assertStrings(t, "duplicates", DuplicateFieldNames(exp.Fields), []string{"a"})

	// And the engine really does accept it, which is the thing worth reporting:
	// a pattern set that relies on this is relying on the engine, not on grok.
	m, err := CompileExpanded(exp.Source, exp.Fields, time.Second)
	if err != nil {
		t.Fatalf("this engine refused a duplicate field name: %v", err)
	}
	out := m.Match("x y z")
	if !out.Matched {
		t.Fatalf("the duplicate-name expression did not match: %+v", out)
	}
}

func TestFlattenFieldName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"process.name", "process.name"},
		{"[source][ip]", "source.ip"},
		{"[@metadata][cisco][asa][hashcode1]", "@metadata.cisco.asa.hashcode1"},
		{"plain", "plain"},
		{"[]", "[]"},
	}
	for _, tc := range tests {
		if got := flattenFieldName(tc.in); got != tc.want {
			t.Errorf("flattenFieldName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func assertStrings(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: got %d (%v), want %d (%v)", what, len(got), got, len(want), want)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s[%d] = %q, want %q (got %v)", what, i, got[i], want[i], strings.Join(got, ", "))
		}
	}
}
