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

func TestConfigStringEscaping(t *testing.T) {
	// Logstash unescapes \\ \" \' \n \r \t and leaves every other backslash
	// sequence alone, which is what lets a grok pattern carry \d and \s without
	// doubling them. Getting this wrong in either direction changes which
	// expression was tested.
	set := ParsePatternSet(`grok { match => { "message" => "\d+ \"q\" \\ \t x" } }`, "esc.conf")
	if len(set.Entries) != 1 {
		t.Fatalf("entries = %+v", set.Entries)
	}
	want := "\\d+ \"q\" \\ \t x"
	if set.Entries[0].Expression != want {
		t.Errorf("expression = %q, want %q", set.Entries[0].Expression, want)
	}
}

func TestAHashInsideAStringIsNotAComment(t *testing.T) {
	set := ParsePatternSet(`grok { match => { "message" => "%{WORD:a}#%{WORD:b}" } }`, "hash.conf")
	if len(set.Entries) != 1 || set.Entries[0].Expression != "%{WORD:a}#%{WORD:b}" {
		t.Fatalf("entries = %+v", set.Entries)
	}
}
