package domain

import "testing"

func TestParsePatternSetList(t *testing.T) {
	src := "# an ordered set, one per line\n" +
		"\n" +
		"%{IPV4:client.ip} %{WORD:verb}\n" +
		"%{GREEDYDATA:message}\n"
	set := ParsePatternSet(src, "patterns.txt")

	if set.Form != FormList {
		t.Fatalf("form = %q, want %q", set.Form, FormList)
	}
	if !set.Modelled() {
		t.Fatalf("a plain list is the model this app evaluates; notes: %+v", set.Notes)
	}
	if len(set.Entries) != 2 {
		t.Fatalf("entries = %d, want 2: %+v", len(set.Entries), set.Entries)
	}
	if set.Entries[0].Line != 3 || set.Entries[0].Index != 1 {
		t.Errorf("first entry at line %d index %d, want line 3 index 1", set.Entries[0].Line, set.Entries[0].Index)
	}
	if set.Entries[1].Line != 4 {
		t.Errorf("second entry at line %d, want 4", set.Entries[1].Line)
	}
}

func TestParsePatternSetLogstashHappyPath(t *testing.T) {
	src := `filter {
  grok {
    match => { "message" => [
      "%{IPV4:client.ip} %{WORD:verb}",
      "%{GREEDYDATA:message}"
    ] }
  }
}
`
	set := ParsePatternSet(src, "nginx.conf")
	if set.Form != FormLogstash {
		t.Fatalf("form = %q, want %q", set.Form, FormLogstash)
	}
	if !set.Modelled() {
		t.Fatalf("a single grok filter with break_on_match left alone IS the model; notes: %+v", set.Notes)
	}
	if len(set.Entries) != 2 {
		t.Fatalf("entries = %d, want 2: %+v", len(set.Entries), set.Entries)
	}
	if set.Entries[0].Expression != "%{IPV4:client.ip} %{WORD:verb}" {
		t.Errorf("first expression = %q", set.Entries[0].Expression)
	}
	if set.Entries[0].Line != 4 {
		t.Errorf("first expression anchored at line %d, want 4", set.Entries[0].Line)
	}
	assertStrings(t, "source fields", set.SourceFields, []string{"message"})
}

func TestParsePatternSetLogstashSingleStringMatch(t *testing.T) {
	set := ParsePatternSet(`grok { match => { "message" => "%{WORD:w}" } }`, "one.conf")
	if len(set.Entries) != 1 || set.Entries[0].Expression != "%{WORD:w}" {
		t.Fatalf("entries = %+v", set.Entries)
	}
	if !set.Modelled() {
		t.Fatalf("notes: %+v", set.Notes)
	}
}

func TestParsePatternSetLogstashFlatArrayMatch(t *testing.T) {
	set := ParsePatternSet(`grok { match => [ "message", "%{WORD:a}", "message", "%{WORD:b}" ] }`, "flat.conf")
	if len(set.Entries) != 2 {
		t.Fatalf("entries = %+v", set.Entries)
	}
	assertStrings(t, "expressions",
		[]string{set.Entries[0].Expression, set.Entries[1].Expression},
		[]string{"%{WORD:a}", "%{WORD:b}"})
}

