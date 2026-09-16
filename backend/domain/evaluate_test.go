package domain

import (
	"strings"
	"testing"
	"time"
)

// run is the shape every case below uses: a pattern set, a log, the fixture
// library and corpus, and the shipped settings unless the case changes them.
func run(t *testing.T, patternSet, log string, tweak func(*EvaluateInput)) Report {
	t.Helper()
	in := EvaluateInput{
		PatternSetText: patternSet,
		PatternSetName: "patterns.txt",
		LogText:        log,
		LogName:        "app.log",
		Library:        fixtureLibrary(),
		Corpus:         fixtureCorpus(),
		Settings:       DefaultRunSettings(),
	}
	if tweak != nil {
		tweak(&in)
	}
	return Evaluate(in)
}

const accessLog = `10.0.0.7 GET 200
10.0.0.8 POST 201
10.0.0.9 GET 404
`

// THE CLEAN INPUT. A pattern set that covers its log, compiles, fires and fills
// every field it declares must produce nothing at all. Without this case every
// other assertion below could be satisfied by an app that reports something
// about everything.
func TestACleanRunProducesNoFindings(t *testing.T) {
	rep := run(t, "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n", accessLog, nil)

	if n := rep.Count(); n != 0 {
		t.Fatalf("a clean run produced %d findings:\n%s", n, rep.Text(TextOptions{Verbose: true}))
	}
	if !rep.OK {
		t.Fatalf("OK = false: %s", rep.NeutralReason)
	}
	if !rep.Modelled {
		t.Fatal("a one-expression list is the model this app evaluates")
	}
	if rep.LineCount != 3 || rep.Examined != 3 || rep.Matched != 3 || rep.Unmatched != 0 {
		t.Errorf("lines: %d total, %d examined, %d matched, %d unmatched",
			rep.LineCount, rep.Examined, rep.Matched, rep.Unmatched)
	}
	if rep.CoverageBp != 10000 {
		t.Errorf("coverage = %d bp (%s), want 10000", rep.CoverageBp, rep.CoveragePercent())
	}
	if rep.Entries[0].Hits != 3 || rep.Entries[0].ShareBp != 10000 {
		t.Errorf("entry 1: %d hits, %d bp", rep.Entries[0].Hits, rep.Entries[0].ShareBp)
	}
}

func TestCoverageIsMatchedOverExaminedAndNamesBothSides(t *testing.T) {
	log := accessLog + "something else entirely\n"
	rep := run(t, "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n", log, nil)

	if rep.Matched != 3 || rep.Unmatched != 1 || rep.Examined != 4 {
		t.Fatalf("matched %d, unmatched %d, examined %d", rep.Matched, rep.Unmatched, rep.Examined)
	}
	if rep.CoverageBp != 7500 {
		t.Errorf("coverage = %d bp, want 7500", rep.CoverageBp)
	}
	if rep.CoverageNumerator == "" || rep.CoverageDenominator == "" {
		t.Error("a ratio must name its numerator and its denominator")
	}
	text := rep.Text(TextOptions{})
	if !strings.Contains(text, "75.00%") ||
		!strings.Contains(text, rep.CoverageNumerator) ||
		!strings.Contains(text, rep.CoverageDenominator) {
		t.Errorf("the printed report does not name what was divided by what:\n%s", text)
	}
}

