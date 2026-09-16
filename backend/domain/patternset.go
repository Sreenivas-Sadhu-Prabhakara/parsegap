package domain

import (
	"fmt"
	"sort"
	"strings"
)

// WHAT THIS APP READS, AND WHAT IT REFUSES TO PRETEND IT READS.
//
// The honest input is an ORDERED PATTERN SET evaluated first-match-wins: a list
// of grok expressions, tried in order, the first one that matches a line
// winning it. That is what a single grok filter does, because break_on_match
// defaults to true.
//
// It is not a pipeline. A real Logstash configuration can branch on a
// condition, can hold several grok filters in sequence, can run dissect, can
// turn break_on_match off, and can rewrite the line with another filter before
// grok ever sees it. None of that is modelled here, and modelling it badly
// would be worse than not modelling it: ignoring a conditional systematically
// OVERSTATES coverage, because patterns that would never be reached at runtime
// get counted as live.
//
// So the reader below is conservative and loud. Anything it meets that makes
// "an ordered list, first match wins" the wrong model is recorded as a note,
// every note becomes a finding, and a report carrying any of them prints no
// coverage figure at all.

// SetForm is which of the two shapes the pattern set was written in.
type SetForm string

const (
	// FormList is one expression per line, with # comments. It is what you get
	// by pasting the contents of a match array into a file.
	FormList SetForm = "list"
	// FormLogstash is a Logstash configuration fragment: a filter block, or a
	// bare grok block.
	FormLogstash SetForm = "logstash"
)

// PatternEntry is one expression of the ordered set, with where it was written.
type PatternEntry struct {
	// Index is its 1-based position in the order they are tried.
	Index int
	// Expression is the grok expression exactly as the user wrote it, after the
	// configuration's own string escaping has been undone.
	Expression string
	// Line is the line of the user's file it was written on, so a finding about
	// it can be anchored there.
	Line int
}

// ConfigNote is one observation about the shape of the configuration. Each one
// carries a finding code, so the corpus decides what is said about it.
type ConfigNote struct {
	Code    string
	Line    int
	Detail  string
	Excerpt string
}

// PatternSet is what the reader made of the user's file.
type PatternSet struct {
	Form SetForm
	// Name is the file the set was read from, as the user named it.
	Name string
	// Entries are the expressions, in the order they are tried.
	Entries []PatternEntry
	// Definitions are patterns the configuration defined inline, through the
	// grok filter's pattern_definitions setting. They are layered over the
	// shipped library for this run only and are never written to the corpus.
	Definitions map[string]string
	// DefinitionLines is where each inline definition was written.
	DefinitionLines map[string]int
	// SourceFields are the event fields the grok filter matches against. The
	// list form names none.
	SourceFields []string
	// Notes are every reason this set is or is not the ordered list this app
	// evaluates.
	Notes []ConfigNote
}

// Modelled reports whether the set can be evaluated as an ordered,
// first-match-wins list. It is false as soon as one note says otherwise.
func (s PatternSet) Modelled() bool {
	for _, n := range s.Notes {
		if IsUnmodelledCode(n.Code) {
			return false
		}
	}
	return true
}

// ParsePatternSet reads a pattern set out of text.
//
// The form is detected rather than declared, and a configuration is detected on
// its own evidence -- an input/filter/output section, or a plugin block with a
// `setting => value` in it -- and NOT on the presence of a grok filter.
//
// That distinction is the whole point. A configuration holding a conditional,
// or a dissect filter, and no grok filter at all is still a configuration; read
// instead as one-expression-per-line it would become a list of "patterns" like
// `filter {` and `}`, and that list would be given a coverage percentage. A
// percentage of something nobody wrote is worse than no percentage, so anything
// that reads as a configuration goes to the configuration reader, which says
// what it could not model and withholds the figure.
func ParsePatternSet(src, name string) PatternSet {
	if looksLikeLogstash(src) {
		return parseLogstash(src, name)
	}
	return parseList(src, name)
}