// Everything below is the amendment's scope rule: a configuration that is not
// an ordered, first-match-wins list must say so rather than have a percentage
// printed over it.
func TestParsePatternSetRefusesToModelWhatItCannot(t *testing.T) {
	tests := []struct {
		name string
		src  string
		code string
	}{
		{
			name: "a conditional",
			src: `filter {
  if [type] == "nginx" {
    grok { match => { "message" => "%{WORD:w}" } }
  }
}`,
			code: CodeConfigConditional,
		},
		{
			name: "a second grok filter",
			src: `filter {
  grok { match => { "message" => "%{WORD:a}" } }
  grok { match => { "message" => "%{WORD:b}" } }
}`,
			code: CodeConfigSecondGrok,
		},
		{
			name: "break_on_match turned off",
			src: `filter {
  grok {
    match => { "message" => "%{WORD:a}" }
    break_on_match => false
  }
}`,
			code: CodeConfigBreakOnMatch,
		},
		{
			name: "another filter plugin in the same file",
			src: `filter {
  mutate { gsub => [ "message", "x", "y" ] }
  grok { match => { "message" => "%{WORD:a}" } }
}`,
			code: CodeConfigOtherFilter,
		},
		{
			name: "dissect, which is another filter plugin",
			src: `filter {
  dissect { mapping => { "message" => "%{a} %{b}" } }
  grok { match => { "message" => "%{WORD:a}" } }
}`,
			code: CodeConfigOtherFilter,
		},
		{
			name: "a patterns_dir this app has not been given",
			src: `grok {
  patterns_dir => ["/etc/logstash/patterns"]
  match => { "message" => "%{MYTHING:a}" }
}`,
			code: CodeConfigPatternsDir,
		},
		{
			name: "more than one source field",
			src: `grok {
  match => { "message" => "%{WORD:a}", "syslog_message" => "%{WORD:b}" }
}`,
			code: CodeConfigSecondField,
		},
		{
			name: "a match setting this reader cannot place",
			src: `grok {
  match => someref
}`,
			code: CodeConfigUnreadable,
		},
		{
			// A configuration with no grok filter at all is still a
			// configuration. Read as one expression per line it would become a
			// list of "patterns" -- `filter {`, `if ... {`, `}` -- and would be
			// given a coverage percentage of something nobody wrote.
			name: "a conditional and no grok filter anywhere",
			src: `filter {
  if [service] == "checkout" {
    mutate { add_tag => ["checkout"] }
  }
}`,
			code: CodeConfigConditional,
		},
		{
			name: "a dissect filter and no grok filter anywhere",
			src: `filter {
  dissect {
    mapping => { "message" => "%{ts} %{+ts} %{level} %{msg}" }
  }
}`,
			code: CodeConfigUnreadable,
		},
		{
			name: "a bare plugin block and no grok filter anywhere",
			src:  `mutate { gsub => [ "message", "x", "y" ] }`,
			code: CodeConfigUnreadable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set := ParsePatternSet(tc.src, "x.conf")
			if set.Modelled() {
				t.Fatalf("this configuration was modelled as an ordered list; notes: %+v", set.Notes)
			}
			found := false
			for _, n := range set.Notes {
				if n.Code == tc.code {
					found = true
				}
			}
			if !found {
				t.Fatalf("want a %s note, got %+v", tc.code, set.Notes)
			}
		})
	}
}

// break_on_match => true is the default and is NOT a note: saying so would tell
// a reader their configuration is unmodelled when it is exactly the one this
// app models.
func TestBreakOnMatchTrueIsNotANote(t *testing.T) {
	set := ParsePatternSet(`grok {
  match => { "message" => "%{WORD:a}" }
  break_on_match => true
}`, "x.conf")
	if !set.Modelled() {
		t.Fatalf("notes: %+v", set.Notes)
	}
}

func TestInlinePatternDefinitionsAreRead(t *testing.T) {
	set := ParsePatternSet(`grok {
  pattern_definitions => { "MYTHING" => "[a-z]+" }
  match => { "message" => "%{MYTHING:thing}" }
}`, "inline.conf")
	if !set.Modelled() {
		t.Fatalf("notes: %+v", set.Notes)
	}
	if set.Definitions["MYTHING"] != "[a-z]+" {
		t.Fatalf("definitions = %+v", set.Definitions)
	}
}

func TestConfigStringIsReadExactlyAsWritten(t *testing.T) {
	// Logstash processes \\ \" \' \n \r \t \0 only when config.support_escapes
	// is on, and that setting is off by default: AST::String#compile returns
	// text_value[1...-1] untouched otherwise (logstash v8.15.0, config_ast.rb;
	// the default is in docs/static/settings-file.asciidoc). A backslash-quote
	// still does not end the string, because the grammar says
	// '"' ( '\"' / !'"' . )* '"'. So the expression that is tested here is the
	// expression a default Logstash compiles, byte for byte.
	set := ParsePatternSet(`grok { match => { "message" => "\d+ \"q\" \\ \t x" } }`, "esc.conf")
	if len(set.Entries) != 1 {
		t.Fatalf("entries = %+v", set.Entries)
	}
	want := `\d+ \"q\" \\ \t x`
	if set.Entries[0].Expression != want {
		t.Errorf("expression = %q, want %q", set.Entries[0].Expression, want)
	}
}

// The escaping question is not academic: it decides which regular expression is
// tested, and therefore the coverage figure. A double backslash is a literal
// backslash to a default Logstash, not an escape.
func TestADoubleBackslashIsALiteralBackslashAsInDefaultLogstash(t *testing.T) {
	set := ParsePatternSet(`filter { grok { match => { "message" => "%{WORD:a}\\.%{WORD:b}" } } }`, "esc.conf")
	if len(set.Entries) != 1 {
		t.Fatalf("entries = %+v", set.Entries)
	}
	if want := `%{WORD:a}\\.%{WORD:b}`; set.Entries[0].Expression != want {
		t.Errorf("expression = %q, want %q", set.Entries[0].Expression, want)
	}
}