// THE LOUD FAILURE THE AMENDMENT ASKS FOR. A pattern that does not compile is
// its own category and is never counted as a zero-hit dead weight, because
// telling somebody to delete a pattern that works in production is a false
// claim.
func TestAPatternThatDoesNotCompileIsItsOwnCategoryAndIsNeverCalledDeadWeight(t *testing.T) {
	// \h is an Oniguruma shorthand this engine does not have. It is exactly the
	// divergence the shipped RUUID pattern hits.
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n" + `\h{32}` + "\n"
	rep := run(t, set, accessLog, nil)

	f := mustOneFinding(t, rep, CodePatternCompileFailed)
	if f.EntryIndex != 2 || f.LocationLine != 2 || f.LocationKind != LocationPatternSet {
		t.Errorf("the finding is anchored at %s entry %d line %d", f.LocationKind, f.EntryIndex, f.LocationLine)
	}
	if !strings.Contains(f.Detail, EngineModule) {
		t.Errorf("the finding does not name the engine that refused it: %q", f.Detail)
	}
	if f.LeavesOpen == "" {
		t.Error("a compile failure must say what it does not settle")
	}

	// The whole point: no never-fired verdict about the pattern that was never
	// tried.
	for _, nf := range findingsWithCode(rep, CodePatternNeverFired) {
		if nf.EntryIndex == 2 {
			t.Fatalf("a pattern that never compiled was reported as never fired: %+v", nf)
		}
	}
	if rep.Entries[1].Compiled() {
		t.Error("entry 2 reported itself compiled")
	}
	if rep.CompiledEntryCount != 1 {
		t.Errorf("compiled = %d, want 1", rep.CompiledEntryCount)
	}
}

func TestAnUnknownPatternNameIsItsOwnCategory(t *testing.T) {
	rep := run(t, "%{NOSUCHPATTERN:x}\n", accessLog, nil)
	f := mustOneFinding(t, rep, CodePatternUnknownName)
	if !strings.Contains(f.Detail, "NOSUCHPATTERN") {
		t.Errorf("detail = %q", f.Detail)
	}
	mustNoFinding(t, rep, CodePatternNeverFired)
	if rep.OK {
		t.Error("a set where nothing compiled must render the neutral state")
	}
	if rep.CoverageBp != ShareUnknown {
		t.Errorf("coverage = %d, want ShareUnknown", rep.CoverageBp)
	}
}

func TestARetiredPatternNameIsToldApartFromAnUnknownOne(t *testing.T) {
	rep := run(t, "%{WORD:w}\n", accessLog, func(in *EvaluateInput) {
		in.Library = fixtureLibrary("WORD")
	})
	f := mustOneFinding(t, rep, CodePatternRetiredName)
	if !strings.Contains(f.Detail, "retired") {
		t.Errorf("detail = %q", f.Detail)
	}
	mustNoFinding(t, rep, CodePatternUnknownName)
}

func TestARecursivePatternNameIsReported(t *testing.T) {
	rep := run(t, "%{SELFISH}\n", accessLog, nil)
	mustOneFinding(t, rep, CodePatternRecursiveName)
}

func TestAPatternThatCompiledAndWonNothingIsReportedAsNeverFired(t *testing.T) {
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n" +
		"%{LOGLEVEL:level} never happens here\n"
	rep := run(t, set, accessLog, nil)

	f := mustOneFinding(t, rep, CodePatternNeverFired)
	if f.EntryIndex != 2 {
		t.Errorf("entry index = %d, want 2", f.EntryIndex)
	}
	if !strings.Contains(f.LeavesOpen, "shadow") && !strings.Contains(f.LeavesOpen, "does not settle") {
		// The fixture corpus uses a stand-in wording; the shipped one names
		// shadowing. Either way it must carry something.
		if f.LeavesOpen == "" {
			t.Error("a never-fired finding must say what it does not settle")
		}
	}
}

// FIRST MATCH WINS, which is what break_on_match's default means. A line that
// two patterns could match goes to the earlier one, and the later one's share is
// of what reached it -- not of the whole log.
func TestFirstMatchWins(t *testing.T) {
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n%{GREEDYDATA:rest}\n"
	rep := run(t, set, accessLog+"a line only the catch-all takes\n", nil)

	if rep.Entries[0].Hits != 3 {
		t.Errorf("first pattern hits = %d, want 3", rep.Entries[0].Hits)
	}
	if rep.Entries[1].Hits != 1 {
		t.Errorf("catch-all hits = %d, want 1", rep.Entries[1].Hits)
	}
	if rep.Unmatched != 0 {
		t.Errorf("unmatched = %d, want 0", rep.Unmatched)
	}
}

