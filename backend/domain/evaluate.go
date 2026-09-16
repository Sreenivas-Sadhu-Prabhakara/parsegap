package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// EvaluateInput is everything one run needs. Both texts are passed in as
// strings: this package opens nothing, so the caller decides where the bytes
// came from and the whole evaluator is testable with no files and no database.
type EvaluateInput struct {
	PatternSetText string
	PatternSetName string
	LogText        string
	LogName        string
	// Library is the shipped corpus the %{NAME} references resolve against.
	Library Library
	// Corpus decides what may be said. An observation whose code it does not
	// carry, or whose rule is retired, is dropped.
	Corpus RuleSet
	// Settings are the budgets and caps the run is carried out under.
	Settings RunSettings
	// Now is the clock the run budget is measured against. Leave it nil and
	// time.Now is used; a test supplies its own so that the budget is exercised
	// without waiting for it.
	Now func() time.Time
}

// Evaluate runs one pattern set against one log and returns the report.
//
// Three halves, deliberately separate, because two of them must be able to be
// wrong without the third being wrong with them:
//
//   - the reader in patternset.go decides what the ordered set IS, and says so
//     loudly when the configuration is not one;
//   - the expander and the engine decide which expressions can be run at all. A
//     pattern that did not compile is never counted as zero hits: zero hits is
//     a measurement, and no measurement was taken;
//   - the corpus decides what is said about any of it. An observation whose
//     code is not in the corpus is dropped, which is what lets a reader switch a
//     whole class of finding off without a new version of this app.
func Evaluate(in EvaluateInput) Report {
	settings := in.Settings
	now := in.Now
	if now == nil {
		now = time.Now
	}

	rep := Report{
		PatternSetName:      in.PatternSetName,
		LogName:             in.LogName,
		Library:             in.Library.Name(),
		Engine:              EngineName(),
		EngineNote:          EngineNote,
		CoverageBp:          ShareUnknown,
		CoverageNumerator:   "lines a pattern matched",
		CoverageDenominator: "lines the run answered",
		TierCounts:          map[Tier]int{},
		LogBytes:            len(in.LogText),
		LogLimitBytes:       settings.MaxLogBytes,
		PatternSetBytes:     len(in.PatternSetText),
		PatternSetLimit:     settings.MaxPatternSetBytes,
		RulesConsidered:     in.Corpus.ActiveCount(),
		PatternsConsidered:  in.Library.ActiveCount(),
	}

	// A file nothing read is not a clean file. Reporting "no findings" for
	// something that was never opened is the worst answer available, so the
	// size refusals happen before anything else and produce no verdicts at all.
	if settings.MaxPatternSetBytes > 0 && len(in.PatternSetText) > settings.MaxPatternSetBytes {
		rep.PatternSetTooLarge = true
		rep.NeutralReason = fmt.Sprintf("the pattern set is %d bytes and this app reads at most %d",
			len(in.PatternSetText), settings.MaxPatternSetBytes)
		return rep
	}
	if settings.MaxLogBytes > 0 && len(in.LogText) > settings.MaxLogBytes {
		rep.LogTooLarge = true
		rep.NeutralReason = fmt.Sprintf("the log is %d bytes and this app reads at most %d",
			len(in.LogText), settings.MaxLogBytes)
		return rep
	}

	set := ParsePatternSet(in.PatternSetText, in.PatternSetName)
	rep.Form = set.Form
	rep.Modelled = set.Modelled()
	rep.SourceFields = set.SourceFields
	rep.InlineDefinitions = len(set.Definitions)

	raw := []Finding{}
	for _, note := range set.Notes {
		raw = append(raw, Finding{
			Code:         note.Code,
			LocationKind: LocationPatternSet,
			LocationName: set.Name,
			LocationLine: note.Line,
			Detail:       note.Detail,
			Excerpt:      note.Excerpt,
		})
	}

	// Inline pattern_definitions are layered over the shipped library for this
	// run only. They are the user's own and are never written to the corpus.
	lib := in.Library
	if len(set.Definitions) > 0 {
		lib = withInlineDefinitions(in.Library, set.Definitions)
	}

	budget := time.Duration(settings.MatchBudgetMs) * time.Millisecond
	entries, matchers, entryFindings := compileEntries(set, lib, budget, settings.ExcerptChars)
	raw = append(raw, entryFindings...)

	lines := SplitLines(in.LogText)
	rep.LineCount = len(lines)

	compiled := 0
	for _, e := range entries {
		if e.Compiled() {
			compiled++
		}
	}
	rep.CompiledEntryCount = compiled
	rep.PartialSet = compiled < len(entries)
	if rep.PartialSet {
		// A ratio has to name its own basis. With a pattern missing from the
		// chain this is no longer "what share of the log the set covers": the
		// first-match-wins order is broken where the missing pattern sat, so a
		// line this app handed to a later pattern might have gone to the one
		// that would not build.
		rep.CoverageNumerator = fmt.Sprintf("lines matched by the %d of %d patterns that compiled",
			compiled, len(entries))
	}

	// Degenerate inputs render a neutral state, never a spurious verdict. Both
	// guards are here, each with its own fixture: a log with no lines, and a set
	// where nothing compiled. In either case the run happens, the findings about
	// the patterns still stand, and no coverage figure and no never-fired verdict
	// is produced, because neither would be a measurement of anything.
	switch {
	case len(lines) == 0:
		rep.NeutralReason = "the log holds no lines, so nothing was matched against"
	case len(entries) == 0:
		rep.NeutralReason = "no expression was read out of the pattern set, so nothing was tried against the log"
	case compiled == 0:
		rep.NeutralReason = "no expression in the set compiled, so nothing was tried against the log"
	default:
		rep.OK = true
	}

	// Findings about the log, and about patterns that were tried and did not
	// fire, are only produced for a run that actually happened.
	if rep.OK {
		abandoned := runLines(&rep, entries, matchers, lines, settings, now)
		raw = append(raw, lineFindings(&rep, entries, lines, settings, abandoned)...)
	}
	raw = append(raw, fieldFindings(entries, set)...)

	rep.Entries = entries
	rep.PatternsUsed = countUsedNames(entries)
	for _, e := range entries {
		if e.Hits > 0 {
			rep.FiredEntryCount++
		}
	}

	// The corpus has the last word.
	kept := make([]Finding, 0, len(raw))
	for _, f := range raw {
		rule, ok := in.Corpus.Lookup(f.Code)
		if !ok {
			continue
		}
		f.Tier = rule.Tier
		f.Title = rule.Title
		f.LeavesOpen = rule.LeavesOpen
		f.Excerpt = truncateRunes(f.Excerpt, settings.ExcerptChars)
		kept = append(kept, f)
	}
	kept = sortFindings(kept)

	// A finding that withholds the coverage figure withholds it whether or not
	// the corpus still carries a rule for it. The model being wrong is a fact
	// about the configuration, not about what this app chooses to say, so a
	// reader who retires PGP-CFG-CONDITIONAL stops seeing the finding and still
	// does not get a percentage.
	if !rep.Modelled {
		rep.CoverageBp = ShareUnknown
	}

	if settings.MaxFindings > 0 && len(kept) > settings.MaxFindings {
		kept = kept[:settings.MaxFindings]
		rep.Truncated = true
		rep.TruncatedAt = settings.MaxFindings
	}
	for _, f := range kept {
		if f.Tier.Known() {
			rep.TierCounts[f.Tier]++
		} else {
			rep.TierCounts[0]++
		}
	}
	rep.Findings = kept
	return rep
}

