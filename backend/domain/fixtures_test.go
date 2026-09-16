package domain

import "testing"

// The fixture library.
//
// Every definition below is one line of db/grok/ecs-v1, copied byte for byte,
// so that these tests exercise the same lookbehind, negative lookahead and
// atomic groups a real run meets rather than a simplified stand-in. That is the
// whole point: RE2 cannot compile BASE10NUM or IPV4, and if the fixtures did
// not carry the real ones the tests would pass on an engine that could not do
// the job.
//
// TestFixtureLibraryIsVerbatim in backend/store reads db/grok/ecs-v1 and fails
// if any line below has drifted from the file.
var fixturePatterns = []GrokPattern{
	{Name: "USERNAME", Definition: "[a-zA-Z0-9._-]+", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "INT", Definition: "(?:[+-]?(?:[0-9]+))", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "BASE10NUM", Definition: `(?<![0-9.+-])(?>[+-]?(?:(?:[0-9]+(?:\.[0-9]+)?)|(?:\.[0-9]+)))`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "NUMBER", Definition: "(?:%{BASE10NUM})", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "WORD", Definition: `\b\w+\b`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "NOTSPACE", Definition: `\S+`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "SPACE", Definition: `\s*`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "DATA", Definition: ".*?", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "GREEDYDATA", Definition: ".*", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "IPV4", Definition: "(?<![0-9])(?:(?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5]))(?![0-9])", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "HOUR", Definition: "(?:2[0123]|[01]?[0-9])", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "MINUTE", Definition: "(?:[0-5][0-9])", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "SECOND", Definition: "(?:(?:[0-5]?[0-9]|60)(?:[:.,][0-9]+)?)", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "TIME", Definition: "(?!<[0-9])%{HOUR}:%{MINUTE}(?::%{SECOND})(?![0-9])", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "YEAR", Definition: `(?>\d\d){1,2}`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "MONTHNUM", Definition: "(?:0?[1-9]|1[0-2])", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "MONTHDAY", Definition: "(?:(?:0[1-9])|(?:[12][0-9])|(?:3[01])|[1-9])", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "ISO8601_TIMEZONE", Definition: "(?:Z|[+-]%{HOUR}(?::?%{MINUTE}))", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "TIMESTAMP_ISO8601", Definition: "%{YEAR}-%{MONTHNUM}-%{MONTHDAY}[T ]%{HOUR}:?%{MINUTE}(?::?%{SECOND})?%{ISO8601_TIMEZONE}?", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "LOGLEVEL", Definition: "([Aa]lert|ALERT|[Tt]race|TRACE|[Dd]ebug|DEBUG|[Nn]otice|NOTICE|[Ii]nfo?(?:rmation)?|INFO?(?:RMATION)?|[Ww]arn?(?:ing)?|WARN?(?:ING)?|[Ee]rr?(?:or)?|ERR?(?:OR)?|[Cc]rit?(?:ical)?|CRIT?(?:ICAL)?|[Ff]atal|FATAL|[Ss]evere|SEVERE|EMERG(?:ENCY)?|[Ee]merg(?:ency)?)", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "POSINT", Definition: `\b(?:[1-9][0-9]*)\b`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "NONNEGINT", Definition: `\b(?:[0-9]+)\b`, Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	{Name: "QUOTEDSTRING", Definition: "(?>(?<!\\\\)(?>\"(?>\\\\.|[^\\\\\"]+)+\"|\"\"|(?>'(?>\\\\.|[^\\\\']+)+')|''|(?>`(?>\\\\.|[^\\\\`]+)+`)|``))", Citation: "logstash-patterns-core v4.3.4, patterns/ecs-v1/grok-patterns"},
	// Two of this app's own, used only by these tests: one that declares a
	// capture with a literal named group, and one that expands into itself.
	{Name: "PAIR", Definition: `(?<pair.left>\w+)=(?<pair.right>\w+)`, Citation: "written for this test"},
	{Name: "SELFISH", Definition: "a%{SELFISH}b", Citation: "written for this test"},
}

// fixtureLibrary builds the library the tests run against. Every pattern is
// active unless the caller retires one.
func fixtureLibrary(retired ...string) Library {
	out := make([]GrokPattern, 0, len(fixturePatterns))
	for _, p := range fixturePatterns {
		p.Library = LibraryECSv1
		p.Active = true
		p.Source = SourceSeed
		for _, r := range retired {
			if r == p.Name {
				p.Active = false
			}
		}
		out = append(out, p)
	}
	return NewLibrary(LibraryECSv1, out)
}

// fixtureCorpus carries one active rule per code this package can produce, so
// that a test asserting a finding is not silently passing because the corpus
// dropped it.
func fixtureCorpus(retired ...string) RuleSet {
	rules := make([]FindingRule, 0, len(AllFindingCodes))
	for i, code := range AllFindingCodes {
		active := true
		for _, r := range retired {
			if r == code {
				active = false
			}
		}
		rules = append(rules, FindingRule{
			ID:         int64(i + 1),
			Code:       code,
			Title:      "what " + code + " means",
			Tier:       tierForTestCode(code),
			LeavesOpen: "what " + code + " does not settle",
			Active:     active,
			Source:     SourceSeed,
		})
	}
	return NewRuleSet(rules)
}

// tierForTestCode mirrors the tiers the shipped seed gives each code. A test in
// backend/store asserts the two agree, so this cannot drift into fiction.
func tierForTestCode(code string) Tier {
	switch {
	case IsUnmodelledCode(code):
		return TierUnmodelled
	case code == CodeLineFellThrough, code == CodeLineBudgetSpent, code == CodeLineNotExamined:
		return TierLine
	case code == CodeFieldAlwaysEmpty, code == CodeFieldSometimesEmpty, code == CodeFieldDeclaredTwice:
		return TierField
	default:
		return TierPattern
	}
}

// findingsWithCode is what nearly every assertion below reduces to.
func findingsWithCode(rep Report, code string) []Finding {
	out := []Finding{}
	for _, f := range rep.Findings {
		if f.Code == code {
			out = append(out, f)
		}
	}
	return out
}

func mustOneFinding(t *testing.T, rep Report, code string) Finding {
	t.Helper()
	got := findingsWithCode(rep, code)
	if len(got) != 1 {
		t.Fatalf("want exactly one %s, got %d\n%s", code, len(got), rep.Text(TextOptions{Verbose: true}))
	}
	return got[0]
}

func mustNoFinding(t *testing.T, rep Report, code string) {
	t.Helper()
	if got := findingsWithCode(rep, code); len(got) != 0 {
		t.Fatalf("want no %s, got %d: %+v", code, len(got), got)
	}
}

// mustDate is the date helper the date tests use.
func mustDate(t *testing.T, s string) Date {
	t.Helper()
	got, err := ParseDate(s)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", s, err)
	}
	return got
}