func TestUnmatchedLinesAreClusteredByShapeAndAnchoredToARealLine(t *testing.T) {
	log := `10.0.0.7 GET 200
this is not an access line at all
10.0.0.8 POST 201
this is not an access line at all
completely different text here
`
	rep := run(t, "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n", log, nil)

	if rep.Unmatched != 3 {
		t.Fatalf("unmatched = %d, want 3", rep.Unmatched)
	}
	if len(rep.Clusters) != 2 {
		t.Fatalf("clusters = %d, want 2: %+v", len(rep.Clusters), rep.Clusters)
	}
	if rep.Clusters[0].Count != 2 || rep.Clusters[0].FirstLine != 2 {
		t.Errorf("first cluster: %d lines, first at %d", rep.Clusters[0].Count, rep.Clusters[0].FirstLine)
	}
	found := findingsWithCode(rep, CodeLineFellThrough)
	if len(found) != 2 {
		t.Fatalf("fall-through findings = %d, want 2", len(found))
	}
	if found[0].LocationKind != LocationLog || found[0].LocationName != "app.log" || found[0].LocationLine != 2 {
		t.Errorf("finding anchored at %s %s:%d", found[0].LocationKind, found[0].LocationName, found[0].LocationLine)
	}
	if found[0].Excerpt == "" {
		t.Error("a fall-through finding must quote one real line")
	}
}

// THE THIRD CATEGORY. A line whose matching ran out of budget says nothing about
// the pattern set, so it is counted apart from the unmatched lines rather than
// folded into them.
func TestALineThatRunsPastItsBudgetIsItsOwnCategory(t *testing.T) {
	// A classic catastrophic backtracker. On this input it does not finish in
	// any time a person would wait, so the budget is what stops it.
	set := `^(a+)+$` + "\n"
	log := strings.Repeat("a", 40) + "!\n"
	rep := run(t, set, log, func(in *EvaluateInput) {
		in.Settings.MatchBudgetMs = 50
	})

	if rep.Abandoned != 1 {
		t.Fatalf("abandoned = %d, want 1 (matched %d, unmatched %d)", rep.Abandoned, rep.Matched, rep.Unmatched)
	}
	if rep.Unmatched != 0 {
		t.Errorf("an abandoned line was counted as unmatched: unmatched = %d", rep.Unmatched)
	}
	f := mustOneFinding(t, rep, CodeLineBudgetSpent)
	if f.LocationLine != 1 || f.LocationKind != LocationLog {
		t.Errorf("finding anchored at %s:%d", f.LocationKind, f.LocationLine)
	}
	// Coverage is over the lines the run ANSWERED, and this line was not one of
	// them: the attempt was stopped, so the line was neither matched nor ruled
	// out. That is what the rule beside the finding says in the words a reader
	// sees, so counting the line as a line the pattern set failed to cover would
	// contradict it. With the only line abandoned there is nothing to divide by
	// and there is no figure at all -- not a zero, which would be a measurement.
	if rep.Examined != 1 || rep.Abandoned != 1 {
		t.Errorf("examined = %d, abandoned = %d", rep.Examined, rep.Abandoned)
	}
	if rep.Answered() != 0 || rep.CoverageBp != ShareUnknown {
		t.Errorf("answered = %d, coverage = %d bp, want no figure", rep.Answered(), rep.CoverageBp)
	}
	if text := rep.Text(TextOptions{}); !strings.Contains(text, "no coverage figure") {
		t.Errorf("a run that answered nothing still printed a figure:\n%s", text)
	}
}