// withInlineDefinitions returns a library with the configuration's own
// pattern_definitions layered over it, as Logstash does.
func withInlineDefinitions(base Library, defs map[string]string) Library {
	merged := make([]GrokPattern, 0, base.Len()+len(defs))
	merged = append(merged, base.All()...)
	for name, def := range defs {
		merged = append(merged, GrokPattern{
			Library:    base.Name(),
			Name:       name,
			Definition: def,
			Citation:   "defined inline by the pattern set",
			Active:     true,
			Source:     SourceUser,
		})
	}
	return NewLibrary(base.Name(), merged)
}

// compileEntries expands and compiles every expression in the set.
//
// It returns one EntryReport per expression whatever happened to it, so an
// expression that could not be built still appears in the report with a status
// that says why, instead of disappearing or appearing with a hit count of zero.
func compileEntries(set PatternSet, lib Library, budget time.Duration, excerptChars int) ([]EntryReport, []*Matcher, []Finding) {
	entries := make([]EntryReport, 0, len(set.Entries))
	matchers := make([]*Matcher, 0, len(set.Entries))
	findings := []Finding{}

	for _, entry := range set.Entries {
		er := EntryReport{
			Index:      entry.Index,
			Expression: entry.Expression,
			Line:       entry.Line,
			ShareBp:    ShareUnknown,
		}
		at := func(code, detail string) Finding {
			return Finding{
				Code:         code,
				LocationKind: LocationPatternSet,
				LocationName: set.Name,
				LocationLine: entry.Line,
				EntryIndex:   entry.Index,
				Detail:       detail,
				Excerpt:      truncateRunes(entry.Expression, excerptChars),
			}
		}

		if len(entry.Expression) > MaxExpressionChars {
			er.Status = CompileRefused
			er.Reason = fmt.Sprintf("the expression is %d characters and this app expands at most %d",
				len(entry.Expression), MaxExpressionChars)
			entries = append(entries, er)
			matchers = append(matchers, nil)
			findings = append(findings, at(CodePatternCompileFailed, er.Reason))
			continue
		}

		exp := Expand(entry.Expression, lib)
		er.RegexSource = exp.Source
		er.UnknownNames = exp.UnknownNames
		er.RetiredNames = exp.RetiredNames
		er.RecursiveNames = exp.RecursiveNames
		er.UsedNames = exp.UsedNames
		er.DuplicateNames = DuplicateFieldNames(exp.Fields)
		for _, f := range exp.Fields {
			er.Fields = append(er.Fields, FieldReport{Name: f.Name, Converter: f.Converter})
		}

		if !exp.Resolved() {
			er.Status = CompileUnresolved
			reasons := []string{}
			if len(exp.UnknownNames) > 0 {
				reasons = append(reasons, "not in the "+lib.Name()+" library: %{"+strings.Join(exp.UnknownNames, "}, %{")+"}")
				findings = append(findings, at(CodePatternUnknownName,
					"the expression names %{"+strings.Join(exp.UnknownNames, "}, %{")+"}, which the "+lib.Name()+" library does not carry"))
			}
			if len(exp.RetiredNames) > 0 {
				reasons = append(reasons, "retired here: %{"+strings.Join(exp.RetiredNames, "}, %{")+"}")
				findings = append(findings, at(CodePatternRetiredName,
					"the expression names %{"+strings.Join(exp.RetiredNames, "}, %{")+"}, which is in the library and has been retired"))
			}
			if len(exp.RecursiveNames) > 0 {
				reasons = append(reasons, "expands into itself: %{"+strings.Join(exp.RecursiveNames, "}, %{")+"}")
				findings = append(findings, at(CodePatternRecursiveName,
					"%{"+strings.Join(exp.RecursiveNames, "}, %{")+"} expands into itself"))
			}
			er.Reason = strings.Join(reasons, "; ")
			entries = append(entries, er)
			matchers = append(matchers, nil)
			continue
		}

		fields := make([]DeclaredField, len(exp.Fields))
		copy(fields, exp.Fields)
		matcher, err := CompileExpanded(exp.Source, fields, budget)
		if err != nil {
			er.Status = CompileRefused
			er.Reason = err.Error()
			entries = append(entries, er)
			matchers = append(matchers, nil)
			findings = append(findings, at(CodePatternCompileFailed,
				EngineModule+" refused it: "+shortEngineError(err.Error())))
			continue
		}

		er.Status = CompileOK
		entries = append(entries, er)
		matchers = append(matchers, matcher)

		for _, name := range er.DuplicateNames {
			findings = append(findings, at(CodeFieldDeclaredTwice,
				"the expression declares the field "+name+" more than once"))
		}
	}
	return entries, matchers, findings
}

