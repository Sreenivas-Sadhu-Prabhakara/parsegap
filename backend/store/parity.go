package store

import (
	"encoding/json"
	"fmt"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// THE PARITY FIXTURE.
//
// The browser demonstration has no Go behind it, so three pieces of
// backend/domain are written a second time in Dart: the pattern-set reader, the
// expander and the line-shape normaliser. Two implementations of the same rule
// is two chances to be wrong, so the fixture below is the one place the answer
// is written down.
//
// scripts/gendemo writes it out of the Go implementation.
// TestParityFixtureIsCurrent fails if the checked-in file no longer matches what
// Go produces. app/test/domain/parity_test.dart reads the same file and fails if
// Dart does not produce it. Neither side can drift without a red test.

// ParityCase is one input and what Go made of it.
type ParityCase struct {
	Name string `json:"name"`
	// Expr is the input for the expander cases.
	Expr string `json:"expr,omitempty"`
	// Text is the input for the pattern-set cases.
	Text string `json:"text,omitempty"`
	// Line and MaxChars are the inputs for the shape cases.
	Line     string `json:"line,omitempty"`
	MaxChars int    `json:"maxChars,omitempty"`

	// The outputs.
	Source         string   `json:"source,omitempty"`
	Fields         []string `json:"fields,omitempty"`
	Groups         []string `json:"groups,omitempty"`
	Converters     []string `json:"converters,omitempty"`
	UnknownNames   []string `json:"unknownNames,omitempty"`
	RetiredNames   []string `json:"retiredNames,omitempty"`
	RecursiveNames []string `json:"recursiveNames,omitempty"`
	UsedNames      []string `json:"usedNames,omitempty"`
	Duplicates     []string `json:"duplicates,omitempty"`

	Form        string   `json:"form,omitempty"`
	Modelled    *bool    `json:"modelled,omitempty"`
	Expressions []string `json:"expressions,omitempty"`
	Lines       []int    `json:"lines,omitempty"`
	NoteCodes   []string `json:"noteCodes,omitempty"`
	NoteLines   []int    `json:"noteLines,omitempty"`
	SourceField []string `json:"sourceFields,omitempty"`
	Definitions []string `json:"definitions,omitempty"`

	Shape string `json:"shape,omitempty"`
}

// ParityFixture is the whole file.
type ParityFixture struct {
	Note        string       `json:"note"`
	LibraryName string       `json:"libraryName"`
	Patterns    []ParityLib  `json:"patterns"`
	Expand      []ParityCase `json:"expand"`
	PatternSets []ParityCase `json:"patternSets"`
	Shapes      []ParityCase `json:"shapes"`
}

// ParityLib is one pattern the fixture's own small library carries, so the Dart
// side expands against exactly the same definitions rather than against the
// shipped corpus, which would make the fixture enormous and its failures hard to
// read.
type ParityLib struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
	Active     bool   `json:"active"`
}

// parityPatterns is the small library both sides expand against. Every
// definition except the last two is one line of db/grok/ecs-v1, copied byte for
// byte, so the cases exercise the real lookbehind and atomic groups.
var parityPatterns = []ParityLib{
	{Name: "USERNAME", Definition: `[a-zA-Z0-9._-]+`, Active: true},
	{Name: "WORD", Definition: `\b\w+\b`, Active: true},
	{Name: "NOTSPACE", Definition: `\S+`, Active: true},
	{Name: "GREEDYDATA", Definition: `.*`, Active: true},
	{Name: "POSINT", Definition: `\b(?:[1-9][0-9]*)\b`, Active: true},
	{Name: "BASE10NUM", Definition: `(?<![0-9.+-])(?>[+-]?(?:(?:[0-9]+(?:\.[0-9]+)?)|(?:\.[0-9]+)))`, Active: true},
	{Name: "NUMBER", Definition: `(?:%{BASE10NUM})`, Active: true},
	{Name: "IPV4", Definition: `(?<![0-9])(?:(?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5]))(?![0-9])`, Active: true},
	// Two of this app's own: one that declares captures with literal named
	// groups, one that expands into itself, and one that is retired.
	{Name: "PAIR", Definition: `(?<pair.left>\w+)=(?<pair.right>\w+)`, Active: true},
	{Name: "SELFISH", Definition: `a%{SELFISH}b`, Active: true},
	{Name: "RETIRED_ONE", Definition: `[0-9]+`, Active: false},
}