// A line abandoned on the budget is left out of the coverage denominator, and
// the figure says so beside itself rather than leaving a reader to work out why
// the division does not use the number of lines examined.
func TestAbandonedLinesAreOutOfTheCoverageDenominatorAndSaidToBe(t *testing.T) {
	set := "^(a+)+$\n%{WORD:[log][word]}\n"
	log := strings.Repeat(strings.Repeat("a", 40)+"!\n", 2) + "hello world\nhello there\nhello again\n"
	rep := run(t, set, log, func(in *EvaluateInput) {
		in.Settings.MatchBudgetMs = 50
	})

	if rep.Examined != 5 || rep.Abandoned != 2 || rep.Matched != 3 {
		t.Fatalf("examined %d, abandoned %d, matched %d", rep.Examined, rep.Abandoned, rep.Matched)
	}
	// Three of the five lines were answered, and all three matched. The other
	// two determined nothing, so they are in neither half of the division.
	if rep.Answered() != 3 || rep.CoverageBp != 10000 {
		t.Errorf("answered = %d, coverage = %d bp, want 3 and 10000", rep.Answered(), rep.CoverageBp)
	}
	text := rep.Text(TextOptions{})
	if !strings.Contains(text, "= 3 ÷ 3") {
		t.Errorf("the printed division does not use the answered lines:\n%s", text)
	}
	if !strings.Contains(text, "2 of the 5 lines examined ran past the match budget") {
		t.Errorf("the figure does not say what was left out of it:\n%s", text)
	}
	// The first pattern was answered on the three ordinary lines and abandoned
	// on the two pathological ones, so it IS a never-fired verdict -- and the
	// sentence says three, the number of lines it was actually answered on, not
	// five, and names the two it never answered.
	f := mustOneFinding(t, rep, CodePatternNeverFired)
	if !strings.Contains(f.Detail, "tried against 3 lines") {
		t.Errorf("never-fired detail counts lines it was never answered on: %s", f.Detail)
	}
	if !strings.Contains(f.Detail, "2 lines ran past the budget on this pattern itself") {
		t.Errorf("never-fired detail does not say what it was never answered on: %s", f.Detail)
	}
}

// THE TIMEOUT FORM OF THE SILENT DEAD PATTERN. A pattern the run never reached,
// because every attempt before it ran out of budget, has a hit count of zero
// that is not a measurement. Calling it dead weight would tell a reader to
// delete a pattern that matches every line in the file.
func TestAPatternNothingEverReachedIsNotCalledDeadWeight(t *testing.T) {
	set := "^(a+)+$\n%{GREEDYDATA:[event][original]}\n"
	log := strings.Repeat(strings.Repeat("a", 40)+"!\n", 3)
	rep := run(t, set, log, func(in *EvaluateInput) {
		in.Settings.MatchBudgetMs = 50
	})

	if rep.Examined != 3 || rep.Abandoned != 3 {
		t.Fatalf("examined %d, abandoned %d", rep.Examined, rep.Abandoned)
	}
	if rep.Entries[1].Tried != 0 || rep.Entries[1].NotReachedBudget != 3 {
		t.Fatalf("second pattern: tried %d, not reached %d",
			rep.Entries[1].Tried, rep.Entries[1].NotReachedBudget)
	}
	if found := findingsWithCode(rep, CodePatternNeverFired); len(found) != 0 {
		t.Fatalf("never-fired findings = %d, want 0: %+v", len(found), found)
	}
	if text := rep.Text(TextOptions{}); strings.Contains(text, "was tried against 3 lines") {
		t.Errorf("a pattern that was tried against no line is said to have been tried against three:\n%s", text)
	}
}

