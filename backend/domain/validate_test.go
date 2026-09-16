package domain

import (
	"strings"
	"testing"
)

func TestRunInputValidate(t *testing.T) {
	ok := RunInput{
		Reference:      "RUN-0001",
		Title:          "nginx access, Tuesday",
		PatternSetName: "nginx.conf",
		LogName:        "access.log",
		RunDate:        mustDate(t, "2026-09-16"),
		Library:        LibraryECSv1,
		PatternSetText: "%{WORD:w}",
		LogText:        "hello\n",
	}
	if errs := ok.Validate(); !errs.OK() {
		t.Fatalf("a good input was rejected: %v", errs)
	}

	tests := []struct {
		name  string
		mut   func(*RunInput)
		field string
	}{
		{"no reference", func(in *RunInput) { in.Reference = "" }, "reference"},
		{"reference too long", func(in *RunInput) { in.Reference = strings.Repeat("x", 41) }, "reference"},
		{"no title", func(in *RunInput) { in.Title = "  " }, "title"},
		{"no pattern set name", func(in *RunInput) { in.PatternSetName = "" }, "patternSetName"},
		{"no log name", func(in *RunInput) { in.LogName = "" }, "logName"},
		{"no library", func(in *RunInput) { in.Library = "" }, "library"},
		{"no pattern set text", func(in *RunInput) { in.PatternSetText = "" }, "patternSetText"},
		{"no log text", func(in *RunInput) { in.LogText = "" }, "logText"},
		{"an impossible date", func(in *RunInput) { in.RunDate = Date{Year: 2026, Month: 13, Day: 1} }, "runDate"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := ok
			tc.mut(&in)
			errs := in.Validate()
			if errs.OK() {
				t.Fatalf("%s was accepted", tc.name)
			}
			if _, named := errs[tc.field]; !named {
				t.Errorf("the rejection does not name %q: %v", tc.field, errs)
			}
		})
	}
}

// The sample badge cannot be put on real work, or it stops meaning anything in
// either direction.
func TestARealRunCannotTakeTheSampleMarker(t *testing.T) {
	in := RunInput{
		Reference:      SampleReferencePrefix + "0001",
		Title:          "a real run",
		PatternSetName: "nginx.conf",
		LogName:        "access.log",
		RunDate:        mustDate(t, "2026-09-16"),
		Library:        LibraryECSv1,
		PatternSetText: "%{WORD:w}",
		LogText:        "hello\n",
	}
	errs := in.Validate()
	if errs.OK() {
		t.Fatal("a real run was allowed to take the sample marker")
	}
	if !strings.Contains(errs["reference"], SampleReferencePrefix) {
		t.Errorf("the rejection does not name the marker: %v", errs)
	}
}

func TestRunIsSample(t *testing.T) {
	if !(Run{Reference: SampleReferencePrefix + "0001"}).IsSample() {
		t.Error("a seeded sample did not report itself as one")
	}
	if (Run{Reference: "RUN-0001"}).IsSample() {
		t.Error("a real run reported itself as a sample")
	}
}

func TestValidateSettingValue(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		value  int64
		wantOK bool
	}{
		{"a sensible budget", SettingMatchBudgetMs, 250, true},
		{"zero is never a setting", SettingMatchBudgetMs, 0, false},
		{"negative is never a setting", SettingMaxLines, -1, false},
		{"a budget beyond what anybody would wait for", SettingMatchBudgetMs, 60001, false},
		{"a log size the save path cannot hold", SettingMaxLogBytes, MaxLogChars + 1, false},
		{"a log size the save path can hold", SettingMaxLogBytes, MaxLogChars, true},
		{"an unknown key", "no_such_setting", 1, false},
		{"an excerpt longer than the column", SettingExcerptChars, 2001, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateSettingValue(tc.key, tc.value)
			if errs.OK() != tc.wantOK {
				t.Errorf("ValidateSettingValue(%q, %d) = %v, want ok=%v", tc.key, tc.value, errs, tc.wantOK)
			}
		})
	}
}

// The read limit and the save limit are the same figure. When they were not, a
// file between the two was read, reported on in full, and then refused at the
// save with a limit the interface had said was something else.
func TestTheReadLimitIsTheSaveLimit(t *testing.T) {
	if DefaultMaxLogBytes != MaxLogChars {
		t.Errorf("the log read limit is %d and the save limit is %d", DefaultMaxLogBytes, MaxLogChars)
	}
	if DefaultMaxPatternSetBytes != MaxPatternSetChars {
		t.Errorf("the pattern-set read limit is %d and the save limit is %d",
			DefaultMaxPatternSetBytes, MaxPatternSetChars)
	}
}