func parityLibrary() domain.Library {
	out := make([]domain.GrokPattern, 0, len(parityPatterns))
	for _, p := range parityPatterns {
		out = append(out, domain.GrokPattern{
			Library: domain.LibraryECSv1, Name: p.Name, Definition: p.Definition,
			Citation: "the parity fixture", Active: p.Active, Source: domain.SourceSeed,
		})
	}
	return domain.NewLibrary(domain.LibraryECSv1, out)
}

// parityExpandCases are the expressions both implementations must expand the
// same way.
var parityExpandCases = []struct{ name, expr string }{
	{"a plain reference", "%{WORD}"},
	{"a named reference", "%{WORD:verb}"},
	{"an ECS bracket path", "%{WORD:[http][request][method]}"},
	{"a converter", "%{POSINT:source.port:int}"},
	{"an unknown converter is part of the name", "%{WORD:a:b}"},
	{"a nested reference", "%{NUMBER:bytes}"},
	{"a literal named group in a definition", "%{PAIR}"},
	{"two names that sanitise alike", "%{WORD:a.b} %{WORD:a_b}"},
	{"an unknown name", "%{NOSUCHTHING:x} %{WORD:y}"},
	{"a retired name", "%{RETIRED_ONE:n}"},
	{"a name that expands into itself", "%{SELFISH}"},
	{"an escaped percent", `\%{WORD}`},
	{"a lookbehind is not a named group", "(?<=x)%{WORD:w}"},
	{"an atomic group is copied through", `(?>ab)+%{WORD:w}`},
	{"a percent-brace that is not a reference", "100%{of it"},
	{"a duplicate field name", "%{WORD:a} %{WORD:a} %{WORD:b}"},
	{"a whole access-log line", `%{IPV4:client.ip} %{USERNAME:user} %{NUMBER:bytes:int}`},
}

// parityPatternSetCases are the configurations both implementations must read
// the same way.
var parityPatternSetCases = []struct{ name, text string }{
	{"a plain list", "# a comment\n\n%{WORD:a}\n%{WORD:b}\n"},
	{"a logstash filter with an array", "filter {\n  grok {\n    match => { \"message\" => [\n      \"%{WORD:a}\",\n      \"%{WORD:b}\"\n    ] }\n  }\n}\n"},
	{"a single-string match", `grok { match => { "message" => "%{WORD:a}" } }`},
	{"a flat array match", `grok { match => [ "message", "%{WORD:a}", "message", "%{WORD:b}" ] }`},
	{"a conditional", "filter {\n  if [type] == \"nginx\" {\n    grok { match => { \"message\" => \"%{WORD:a}\" } }\n  }\n}"},
	{"a second grok filter", "filter {\n  grok { match => { \"message\" => \"%{WORD:a}\" } }\n  grok { match => { \"message\" => \"%{WORD:b}\" } }\n}"},
	{"break_on_match off", "filter {\n  grok {\n    match => { \"message\" => \"%{WORD:a}\" }\n    break_on_match => false\n  }\n}"},
	{"break_on_match on is not a note", "filter {\n  grok {\n    match => { \"message\" => \"%{WORD:a}\" }\n    break_on_match => true\n  }\n}"},
	{"another filter plugin", "filter {\n  mutate { gsub => [ \"message\", \"x\", \"y\" ] }\n  grok { match => { \"message\" => \"%{WORD:a}\" } }\n}"},
	{"a patterns_dir", "grok {\n  patterns_dir => [\"/etc/logstash/patterns\"]\n  match => { \"message\" => \"%{MYTHING:a}\" }\n}"},
	{"two source fields", "grok {\n  match => { \"message\" => \"%{WORD:a}\", \"syslog_message\" => \"%{WORD:b}\" }\n}"},
	{"inline pattern definitions", "grok {\n  pattern_definitions => { \"MYTHING\" => \"[a-z]+\" }\n  match => { \"message\" => \"%{MYTHING:thing}\" }\n}"},
	{"logstash string escaping", `grok { match => { "message" => "\d+ \"q\" \\ \t x" } }`},
	{"a hash inside a string is not a comment", `grok { match => { "message" => "%{WORD:a}#%{WORD:b}" } }`},
	{"a match setting this reader cannot place", "grok {\n  match => someref\n}"},
}