// THE FOURTH CATEGORY. Nothing at all is known about a line that was not looked
// at, so it is excluded from the denominator instead of counted as unmatched.
func TestLinesBeyondTheCapAreNotExaminedAndNotCountedAgainstTheSet(t *testing.T) {
	rep := run(t, "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n", accessLog, func(in *EvaluateInput) {
		in.Settings.MaxLines = 2
	})

	if rep.LineCount != 3 || rep.Examined != 2 || rep.NotExamined != 1 {
		t.Fatalf("lines %d, examined %d, not examined %d", rep.LineCount, rep.Examined, rep.NotExamined)
	}
	if rep.Matched != 2 || rep.Unmatched != 0 {
		t.Errorf("matched %d, unmatched %d", rep.Matched, rep.Unmatched)
	}
	if rep.CoverageBp != 10000 {
		t.Errorf("coverage = %d bp, want 10000 over the 2 lines actually examined", rep.CoverageBp)
	}
	f := mustOneFinding(t, rep, CodeLineNotExamined)
	if f.LocationLine != 3 {
		t.Errorf("the finding points at line %d, want the first line nobody looked at, 3", f.LocationLine)
	}
	if !strings.Contains(f.Detail, "at most 2 lines") {
		t.Errorf("detail does not say which cap stopped the run: %q", f.Detail)
	}
}

func TestTheRunBudgetAlsoLeavesLinesUnexamined(t *testing.T) {
	// A clock the test drives, so the budget is exercised without waiting for
	// it and the result does not depend on how fast this machine is.
	base := time.Unix(0, 0)
	calls := 0
	rep := run(t, "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n", accessLog, func(in *EvaluateInput) {
		in.Settings.RunBudgetMs = 10
		in.Now = func() time.Time {
			calls++
			// The first call starts the clock; from the third line on, the
			// budget has been spent.
			return base.Add(time.Duration(calls-1) * 8 * time.Millisecond)
		}
	})
	if rep.NotExamined == 0 {
		t.Fatalf("the run budget left nothing unexamined: examined %d of %d", rep.Examined, rep.LineCount)
	}
	f := mustOneFinding(t, rep, CodeLineNotExamined)
	if !strings.Contains(f.Detail, "budget") {
		t.Errorf("detail = %q", f.Detail)
	}
}

// DEGENERATE INPUTS RENDER A NEUTRAL STATE, NEVER A VERDICT.
func TestDegenerateInputs(t *testing.T) {
	t.Run("a log with no lines", func(t *testing.T) {
		rep := run(t, "%{WORD:w}\n", "", nil)
		if rep.OK {
			t.Fatal("a log with no lines is not a run")
		}
		if rep.CoverageBp != ShareUnknown {
			t.Errorf("coverage = %d, want ShareUnknown", rep.CoverageBp)
		}
		mustNoFinding(t, rep, CodePatternNeverFired)
		mustNoFinding(t, rep, CodeLineFellThrough)
		if !strings.Contains(rep.Text(TextOptions{}), "no coverage figure") {
			t.Errorf("the printed report does not say why there is no figure:\n%s", rep.Text(TextOptions{}))
		}
	})

	t.Run("a set where nothing compiled", func(t *testing.T) {
		rep := run(t, "%{NOSUCHPATTERN}\n", accessLog, nil)
		if rep.OK {
			t.Fatal("nothing compiled, so nothing was run")
		}
		mustNoFinding(t, rep, CodePatternNeverFired)
		if rep.CoverageBp != ShareUnknown {
			t.Errorf("coverage = %d", rep.CoverageBp)
		}
	})

	t.Run("an empty pattern set", func(t *testing.T) {
		rep := run(t, "# nothing but a comment\n", accessLog, nil)
		if rep.OK {
			t.Fatal("an empty set compiles nothing")
		}
		if len(rep.Entries) != 0 {
			t.Errorf("entries = %d", len(rep.Entries))
		}
	})

	t.Run("a log larger than the app reads", func(t *testing.T) {
		rep := run(t, "%{WORD:w}\n", accessLog, func(in *EvaluateInput) {
			in.Settings.MaxLogBytes = 5
		})
		if !rep.LogTooLarge {
			t.Fatal("the log was read after all")
		}
		if rep.Count() != 0 {
			t.Errorf("a file nothing read produced %d findings", rep.Count())
		}
		text := rep.Text(TextOptions{})
		if !strings.Contains(text, "nothing was examined") {
			t.Errorf("the report reads as if the set were fine:\n%s", text)
		}
	})

	t.Run("a pattern set larger than the app reads", func(t *testing.T) {
		rep := run(t, "%{WORD:w}\n", accessLog, func(in *EvaluateInput) {
			in.Settings.MaxPatternSetBytes = 3
		})
		if !rep.PatternSetTooLarge {
			t.Fatal("the pattern set was read after all")
		}
		if rep.Count() != 0 {
			t.Errorf("a file nothing read produced %d findings", rep.Count())
		}
	})
}