// looksLikeLogstash reports whether the text is a configuration fragment rather
// than a list of expressions.
//
// Three pieces of evidence, all of them outside a string, and each one chosen so
// that a list of grok expressions cannot produce it:
//
//   - a `grok {` block anywhere;
//   - a section header -- `input {`, `filter {` or `output {` -- at the top
//     level;
//   - a plugin block, `word {` where word is a plugin name, holding a `=>`.
//
// The third is the one that needs care, because a grok expression can hold
// braces: `\d{2,4}` tokenises as a word followed by `{`. It cannot hold a `=>`
// setting inside those braces, which is why the arrow is required.
func looksLikeLogstash(src string) bool {
	toks := tokenise(src)
	depth := 0
	for i, t := range toks {
		if t.kind == tokPunct {
			switch t.text {
			case "{":
				depth++
			case "}":
				if depth > 0 {
					depth--
				}
			}
			continue
		}
		if t.kind != tokWord || i+1 >= len(toks) ||
			toks[i+1].kind != tokPunct || toks[i+1].text != "{" {
			continue
		}
		switch {
		case t.text == "grok":
			return true
		case depth == 0 && isSectionWord(t.text):
			return true
		case depth <= 1 && isPluginWord(t.text) && blockHasSetting(toks, i+1):
			return true
		}
	}
	return false
}

// isSectionWord names the three sections of a pipeline configuration.
func isSectionWord(word string) bool {
	switch word {
	case "input", "filter", "output":
		return true
	}
	return false
}

// isPluginWord reports whether a word could be a Logstash plugin name. Plugin
// names are lower case with underscores and digits; an upper-case name, or
// anything carrying a backslash or a percent sign, is a piece of a regular
// expression and not a plugin.
func isPluginWord(word string) bool {
	if word == "" || word[0] < 'a' || word[0] > 'z' {
		return false
	}
	for i := 0; i < len(word); i++ {
		c := word[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_':
		default:
			return false
		}
	}
	return true
}

// blockHasSetting reports whether the block opening at open holds a `=>`.
func blockHasSetting(toks []token, open int) bool {
	depth := 0
	for i := open; i < len(toks); i++ {
		switch {
		case toks[i].kind == tokArrow && depth > 0:
			return true
		case toks[i].kind != tokPunct:
		case toks[i].text == "{":
			depth++
		case toks[i].text == "}":
			depth--
			if depth <= 0 {
				return false
			}
		}
	}
	return false
}

// parseList reads one expression per line.
func parseList(src, name string) PatternSet {
	set := PatternSet{Form: FormList, Name: name, Definitions: map[string]string{}, DefinitionLines: map[string]int{}}
	for i, line := range SplitLines(src) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		set.Entries = append(set.Entries, PatternEntry{
			Index:      len(set.Entries) + 1,
			Expression: trimmed,
			Line:       i + 1,
		})
	}
	return set
}

// --- the configuration reader ----------------------------------------------

type tokenKind int

const (
	tokWord tokenKind = iota
	tokString
	tokPunct
	tokArrow
)

type token struct {
	kind tokenKind
	text string
	line int
}

// tokenise breaks a Logstash configuration fragment into the few kinds of token
// this reader needs. It is not a Logstash parser and does not claim to be: it
// exists to find the grok block, the match setting and anything that makes the
// first-match-wins model wrong, and to say so when it meets something it cannot
// place.
func tokenise(src string) []token {
	var out []token
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			value, width, lines := readConfigString(src[i:])
			out = append(out, token{kind: tokString, text: value, line: line})
			line += lines
			i += width
		case c == '=' && i+1 < len(src) && src[i+1] == '>':
			out = append(out, token{kind: tokArrow, text: "=>", line: line})
			i += 2
		case strings.IndexByte("{}[],", c) >= 0:
			out = append(out, token{kind: tokPunct, text: string(c), line: line})
			i++
		default:
			j := i
			for j < len(src) && !isConfigBreak(src[j]) {
				j++
			}
			if j == i {
				j++
			}
			out = append(out, token{kind: tokWord, text: src[i:j], line: line})
			i = j
		}
	}
	return out
}

func isConfigBreak(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '#' ||
		c == '"' || c == '\'' || c == '{' || c == '}' || c == '[' || c == ']' || c == ',' || c == '='
}