// shortEngineError cuts the engine's message down to its first line and drops
// the copy of the whole expression it appends, which the report already quotes.
func shortEngineError(msg string) string {
	if i := strings.Index(msg, " in `"); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.TrimPrefix(msg, "error parsing regexp: ")
	return truncateRunes(strings.TrimSpace(msg), 200)
}

// runLines is the matching itself: every line against every compiled expression
// in order, first match wins.
func runLines(rep *Report, entries []EntryReport, matchers []*Matcher, lines []string, settings RunSettings, now func() time.Time) abandonedLines {
	clusters := newClusterBuilder(settings)
	started := now()
	runBudget := time.Duration(settings.RunBudgetMs) * time.Millisecond

	fieldStats := make([][]FieldReport, len(entries))
	for i := range entries {
		fieldStats[i] = make([]FieldReport, len(entries[i].Fields))
		for j := range entries[i].Fields {
			fieldStats[i][j] = entries[i].Fields[j]
		}
	}

	abandoned := abandonedLines{counts: map[string]int{}, first: map[string]Exemplar{}}

	// abandonedAt[i] is how many lines were abandoned while expression i was
	// being tried. Every expression AFTER i was never reached on those lines,
	// which is what stops a pattern nothing ever asked about being called dead
	// weight further down.
	abandonedAt := make([]int, len(entries))

	for idx, text := range lines {
		lineNo := idx + 1

		// Two caps, both of which leave the remaining lines in a category of
		// their own. Nothing at all is known about a line that was not looked
		// at, so it is excluded from the coverage denominator rather than
		// counted against the pattern set.
		if settings.MaxLines > 0 && rep.Examined >= settings.MaxLines {
			rep.NotExamined = len(lines) - idx
			rep.NotExaminedReason = fmt.Sprintf("the run examines at most %d lines", settings.MaxLines)
			break
		}
		if runBudget > 0 && now().Sub(started) > runBudget {
			rep.NotExamined = len(lines) - idx
			rep.NotExaminedReason = fmt.Sprintf("the run ran past its budget of %d ms", settings.RunBudgetMs)
			break
		}

		rep.Examined++
		matchedAt := -1
		abandonReason := ""
		for i := range entries {
			if matchers[i] == nil {
				continue
			}
			outcome := matchers[i].Match(text)
			if outcome.Abandoned {
				// The engine was asked and did not answer. This line is not a
				// miss for this expression, and it is not anything at all for
				// the expressions after it: the loop stops here.
				entries[i].AbandonedOn++
				abandonedAt[i]++
				abandonReason = outcome.Reason
				break
			}
			entries[i].Tried++
			if !outcome.Matched {
				continue
			}
			matchedAt = i
			for j, v := range outcome.Values {
				if j >= len(fieldStats[i]) {
					break
				}
				switch {
				case !v.Present:
					fieldStats[i][j].Absent++
				case v.Text == "":
					fieldStats[i][j].Empty++
				default:
					fieldStats[i][j].Filled++
				}
			}
			break
		}

		switch {
		case abandonReason != "":
			rep.Abandoned++
			shape := NormaliseShape(text, settings.ShapeChars)
			abandoned.counts[shape]++
			if _, seen := abandoned.first[shape]; !seen {
				abandoned.first[shape] = Exemplar{Line: lineNo, Text: truncateRunes(text, settings.ExcerptChars)}
			}
		case matchedAt >= 0:
			rep.Matched++
			entries[matchedAt].Hits++
		default:
			rep.Unmatched++
			clusters.add(lineNo, text)
		}
	}

	notReached := 0
	for i := range entries {
		entries[i].Fields = fieldStats[i]
		entries[i].ShareBp = ShareOf(entries[i].Hits, rep.Answered())
		entries[i].NotReachedBudget = notReached
		notReached += abandonedAt[i]
	}

	rep.Clusters, rep.ClustersOmitted, rep.ClusterLinesOmitted = clusters.clusters(settings.MaxClusters)
	// The denominator is the lines the run ANSWERED, not the lines it examined.
	// A line whose matching was abandoned on the budget was neither matched nor
	// ruled out -- every surface of this app says so, including the rule text
	// for PGP-LINE-BUDGET-SPENT -- so counting it as a line the pattern set
	// failed to cover would contradict the app's own sentence. It is left out
	// of the figure for the same reason a line that was never examined is, and
	// every surface that prints the figure prints how many were left out.
	rep.CoverageBp = ShareOf(rep.Matched, rep.Answered())
	return abandoned
}