// A configuration this app cannot model produces NO coverage figure, on every
// route: the number, the rendered percentage and the printed report.
func TestAnUnmodelledConfigurationCarriesNoCoverageFigure(t *testing.T) {
	set := `filter {
  if [type] == "nginx" {
    grok { match => { "message" => "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}" } }
  }
}`
	rep := run(t, set, accessLog, nil)

	if rep.Modelled {
		t.Fatal("a conditional was modelled as an ordered list")
	}
	if rep.CoverageBp != ShareUnknown {
		t.Errorf("coverage = %d bp, want no figure at all", rep.CoverageBp)
	}
	if rep.CoveragePercent() != "—" {
		t.Errorf("coverage renders as %q", rep.CoveragePercent())
	}
	text := rep.Text(TextOptions{})
	if strings.Contains(text, "%)") || strings.Contains(text, "coverage: 1") {
		t.Errorf("a percentage was printed over a configuration this app cannot model:\n%s", text)
	}
	mustOneFinding(t, rep, CodeConfigConditional)
	// The counts are still there, because they are true; it is the RATIO that
	// would be a claim about a pipeline this app cannot see.
	if rep.Matched != 3 {
		t.Errorf("matched = %d; the counts are still real", rep.Matched)
	}
}

// And retiring the rule stops the FINDING, not the withholding. The model being
// wrong is a fact about the configuration, not about what this app chooses to
// say.
func TestRetiringTheConditionalRuleDoesNotBringTheCoverageFigureBack(t *testing.T) {
	set := `filter {
  if [type] == "nginx" {
    grok { match => { "message" => "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}" } }
  }
}`
	rep := run(t, set, accessLog, func(in *EvaluateInput) {
		in.Corpus = fixtureCorpus(CodeConfigConditional)
	})
	mustNoFinding(t, rep, CodeConfigConditional)
	if rep.CoverageBp != ShareUnknown {
		t.Errorf("coverage = %d bp, want no figure", rep.CoverageBp)
	}
}

func TestADeclaredFieldThatNeverArrivesIsReported(t *testing.T) {
	// The optional group never participates on these lines.
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}(?: %{WORD:extra})?\n"
	rep := run(t, set, accessLog, nil)

	f := mustOneFinding(t, rep, CodeFieldAlwaysEmpty)
	if !strings.Contains(f.Detail, "extra") {
		t.Errorf("detail = %q", f.Detail)
	}
	if f.EntryIndex != 1 {
		t.Errorf("entry index = %d", f.EntryIndex)
	}
	var extra FieldReport
	for _, fr := range rep.Entries[0].Fields {
		if fr.Name == "extra" {
			extra = fr
		}
	}
	if extra.Absent != 3 || extra.Filled != 0 {
		t.Errorf("extra: %d absent, %d empty, %d filled", extra.Absent, extra.Empty, extra.Filled)
	}
}

func TestADeclaredFieldThatSometimesArrivesIsToldApart(t *testing.T) {
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}(?: %{WORD:extra})?\n"
	log := accessLog + "10.0.0.9 GET 500 tail\n"
	rep := run(t, set, log, nil)

	mustNoFinding(t, rep, CodeFieldAlwaysEmpty)
	f := mustOneFinding(t, rep, CodeFieldSometimesEmpty)
	if !strings.Contains(f.Detail, "3 of the 4 lines") {
		t.Errorf("detail = %q", f.Detail)
	}
}