func TestAHashInsideAStringIsNotAComment(t *testing.T) {
	set := ParsePatternSet(`grok { match => { "message" => "%{WORD:a}#%{WORD:b}" } }`, "hash.conf")
	if len(set.Entries) != 1 || set.Entries[0].Expression != "%{WORD:a}#%{WORD:b}" {
		t.Fatalf("entries = %+v", set.Entries)
	}
}

// A configuration with no grok filter in it is read as a configuration, not as
// a list of expressions, and produces no entries at all. Every line of it
// becoming a "pattern" is the defect this guards: `}` is not a pattern, and a
// report that calls it one goes on to tell a reader it compiled, was tried and
// won nothing.
func TestAConfigurationWithNoGrokFilterYieldsNoPatterns(t *testing.T) {
	src := `filter {
  if [service] == "checkout" {
    mutate { add_tag => ["checkout"] }
  }
}`
	set := ParsePatternSet(src, "cond.conf")
	if set.Form != FormLogstash {
		t.Fatalf("form = %q, want %q", set.Form, FormLogstash)
	}
	if len(set.Entries) != 0 {
		t.Fatalf("entries = %+v, want none", set.Entries)
	}
	if set.Modelled() {
		t.Fatalf("this configuration was modelled; notes: %+v", set.Notes)
	}
}

// The commonest real file a user will point this at is a whole pipeline: an
// input, one grok filter, an output. It IS the ordered, first-match-wins set
// this app evaluates, and it gets its coverage figure. A `beats` input and an
// `elasticsearch` output are not filters and cannot rewrite a line between
// filters, so calling them filters would be both a false sentence and a refusal
// to answer the question the user asked.
func TestAWholePipelineWithOneGrokFilterIsModelled(t *testing.T) {
	src := `input { beats { port => 5044 } }
filter { grok { match => { "message" => "%{WORD:a}" } } }
output { elasticsearch { hosts => ["http://es:9200"] } }`
	set := ParsePatternSet(src, "pipeline.conf")
	if !set.Modelled() {
		t.Fatalf("a plain pipeline was refused a coverage figure; notes: %+v", set.Notes)
	}
	if len(set.Entries) != 1 || set.Entries[0].Expression != "%{WORD:a}" {
		t.Fatalf("entries = %+v", set.Entries)
	}
	for _, n := range set.Notes {
		if n.Code == CodeConfigOtherFilter {
			t.Errorf("a plugin outside the filter section was called a filter: %+v", n)
		}
	}
}

// A plugin inside the filter section still withholds the figure, because that
// one really can change a line before grok sees it.
func TestAFilterPluginInsideAWholePipelineIsStillNoted(t *testing.T) {
	src := `input { beats { port => 5044 } }
filter {
  mutate { gsub => [ "message", "x", "y" ] }
  grok { match => { "message" => "%{WORD:a}" } }
}
output { elasticsearch { hosts => ["http://es:9200"] } }`
	set := ParsePatternSet(src, "pipeline.conf")
	if set.Modelled() {
		t.Fatalf("a mutate before grok was modelled; notes: %+v", set.Notes)
	}
	notes := 0
	for _, n := range set.Notes {
		if n.Code == CodeConfigOtherFilter {
			notes++
			if n.Detail != `the filter "mutate" sits in the same configuration` {
				t.Errorf("note names the wrong plugin: %s", n.Detail)
			}
		}
	}
	if notes != 1 {
		t.Errorf("other-filter notes = %d, want exactly 1 (the mutate)", notes)
	}
}

// A list of expressions is still read as a list, including one holding braces:
// a repetition like \d{2,4} tokenises as a word followed by a brace, which is
// why the configuration test asks for a setting arrow inside the block and not
// merely for a block.
func TestAListOfExpressionsWithBracesIsStillAList(t *testing.T) {
	src := "%{WORD:a}\\d{2,4}\na{2}b\n"
	set := ParsePatternSet(src, "patterns.txt")
	if set.Form != FormList {
		t.Fatalf("form = %q, want %q; notes %+v", set.Form, FormList, set.Notes)
	}
	if len(set.Entries) != 2 {
		t.Fatalf("entries = %+v", set.Entries)
	}
}