// abandonedLines gathers the lines whose matching ran out of budget, by shape,
// so that forty thousand pathological lines become one finding rather than
// forty thousand.
type abandonedLines struct {
	counts map[string]int
	first  map[string]Exemplar
}

// lineFindings turns the run's line counts into findings.
func lineFindings(rep *Report, entries []EntryReport, lines []string, settings RunSettings, abandoned abandonedLines) []Finding {
	out := []Finding{}

	for _, c := range rep.Clusters {
		excerpt := ""
		if len(c.Exemplars) > 0 {
			excerpt = c.Exemplars[0].Text
		}
		out = append(out, Finding{
			Code:         CodeLineFellThrough,
			LocationKind: LocationLog,
			LocationName: rep.LogName,
			LocationLine: c.FirstLine,
			Detail: fmt.Sprintf("%s of this shape reached the end of the set without matching: %s",
				plural(c.Count, "line", "lines"), c.Shape),
			Excerpt: excerpt,
		})
	}

	shapes := make([]string, 0, len(abandoned.counts))
	for s := range abandoned.counts {
		shapes = append(shapes, s)
	}
	sort.Slice(shapes, func(i, j int) bool {
		if abandoned.counts[shapes[i]] != abandoned.counts[shapes[j]] {
			return abandoned.counts[shapes[i]] > abandoned.counts[shapes[j]]
		}
		return shapes[i] < shapes[j]
	})
	for _, s := range shapes {
		first := abandoned.first[s]
		out = append(out, Finding{
			Code:         CodeLineBudgetSpent,
			LocationKind: LocationLog,
			LocationName: rep.LogName,
			LocationLine: first.Line,
			Detail: fmt.Sprintf("%s of this shape ran past the %d ms match budget and were abandoned: %s",
				plural(abandoned.counts[s], "line", "lines"), settings.MatchBudgetMs, s),
			Excerpt: first.Text,
		})
	}

	if rep.NotExamined > 0 {
		firstUnexamined := rep.Examined + 1
		excerpt := ""
		if firstUnexamined-1 < len(lines) && firstUnexamined >= 1 {
			excerpt = truncateRunes(lines[firstUnexamined-1], settings.ExcerptChars)
		}
		out = append(out, Finding{
			Code:         CodeLineNotExamined,
			LocationKind: LocationLog,
			LocationName: rep.LogName,
			LocationLine: firstUnexamined,
			Detail: fmt.Sprintf("%s were never looked at: %s",
				plural(rep.NotExamined, "line", "lines"), rep.NotExaminedReason),
			Excerpt: excerpt,
		})
	}

	// A pattern that was tried and never fired.
	//
	// Three zeros exist and only one of them is this finding:
	//
	//   - an expression that did not compile has a hit count of zero because no
	//     measurement was taken;
	//   - an expression no line ever got an answer from -- every attempt on it,
	//     or on an earlier expression, ran out of budget -- has a hit count of
	//     zero for the same reason;
	//   - an expression that WAS answered, or that lines reached the set for and
	//     an earlier pattern won first, has a hit count of zero because it is a
	//     measurement. That one is this finding.
	//
	// Calling either of the first two dead weight would tell a reader to delete
	// a pattern that works in production, which is the one verdict this app must
	// never reach by accident. The count in the sentence is the number of lines
	// this expression was ANSWERED on, not the number the run examined, because
	// those stop being the same number the moment anything is abandoned.
	for _, e := range entries {
		if !e.Compiled() || e.Hits > 0 {
			continue
		}
		// Of the lines examined, the ones that neither reached this expression
		// nor were answered by it because a match attempt was abandoned. If
		// that accounts for all of them, nothing was learned about this
		// expression and there is no verdict to give.
		budget := e.AbandonedOn + e.NotReachedBudget
		wonEarlier := rep.Examined - e.Tried - budget
		if wonEarlier < 0 {
			wonEarlier = 0
		}
		if e.Tried == 0 && wonEarlier == 0 {
			continue
		}
		detail := fmt.Sprintf("pattern %d compiled and was tried against %s, and won none of them",
			e.Index, plural(e.Tried, "line", "lines"))
		if e.Tried == 0 {
			detail = fmt.Sprintf("pattern %d compiled and won no line: %s reached the set and an earlier pattern matched each of them first",
				e.Index, plural(wonEarlier, "line", "lines"))
		}
		if e.NotReachedBudget > 0 {
			detail += fmt.Sprintf("; %s never reached it, because an earlier pattern's attempt ran out of budget first",
				plural(e.NotReachedBudget, "line", "lines"))
		}
		if e.AbandonedOn > 0 {
			detail += fmt.Sprintf("; %s ran past the budget on this pattern itself and were neither matched nor ruled out",
				plural(e.AbandonedOn, "line", "lines"))
		}
		out = append(out, Finding{
			Code:         CodePatternNeverFired,
			LocationKind: LocationPatternSet,
			LocationName: rep.PatternSetName,
			LocationLine: e.Line,
			EntryIndex:   e.Index,
			Detail:       detail,
			Excerpt:      e.Expression,
		})
	}
	return out
}