// parityShapeCases are the lines both implementations must normalise the same
// way.
var parityShapeCases = []struct {
	name, line string
	maxChars   int
}{
	{"an access line", `10.0.0.7 - - [16/Sep/2026:10:00:01 +0000] "GET /a HTTP/1.1" 200 4096`, 160},
	{"another of the same shape", `192.168.44.201 - - [16/Sep/2026:11:31:59 +0000] "POST /b HTTP/1.1" 500 12`, 160},
	{"runs of whitespace", "  a\t\tb   c  ", 160},
	{"an unclosed quote", `abc "def`, 160},
	{"a cut", "abcdefghij", 4},
	{"an empty line", "", 160},
	{"a zero cap falls back", "abc", 0},
	{"json", `{"ts":"2026-09-16T10:00:09Z","level":"info","msg":"cache warmed"}`, 160},
	{"a bare number run", "worker 12345 exited", 160},
}

// ParityFixtureJSON builds the fixture out of the Go implementation.
func ParityFixtureJSON() ([]byte, error) {
	lib := parityLibrary()
	fixture := ParityFixture{
		Note: "GENERATED by scripts/gendemo. Inputs, and what backend/domain makes of them. " +
			"app/test/domain/parity_test.dart holds the Dart re-implementation to this file, " +
			"and TestParityFixtureIsCurrent in backend/store fails if the file has gone stale.",
		LibraryName: domain.LibraryECSv1,
		Patterns:    parityPatterns,
	}

	for _, c := range parityExpandCases {
		exp := domain.Expand(c.expr, lib)
		out := ParityCase{Name: c.name, Expr: c.expr, Source: exp.Source}
		for _, f := range exp.Fields {
			out.Fields = append(out.Fields, f.Name)
			out.Groups = append(out.Groups, f.Group)
			out.Converters = append(out.Converters, f.Converter)
		}
		out.UnknownNames = exp.UnknownNames
		out.RetiredNames = exp.RetiredNames
		out.RecursiveNames = exp.RecursiveNames
		out.UsedNames = exp.UsedNames
		out.Duplicates = domain.DuplicateFieldNames(exp.Fields)
		fixture.Expand = append(fixture.Expand, out)
	}

	for _, c := range parityPatternSetCases {
		set := domain.ParsePatternSet(c.text, "fixture.conf")
		modelled := set.Modelled()
		out := ParityCase{
			Name: c.name, Text: c.text,
			Form: string(set.Form), Modelled: &modelled,
			SourceField: set.SourceFields,
		}
		for _, e := range set.Entries {
			out.Expressions = append(out.Expressions, e.Expression)
			out.Lines = append(out.Lines, e.Line)
		}
		for _, n := range set.Notes {
			out.NoteCodes = append(out.NoteCodes, n.Code)
			out.NoteLines = append(out.NoteLines, n.Line)
		}
		for name, def := range set.Definitions {
			out.Definitions = append(out.Definitions, name+"="+def)
		}
		fixture.PatternSets = append(fixture.PatternSets, out)
	}

	for _, c := range parityShapeCases {
		fixture.Shapes = append(fixture.Shapes, ParityCase{
			Name: c.name, Line: c.line, MaxChars: c.maxChars,
			Shape: domain.NormaliseShape(c.line, c.maxChars),
		})
	}

	body, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode the parity fixture: %w", err)
	}
	return append(body, '\n'), nil
}
