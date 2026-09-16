package domain

import (
	"sort"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

// WHICH ENGINE MATCHED, AND WHY IT MATTERS.
//
// A grok pattern is a regular expression, and regular-expression engines are
// not interchangeable. Three facts decided the one below, and each was
// established by running it rather than by reading about it:
//
//  1. Go's standard library regexp is RE2, which has no lookbehind, no
//     lookahead and no atomic groups. The shipped pattern library uses all
//     three -- BASE10NUM opens with (?<![0-9.+-])(?>, IPV4 with (?<![0-9]) --
//     so RE2 cannot compile them, and NUMBER and TIMESTAMP_ISO8601 are built on
//     those two. Run over the shipped ecs-v1 library, RE2 compiles 197 of 362
//     patterns; over legacy, 187 of 317. A tool built on it would fail on the
//     first real configuration it was pointed at.
//
//  2. github.com/dlclark/regexp2 is a backtracking engine in pure Go with
//     lookaround and atomic groups. Run over the same two libraries it compiles
//     361 of 362 and 315 of 317. The three that it does not are named in
//     KnownCompileDivergences below, with the reason for each.
//
//  3. It is NOT the engine Logstash runs. Logstash matches with Joni, a Java
//     port of Oniguruma, and the two can disagree -- on \h, on nested
//     repetition, and on other corners. So this app states which engine
//     produced a report, everywhere a report appears, and does not claim to
//     predict what a pipeline will do.
const (
	// EngineModule is the regular-expression library that does the matching.
	EngineModule = "github.com/dlclark/regexp2"
	// EngineVersion is the version of it this binary was built against. A test
	// in backend/store reads go.mod and fails if the two disagree, so this
	// string cannot go stale while still being printed on every report.
	EngineVersion = "v1.12.0"
	// TargetEngine is what Logstash matches with. It is named so that the
	// difference is on the page rather than in a footnote.
	TargetEngine = "Joni (a Java port of Oniguruma)"
)

// EngineName is how a report names the engine that produced it.
func EngineName() string { return EngineModule + " " + EngineVersion }

// EngineNote is the sentence every report carries, on the command line, in the
// interface and on the explainer. It is a constant rather than three pieces of
// copy so that the three cannot drift apart.
const EngineNote = "Matched with " + EngineModule + " " + EngineVersion +
	", a backtracking engine in Go. Logstash matches with " + TargetEngine +
	". They are different engines and can disagree, so this report says what this engine did, " +
	"not what your pipeline will do."

// CompileDivergence is one pattern in the shipped library that this engine
// cannot build, and why.
type CompileDivergence struct {
	Name    string
	Library string
	Reason  string
}

// KnownCompileDivergences is every shipped pattern that does not compile here,
// established by running the whole library through the engine.
//
// It is shipped as data, and a test in backend/store runs the library through
// the engine and fails if a pattern outside this list stops compiling OR if one
// inside it starts. A list that is merely asserted would rot the first time the
// engine or the library moved; this one cannot.
var KnownCompileDivergences = []CompileDivergence{
	{
		Name:    "RUUID",
		Library: LibraryECSv1,
		Reason:  `the definition is \h{32}, and \h is an Oniguruma shorthand for a hexadecimal digit that this engine does not have`,
	},
	{
		Name:    "RUUID",
		Library: LibraryLegacy,
		Reason:  `the definition is \h{32}, and \h is an Oniguruma shorthand for a hexadecimal digit that this engine does not have`,
	},
	{
		Name:    "SHOREWALL",
		Library: LibraryLegacy,
		Reason:  "the definition writes .?* in five places, a quantifier applied to a quantifier, which this engine refuses and Oniguruma accepts",
	},
}

// IsKnownDivergence reports whether a shipped pattern is one this engine is
// already known not to build.
func IsKnownDivergence(library, name string) bool {
	for _, d := range KnownCompileDivergences {
		if d.Library == library && d.Name == name {
			return true
		}
	}
	return false
}

// DivergenceReason returns the recorded reason, or "".
func DivergenceReason(library, name string) string {
	for _, d := range KnownCompileDivergences {
		if d.Library == library && d.Name == name {
			return d.Reason
		}
	}
	return ""
}

// --- compiling one expression ----------------------------------------------

// CompileStatus says what happened when an expression was made ready to run.
type CompileStatus string

const (
	// CompileOK means the expression was built and was tried against lines.
	CompileOK CompileStatus = "ok"
	// CompileUnresolved means a %{NAME} in it could not be resolved, so there
	// was nothing to build.
	CompileUnresolved CompileStatus = "unresolved"
	// CompileRefused means the engine refused the expanded expression.
	CompileRefused CompileStatus = "refused"
)

// Matcher is one compiled expression together with the field names its capture
// groups stand for.
//
// It holds an engine object, which is why it lives behind an interface as far
// as the report is concerned: a saved report carries counts, not matchers.
type Matcher struct {
	re     *regexp2.Regexp
	fields []DeclaredField
}

// CompileExpanded hands an expanded expression to the engine.
//
// budget is how long a single match attempt may run before it is abandoned. It
// is set here rather than at match time because the engine reads it from the
// compiled object, and a budget that is not set is an unbounded one: a
// backtracking engine on a pathological line does not return.
func CompileExpanded(source string, fields []DeclaredField, budget time.Duration) (*Matcher, error) {
	re, err := regexp2.Compile(source, regexp2.None)
	if err != nil {
		return nil, err
	}
	if budget > 0 {
		re.MatchTimeout = budget
	}
	return &Matcher{re: re, fields: fields}, nil
}

// MatchOutcome is what one match attempt produced.
type MatchOutcome struct {
	// Matched is true when the expression found the line.
	Matched bool
	// Abandoned is true when the attempt was stopped before it could answer.
	// Abandoned and Matched are never both true: an abandoned attempt says
	// nothing about the line, which is why it is counted in its own category
	// and not folded into the unmatched total.
	Abandoned bool
	// Reason is the engine's own words for why the attempt was abandoned.
	Reason string
	// Values is the captured text per declared field, in the order the fields
	// were declared. A field whose group did not take part is "" with Present
	// false.
	Values []CapturedValue
}

// CapturedValue is one field's result on one matched line.
type CapturedValue struct {
	Field string
	// Present is whether the capture group took part in the match at all.
	Present bool
	// Text is what it captured. A group that took part and captured nothing is
	// Present with an empty Text, which is a different thing from absent and is
	// counted as empty either way.
	Text string
}

// Empty reports whether this field arrived without a value, by either route.
func (c CapturedValue) Empty() bool { return !c.Present || c.Text == "" }

// matchTimeoutPrefix is how regexp2 words an abandoned attempt. It is matched
// on rather than compared to a sentinel because the library returns a plain
// formatted error and offers no sentinel to compare against; any other error
// from a match is reported with the engine's own text, unchanged.
const matchTimeoutPrefix = "match timeout"

// Match runs one line against one compiled expression.
//
// The search is unanchored, because a grok filter's is: a pattern that
// describes the middle of a line matches that line.
func (m *Matcher) Match(line string) MatchOutcome {
	found, err := m.re.FindStringMatch(line)
	if err != nil {
		reason := err.Error()
		if strings.HasPrefix(reason, matchTimeoutPrefix) {
			// The engine reports the whole input back inside the message, which
			// would put a log line into a place the report already quotes it.
			reason = "the match budget was spent before the engine could answer"
		}
		return MatchOutcome{Abandoned: true, Reason: reason}
	}
	if found == nil {
		return MatchOutcome{}
	}
	values := make([]CapturedValue, 0, len(m.fields))
	for _, f := range m.fields {
		g := found.GroupByName(f.Group)
		switch {
		case g == nil || len(g.Captures) == 0:
			values = append(values, CapturedValue{Field: f.Name, Present: false})
		default:
			values = append(values, CapturedValue{Field: f.Name, Present: true, Text: g.String()})
		}
	}
	return MatchOutcome{Matched: true, Values: values}
}

// SortedDivergenceNames is the divergence list as "library/name" strings,
// sorted. It is what the README, the interface and the explainer print, so the
// three cannot list different patterns.
func SortedDivergenceNames() []string {
	out := make([]string, 0, len(KnownCompileDivergences))
	for _, d := range KnownCompileDivergences {
		out = append(out, d.Library+"/"+d.Name)
	}
	sort.Strings(out)
	return out
}