// fieldFindings reports declared captures that did not arrive.
func fieldFindings(entries []EntryReport, set PatternSet) []Finding {
	out := []Finding{}
	for _, e := range entries {
		if !e.Compiled() || e.Hits == 0 {
			continue
		}
		for _, f := range e.Fields {
			missing := f.Missing()
			if missing == 0 {
				continue
			}
			code := CodeFieldSometimesEmpty
			detail := fmt.Sprintf("%s declares %s, and %d of the %s it matched gave it no value",
				ordinalPattern(e.Index), f.Name, missing, plural(e.Hits, "line", "lines"))
			if f.Filled == 0 {
				code = CodeFieldAlwaysEmpty
				detail = fmt.Sprintf("%s declares %s, and none of the %s it matched gave it a value",
					ordinalPattern(e.Index), f.Name, plural(e.Hits, "line", "lines"))
			}
			out = append(out, Finding{
				Code:         code,
				LocationKind: LocationPatternSet,
				LocationName: set.Name,
				LocationLine: e.Line,
				EntryIndex:   e.Index,
				Detail:       detail,
				Excerpt:      e.Expression,
			})
		}
	}
	return out
}

func ordinalPattern(index int) string { return fmt.Sprintf("pattern %d", index) }

func countUsedNames(entries []EntryReport) int {
	seen := map[string]bool{}
	for _, e := range entries {
		for _, n := range e.UsedNames {
			seen[n] = true
		}
	}
	return len(seen)
}

// sortFindings puts the report in the order a reader wants it: tier first, then
// the place in the input, then the code, so that two runs over the same inputs
// print the same report.
func sortFindings(f []Finding) []Finding {
	out := make([]Finding, len(f))
	copy(out, f)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Tier != b.Tier {
			return a.Tier < b.Tier
		}
		if a.LocationKind != b.LocationKind {
			return a.LocationKind < b.LocationKind
		}
		if a.LocationLine != b.LocationLine {
			return a.LocationLine < b.LocationLine
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Detail < b.Detail
	})
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