// readConfigString reads one quoted string the way Logstash reads one.
//
// A backslash before the closing quote does not end the string, and the value is
// the text between the quotes EXACTLY as written. Both halves of that are the
// upstream grammar, not a choice made here:
//
//	double_quoted_string: '"' ( '\"' / !'"' . )* '"'
//	single_quoted_string: "'" ( "\'" / !"'" . )* "'"
//
// -- logstash v8.15.0, logstash-core/lib/logstash/config/grammar.treetop --
// and LogStash::Config::AST::String#compile in config_ast.rb, which is
//
//	if get_meta(PROCESS_ESCAPE_SEQUENCES)
//	  Unicode.wrap(LogStash::Config::StringEscape.process_escapes(text_value[1...-1]))
//	else
//	  Unicode.wrap(text_value[1...-1])
//
// so \\ \" \' \n \r \t \0 are processed only when config.support_escapes is on,
// and that setting's default is false -- logstash v8.15.0,
// docs/static/settings-file.asciidoc, the config.support_escapes row.
//
// So this reader does NOT unescape. An earlier version did, which meant that a
// pattern written "%{WORD:a}\\.%{WORD:b}" was tested here as \. -- a literal dot
// -- while a default Logstash compiles \\. -- a literal backslash. That is the
// coverage figure inverted on the one number this app sells. The honest-limits
// block names the remaining gap: a pipeline that turns config.support_escapes
// on is read differently here.
func readConfigString(src string) (value string, width, lines int) {
	quote := src[0]
	var b strings.Builder
	i := 1
	for i < len(src) {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			// Kept verbatim, both bytes: the backslash is part of the value.
			// It is consumed as a pair only so that \" does not end the string.
			b.WriteByte('\\')
			b.WriteByte(src[i+1])
			if src[i+1] == '\n' {
				lines++
			}
			i += 2
			continue
		}
		if c == quote {
			return b.String(), i + 1, lines
		}
		if c == '\n' {
			lines++
		}
		b.WriteByte(c)
		i++
	}
	return b.String(), len(src), lines
}

// parseLogstash walks the token stream, finds the first grok filter, and
// records everything else it meets.
func parseLogstash(src, name string) PatternSet {
	set := PatternSet{Form: FormLogstash, Name: name, Definitions: map[string]string{}, DefinitionLines: map[string]int{}}
	toks := tokenise(src)

	// The walker keeps the section it is inside, because the section is what
	// decides whether a plugin block is a filter. `beats` in an input section
	// and `elasticsearch` in an output section are not filters, and saying they
	// are would be a false sentence AND would withhold the coverage figure from
	// the commonest file a user will point this at: a whole pipeline holding one
	// grok filter. Neither can rewrite a line between filters, which is what
	// PGP-CFG-OTHER-FILTER is about, so they are walked past in silence.
	type section struct {
		name string
		end  int
	}
	var sections []section
	inside := func() string {
		if len(sections) == 0 {
			return ""
		}
		return sections[len(sections)-1].name
	}

	grokBlocks := 0
	i := 0
	for i < len(toks) {
		for len(sections) > 0 && i >= sections[len(sections)-1].end {
			sections = sections[:len(sections)-1]
		}
		t := toks[i]
		if t.kind == tokWord && (t.text == "if" || t.text == "else" || t.text == "elsif") {
			set.note(CodeConfigConditional, t.line,
				fmt.Sprintf("the configuration branches at %q", t.text), "")
			i++
			continue
		}
		if t.kind == tokWord && i+1 < len(toks) && toks[i+1].kind == tokPunct && toks[i+1].text == "{" {
			blockName := t.text
			body, next := blockTokens(toks, i+1)
			switch blockName {
			case "filter", "input", "output", "codec":
				// A section, not a plugin. Walk into it, remembering which one
				// it is until the walk leaves it again.
				sections = append(sections, section{name: blockName, end: next})
				i += 2
				continue
			case "grok":
				grokBlocks++
				if grokBlocks == 1 {
					set.readGrokBlock(body)
				} else {
					set.note(CodeConfigSecondGrok, t.line,
						"this is grok filter number "+fmt.Sprint(grokBlocks)+" in the file; only the first was read", "")
				}
			default:
				// A plugin. Only one inside a filter section -- or in a bare
				// fragment, which is a filter fragment -- can change a line
				// before grok sees it.
				if where := inside(); where == "filter" || where == "" {
					set.note(CodeConfigOtherFilter, t.line,
						fmt.Sprintf("the filter %q sits in the same configuration", blockName), "")
				}
			}
			i = next
			continue
		}
		i++
	}

	if grokBlocks == 0 {
		set.note(CodeConfigUnreadable, 1,
			"the text reads as a configuration fragment but holds no grok filter this reader could find", "")
	}
	if len(set.SourceFields) > 1 {
		sorted := append([]string(nil), set.SourceFields...)
		sort.Strings(sorted)
		set.note(CodeConfigSecondField, 1,
			"the grok filter matches against "+strings.Join(sorted, ", "), "")
	}
	return set
}