func TestRunSettingsFromFallsBackRatherThanZeroing(t *testing.T) {
	got := RunSettingsFrom([]RunSetting{
		{Key: SettingMatchBudgetMs, ValueInt: 10},
		{Key: SettingMaxLines, ValueInt: 0},   // not a value; the default stands
		{Key: "no_such_setting", ValueInt: 5}, // ignored
	})
	if got.MatchBudgetMs != 10 {
		t.Errorf("MatchBudgetMs = %d, want 10", got.MatchBudgetMs)
	}
	if got.MaxLines != DefaultMaxLines {
		t.Errorf("MaxLines = %d, want the default %d", got.MaxLines, DefaultMaxLines)
	}
	if got.ExcerptChars != DefaultExcerptChars {
		t.Errorf("ExcerptChars = %d, want the default %d", got.ExcerptChars, DefaultExcerptChars)
	}
}

func TestFindingRuleUpdateValidate(t *testing.T) {
	ok := FindingRuleUpdate{Title: "a meaning", Tier: TierPattern, LeavesOpen: "what it does not settle"}
	if errs := ok.Validate(); !errs.OK() {
		t.Fatalf("a good rule edit was rejected: %v", errs)
	}
	tests := []struct {
		name  string
		mut   func(*FindingRuleUpdate)
		field string
	}{
		{"no title", func(u *FindingRuleUpdate) { u.Title = "" }, "title"},
		{"a tier off the scale", func(u *FindingRuleUpdate) { u.Tier = 9 }, "tier"},
		{"a tier below the scale", func(u *FindingRuleUpdate) { u.Tier = 0 }, "tier"},
		{"nothing left open", func(u *FindingRuleUpdate) { u.LeavesOpen = "" }, "leavesOpen"},
		{"a title longer than the column", func(u *FindingRuleUpdate) { u.Title = strings.Repeat("x", 201) }, "title"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			u := ok
			tc.mut(&u)
			errs := u.Validate()
			if errs.OK() {
				t.Fatalf("%s was accepted", tc.name)
			}
			if _, named := errs[tc.field]; !named {
				t.Errorf("the rejection does not name %q: %v", tc.field, errs)
			}
		})
	}
}

func TestGrokPatternUpdateValidate(t *testing.T) {
	ok := GrokPatternUpdate{Definition: `\d+`, Citation: "written by me on Tuesday"}
	if errs := ok.Validate(); !errs.OK() {
		t.Fatalf("a good pattern edit was rejected: %v", errs)
	}
	if errs := (GrokPatternUpdate{Definition: "", Citation: "x"}).Validate(); errs.OK() {
		t.Error("an empty definition was accepted")
	}
	if errs := (GrokPatternUpdate{Definition: "x", Citation: ""}).Validate(); errs.OK() {
		t.Error("a pattern with no stated source was accepted")
	}
}

func TestValidPatternName(t *testing.T) {
	good := []string{"WORD", "BASE10NUM", "MY-THING", "a_b", "AT@THING"}
	bad := []string{"", "has space", "has{brace", "has:colon", strings.Repeat("x", 65)}
	for _, s := range good {
		if !ValidPatternName(s) {
			t.Errorf("ValidPatternName(%q) = false", s)
		}
	}
	for _, s := range bad {
		if ValidPatternName(s) {
			t.Errorf("ValidPatternName(%q) = true", s)
		}
	}
}

func TestTierLabelsAreDistinctAndAnUnknownTierSaysSo(t *testing.T) {
	seen := map[string]bool{}
	for t2 := Tier(TierLowest); t2 <= Tier(TierHighest); t2++ {
		if !t2.Known() {
			t.Errorf("tier %d is inside the scale and reports itself unknown", t2)
		}
		if seen[t2.Label()] {
			t.Errorf("two tiers share the label %q", t2.Label())
		}
		seen[t2.Label()] = true
	}
	if Tier(9).Known() {
		t.Error("tier 9 reported itself known")
	}
	if !strings.Contains(Tier(9).Label(), "outside") {
		t.Errorf("an off-scale tier renders as %q", Tier(9).Label())
	}
}

func TestSourceProvenance(t *testing.T) {
	if !SourceSeed.IsDefault() || SourceUser.IsDefault() {
		t.Error("provenance is the wrong way round")
	}
	if !SourceSeed.Valid() || !SourceUser.Valid() || Source("other").Valid() {
		t.Error("Source.Valid accepts the wrong set")
	}
}