func TestADuplicateFieldNameIsReportedWithItsEngineCaveat(t *testing.T) {
	rep := run(t, "%{WORD:a} %{WORD:a} %{NONNEGINT:b}\n", "x y 1\n", nil)
	f := mustOneFinding(t, rep, CodeFieldDeclaredTwice)
	if !strings.Contains(f.Detail, "more than once") {
		t.Errorf("detail = %q", f.Detail)
	}
	if f.LeavesOpen == "" {
		t.Error("the engines-disagree caveat is the whole value of this finding")
	}
}

// THE CORPUS HAS THE LAST WORD. Retiring a rule stops its findings with no code
// change, which is what makes the seeded rows the product.
func TestRetiringARuleStopsItsFindings(t *testing.T) {
	log := accessLog + "something else entirely\n"
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n"

	with := run(t, set, log, nil)
	if len(findingsWithCode(with, CodeLineFellThrough)) != 1 {
		t.Fatalf("the fall-through finding is missing before the rule is retired")
	}
	without := run(t, set, log, func(in *EvaluateInput) {
		in.Corpus = fixtureCorpus(CodeLineFellThrough)
	})
	mustNoFinding(t, without, CodeLineFellThrough)
	// The clusters are still computed and still shown; it is the FINDING the
	// corpus governs.
	if len(without.Clusters) != 1 {
		t.Errorf("clusters = %d, want 1", len(without.Clusters))
	}
}

func TestInlineDefinitionsAreUsedForThisRunOnly(t *testing.T) {
	set := `grok {
  pattern_definitions => { "SHOUT" => "[A-Z]+" }
  match => { "message" => "%{SHOUT:word} %{NONNEGINT:n}" }
}`
	rep := run(t, set, "HELLO 12\n", nil)
	if !rep.OK {
		t.Fatalf("the inline definition was not used: %s", rep.NeutralReason)
	}
	if rep.Matched != 1 {
		t.Fatalf("matched = %d", rep.Matched)
	}
	if rep.InlineDefinitions != 1 {
		t.Errorf("inline definitions = %d", rep.InlineDefinitions)
	}
	mustNoFinding(t, rep, CodePatternUnknownName)
}

func TestEveryReportNamesTheEngineThatProducedIt(t *testing.T) {
	rep := run(t, "%{WORD:w}\n", accessLog, nil)
	if rep.Engine != EngineName() {
		t.Errorf("Engine = %q, want %q", rep.Engine, EngineName())
	}
	for _, want := range []string{EngineModule, EngineVersion, TargetEngine} {
		if !strings.Contains(rep.EngineNote, want) {
			t.Errorf("the engine note does not mention %q: %q", want, rep.EngineNote)
		}
	}
	if !strings.Contains(rep.Text(TextOptions{}), EngineModule) {
		t.Error("the printed report does not name the engine")
	}
}

func TestFindingsAreCappedAndSayTheyWere(t *testing.T) {
	var log strings.Builder
	for i := 0; i < 10; i++ {
		log.WriteString("unmatched shape " + strings.Repeat("x", i) + "\n")
	}
	rep := run(t, "%{IPV4:ip}\n", log.String(), func(in *EvaluateInput) {
		in.Settings.MaxFindings = 3
	})
	if !rep.Truncated || rep.TruncatedAt != 3 {
		t.Fatalf("truncated = %v at %d", rep.Truncated, rep.TruncatedAt)
	}
	if rep.Count() != 3 {
		t.Fatalf("findings = %d", rep.Count())
	}
	if !strings.Contains(rep.Text(TextOptions{}), "the list stops at 3 findings") {
		t.Error("a truncated report must say it was truncated")
	}
}

func TestTheSameInputsProduceTheSameReportTwice(t *testing.T) {
	log := accessLog + "one\ntwo\none\n"
	set := "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}\n"
	a := run(t, set, log, nil)
	b := run(t, set, log, nil)
	if a.Text(TextOptions{Verbose: true}) != b.Text(TextOptions{Verbose: true}) {
		t.Error("two runs over the same inputs printed different reports")
	}
}