// blockTokens returns the tokens inside the braces starting at open, and the
// index just past the closing brace.
func blockTokens(toks []token, open int) (body []token, next int) {
	depth := 0
	for i := open; i < len(toks); i++ {
		if toks[i].kind == tokPunct && toks[i].text == "{" {
			depth++
			if depth == 1 {
				continue
			}
		}
		if toks[i].kind == tokPunct && toks[i].text == "}" {
			depth--
			if depth == 0 {
				return toks[open+1 : i], i + 1
			}
		}
		if depth >= 1 {
			body = append(body, toks[i])
		}
	}
	return body, len(toks)
}

func (s *PatternSet) note(code string, line int, detail, excerpt string) {
	s.Notes = append(s.Notes, ConfigNote{Code: code, Line: line, Detail: detail, Excerpt: excerpt})
}

// readGrokBlock reads the settings of one grok filter.
func (s *PatternSet) readGrokBlock(body []token) {
	i := 0
	for i < len(body) {
		t := body[i]
		if t.kind != tokWord || i+1 >= len(body) || body[i+1].kind != tokArrow {
			i++
			continue
		}
		key := t.text
		valueStart := i + 2
		if valueStart >= len(body) {
			s.note(CodeConfigUnreadable, t.line, fmt.Sprintf("the setting %q has no value", key), "")
			return
		}
		switch key {
		case "match":
			next := s.readMatch(body, valueStart)
			i = next
		case "pattern_definitions":
			next := s.readDefinitions(body, valueStart)
			i = next
		case "break_on_match":
			v := body[valueStart]
			if strings.EqualFold(strings.Trim(v.text, `"'`), "false") {
				s.note(CodeConfigBreakOnMatch, v.line,
					"break_on_match is false, so every pattern is tried against every line", "")
			}
			i = valueStart + 1
		case "patterns_dir":
			s.note(CodeConfigPatternsDir, body[valueStart].line,
				"patterns_dir names definitions this app has not been given", body[valueStart].text)
			i = skipValue(body, valueStart)
		default:
			i = skipValue(body, valueStart)
		}
	}
}

// readMatch reads the match setting in either of the two forms Logstash
// accepts: a hash of field to pattern or array of patterns, and a flat array of
// field, pattern, field, pattern.
func (s *PatternSet) readMatch(body []token, at int) int {
	t := body[at]
	switch {
	case t.kind == tokPunct && t.text == "{":
		inner, next := hashTokens(body, at)
		s.readMatchHash(inner)
		return next
	case t.kind == tokPunct && t.text == "[":
		inner, next := arrayTokens(body, at)
		s.readMatchFlatArray(inner)
		return next
	default:
		s.note(CodeConfigUnreadable, t.line, "the match setting is neither a hash nor an array", t.text)
		return at + 1
	}
}

func (s *PatternSet) readMatchHash(inner []token) {
	i := 0
	for i < len(inner) {
		if inner[i].kind == tokPunct && inner[i].text == "," {
			i++
			continue
		}
		if i+1 >= len(inner) || inner[i+1].kind != tokArrow {
			s.note(CodeConfigUnreadable, inner[i].line,
				"this reader expected a field name and => inside the match hash", inner[i].text)
			return
		}
		field := inner[i].text
		s.addSourceField(field)
		at := i + 2
		if at >= len(inner) {
			s.note(CodeConfigUnreadable, inner[i].line, "the match hash ends after "+field, "")
			return
		}
		switch {
		case inner[at].kind == tokString:
			s.addEntry(inner[at])
			i = at + 1
		case inner[at].kind == tokPunct && inner[at].text == "[":
			list, next := arrayTokens(inner, at)
			for _, e := range list {
				if e.kind == tokString {
					s.addEntry(e)
				} else if !(e.kind == tokPunct && e.text == ",") {
					s.note(CodeConfigUnreadable, e.line, "the match array holds something that is not a string", e.text)
				}
			}
			i = next
		default:
			s.note(CodeConfigUnreadable, inner[at].line, "the match value is neither a string nor an array", inner[at].text)
			return
		}
	}
}

func (s *PatternSet) readMatchFlatArray(inner []token) {
	// The flat form alternates field, pattern, field, pattern.
	position := 0
	for _, t := range inner {
		if t.kind == tokPunct && t.text == "," {
			continue
		}
		if t.kind != tokString {
			s.note(CodeConfigUnreadable, t.line, "the match array holds something that is not a string", t.text)
			return
		}
		if position%2 == 0 {
			s.addSourceField(t.text)
		} else {
			s.addEntry(t)
		}
		position++
	}
	if position%2 != 0 {
		s.note(CodeConfigUnreadable, inner[len(inner)-1].line,
			"the match array has an odd number of strings, so the last field has no pattern", "")
	}
}

func (s *PatternSet) readDefinitions(body []token, at int) int {
	t := body[at]
	if !(t.kind == tokPunct && t.text == "{") {
		s.note(CodeConfigUnreadable, t.line, "pattern_definitions is not a hash", t.text)
		return at + 1
	}
	inner, next := hashTokens(body, at)
	i := 0
	for i < len(inner) {
		if inner[i].kind == tokPunct && inner[i].text == "," {
			i++
			continue
		}
		if i+2 >= len(inner) || inner[i+1].kind != tokArrow || inner[i+2].kind != tokString {
			s.note(CodeConfigUnreadable, inner[i].line,
				"this reader expected a name, => and a definition inside pattern_definitions", inner[i].text)
			return next
		}
		name := inner[i].text
		if !ValidPatternName(name) {
			s.note(CodeConfigUnreadable, inner[i].line,
				fmt.Sprintf("%q is not a usable pattern name", name), "")
		} else {
			s.Definitions[name] = inner[i+2].text
			s.DefinitionLines[name] = inner[i].line
		}
		i += 3
	}
	return next
}

func (s *PatternSet) addSourceField(field string) {
	for _, f := range s.SourceFields {
		if f == field {
			return
		}
	}
	s.SourceFields = append(s.SourceFields, field)
}

func (s *PatternSet) addEntry(t token) {
	s.Entries = append(s.Entries, PatternEntry{
		Index:      len(s.Entries) + 1,
		Expression: t.text,
		Line:       t.line,
	})
}

// hashTokens and arrayTokens return what is inside a { } or a [ ] starting at
// the given index, and the index just past the closing bracket.
func hashTokens(toks []token, open int) ([]token, int) { return bracketed(toks, open, "{", "}") }
func arrayTokens(toks []token, open int) ([]token, int) {
	return bracketed(toks, open, "[", "]")
}

func bracketed(toks []token, open int, opener, closer string) ([]token, int) {
	depth := 0
	var body []token
	for i := open; i < len(toks); i++ {
		if toks[i].kind == tokPunct && toks[i].text == opener {
			depth++
			if depth == 1 {
				continue
			}
		}
		if toks[i].kind == tokPunct && toks[i].text == closer {
			depth--
			if depth == 0 {
				return body, i + 1
			}
		}
		body = append(body, toks[i])
	}
	return body, len(toks)
}

// skipValue steps over a setting's value, whatever shape it is.
func skipValue(toks []token, at int) int {
	if at >= len(toks) {
		return len(toks)
	}
	switch {
	case toks[at].kind == tokPunct && toks[at].text == "{":
		_, next := hashTokens(toks, at)
		return next
	case toks[at].kind == tokPunct && toks[at].text == "[":
		_, next := arrayTokens(toks, at)
		return next
	default:
		return at + 1
	}
}
