package domain

import (
	"strconv"
	"strings"
	"time"
)

// Finding is one thing the report says, anchored to a place in what the user
// put in, with the part it does not settle stated beside it.
//
// Title and LeavesOpen are copied from the corpus row at the moment the report
// was produced, not joined at read time. A saved report keeps the words it was
// made under: re-wording a rule changes what the NEXT report says, never what
// an old one said.
type Finding struct {
	Code string
	Tier Tier
	// Title is what this finding means, from the corpus.
	Title string
	// LeavesOpen is what it does NOT settle, from the corpus. It is printed
	// beside every finding, on the command line and in the interface, because a
	// finding without it invites a conclusion the finding cannot support.
	LeavesOpen string
	// LocationKind is which of the two inputs this is about.
	LocationKind string
	// LocationName is that input's file name, as the user gave it.
	LocationName string
	// LocationLine is the line inside it, or 0 where the finding is about the
	// input as a whole.
	LocationLine int
	// EntryIndex is the 1-based position of the pattern this is about, or 0.
	EntryIndex int
	// Detail is the specific sentence for this occurrence.
	Detail string
	// Excerpt is the text the finding points at, cut to the excerpt setting.
	Excerpt string
}

// Location kinds.
const (
	LocationPatternSet = "pattern-set"
	LocationLog        = "log"
	LocationRun        = "run"
)

// Where renders the anchor the way the command line prints it, which is the
// shape editors and scripts already understand.
func (f Finding) Where() string {
	name := f.LocationName
	if name == "" {
		name = "(unnamed)"
	}
	if f.LocationLine > 0 {
		return name + ":" + strconv.Itoa(f.LocationLine)
	}
	return name
}

// FieldReport is one declared capture and what arrived in it.
type FieldReport struct {
	Name      string
	Converter string
	// Filled is how many matched lines produced a non-empty value.
	Filled int
	// Empty is how many produced a group that took part and captured nothing.
	Empty int
	// Absent is how many produced a group that did not take part at all.
	Absent int
}

// Missing is how many matched lines gave this field no value, by either route.
func (f FieldReport) Missing() int { return f.Empty + f.Absent }

// EntryReport is one expression of the set and what it did.
type EntryReport struct {
	Index      int
	Expression string
	Line       int
	Status     CompileStatus
	// Reason is the engine's or the expander's own words when Status is not ok.
	Reason string
	// RegexSource is the expanded expression that was handed to the engine. It
	// is kept so that a reader can see exactly what ran, rather than trust that
	// the expansion did what they expected.
	RegexSource    string
	UnknownNames   []string
	RetiredNames   []string
	RecursiveNames []string
	UsedNames      []string
	Fields         []FieldReport
	DuplicateNames []string
	// Hits is how many examined lines this expression won.
	Hits int
	// Tried is how many examined lines this expression was ANSWERED on: the
	// engine was asked and said yes or no. It is not the number of lines
	// examined. A line is not tried against this expression when an earlier
	// expression won it, and it is not tried against it when an earlier
	// expression's attempt ran out of budget, because the line loop stops
	// there. Hits of zero means "dead weight" only when this is above zero.
	Tried int
	// AbandonedOn is how many attempts on THIS expression ran past the match
	// budget.
	AbandonedOn int
	// NotReachedBudget is how many lines never got as far as this expression
	// because an earlier one's attempt was abandoned.
	NotReachedBudget int
	// ShareBp is Hits over the number of lines the run answered, in basis
	// points, or ShareUnknown when there is nothing to divide by.
	ShareBp int
}

// Compiled reports whether this expression was actually tried against lines. An
// expression that was not compiled has Hits == 0, and that zero must never be
// read as "this pattern is dead weight".
func (e EntryReport) Compiled() bool { return e.Status == CompileOK }

// ShareUnknown is what ShareBp and CoverageBp hold when the figure has no
// honest value. It is not zero, because zero is a measurement and this is the
// absence of one.
const ShareUnknown = -1

// Report is one run: what was put in, what came out, and what it does not say.
type Report struct {
	PatternSetName string
	LogName        string
	Form           SetForm
	Library        string
	// Engine and EngineNote name the regular-expression library that did the
	// matching. They are on every report because the engine is not the one
	// Logstash runs and a coverage figure means nothing without knowing which
	// engine produced it.
	Engine     string
	EngineNote string

	// Modelled is false when the configuration is not the ordered,
	// first-match-wins list this app evaluates. A report with Modelled false
	// carries no coverage figure.
	Modelled bool

	// OK is false for a degenerate run -- no lines, or no expression that
	// compiled. A degenerate run renders a neutral state and no verdicts.
	OK            bool
	NeutralReason string

	LineCount   int
	Examined    int
	Matched     int
	Unmatched   int
	Abandoned   int
	NotExamined int
	// NotExaminedReason says which cap stopped the run, in words.
	NotExaminedReason string

	// CoverageBp is Matched over Examined in basis points (100.00% is 10000),
	// truncated downwards so the figure is never flattering, or ShareUnknown.
	CoverageBp int
	// CoverageNumerator and CoverageDenominator name what was divided by what.
	// Two figures that look comparable must share a basis or each must say what
	// its own is, and coverage is the figure a reader is most likely to carry
	// away from here.
	CoverageNumerator   string
	CoverageDenominator string

	Entries             []EntryReport
	Clusters            []Cluster
	ClustersOmitted     int
	ClusterLinesOmitted int

	Findings   []Finding
	TierCounts map[Tier]int

	Truncated   bool
	TruncatedAt int

	// The two inputs, and whether either was refused for its size. A file
	// nothing read is not a clean file, and saying it has no findings would be
	// the worst answer available.
	LogBytes           int
	LogLimitBytes      int
	LogTooLarge        bool
	PatternSetBytes    int
	PatternSetLimit    int
	PatternSetTooLarge bool
	RulesConsidered    int
	PatternsConsidered int
	PatternsUsed       int
	InlineDefinitions  int
	CompiledEntryCount int
	FiredEntryCount    int
	// PartialSet is true when at least one expression in the set did not
	// compile. The coverage figure is then a figure about the patterns that ran
	// and not about the set: first-match-wins order is broken where a pattern is
	// missing from the chain, so a line this app gave to a later pattern might
	// have gone to the missing one. Every surface says so beside the figure.
	PartialSet   bool
	SourceFields []string
}

// Count is how many findings the report carries.
func (r Report) Count() int { return len(r.Findings) }

// Answered is how many of the examined lines the run actually got an answer
// for, and is the coverage denominator.
//
// It is Examined minus Abandoned. A line whose matching ran past the budget was
// looked at and produced nothing: it was neither matched nor ruled out, which is
// what the PGP-LINE-BUDGET-SPENT rule says in the words a reader sees. Counting
// it in the denominator would count it as a line the pattern set failed to
// cover, which is precisely the thing the rule says the app does not know.
func (r Report) Answered() int {
	n := r.Examined - r.Abandoned
	if n < 0 {
		return 0
	}
	return n
}

// CoverageUnknownReason says why a run that happened produced no figure. It is
// only ever called when the run was OK, the set was modelled, and the division
// still had nothing to divide by.
func (r Report) CoverageUnknownReason() string {
	if r.Examined == 0 {
		return "the run examined no lines, so there was nothing to divide by"
	}
	return "every one of the " + strconv.Itoa(r.Examined) +
		" lines examined ran past the match budget, so the run answered none of them"
}

// CoveragePercent renders the coverage figure the way every surface prints it,
// or an em-dash when there is no honest figure to print. A quantised number
// that hit a boundary is a wrong number presented as fact, so the absence of a
// figure is rendered as an absence.
func (r Report) CoveragePercent() string { return FormatBasisPoints(r.CoverageBp) }

// FormatBasisPoints renders basis points as a percentage to two places, or an
// em-dash for ShareUnknown.
func FormatBasisPoints(bp int) string {
	if bp == ShareUnknown {
		return "—"
	}
	whole := bp / 100
	frac := bp % 100
	if frac < 0 {
		frac = -frac
	}
	return strconv.Itoa(whole) + "." + pad2(frac) + "%"
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// ShareOf returns n over d in basis points, truncated downwards, or
// ShareUnknown when d is zero or negative.
//
// Truncation is deliberate and always downwards. Every figure this produces is
// a share of a log that was covered, and rounding a coverage figure up is the
// one direction in which being wrong costs the reader something.
func ShareOf(n, d int) int {
	if d <= 0 {
		return ShareUnknown
	}
	if n <= 0 {
		return 0
	}
	bp := n * 10000 / d
	if bp > 10000 {
		bp = 10000
	}
	return bp
}

// TierSummary names how many findings landed in each tier that has any.
func (r Report) TierSummary() string {
	parts := []string{}
	for t := Tier(TierLowest); t <= Tier(TierHighest); t++ {
		if n := r.TierCounts[t]; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+t.Label())
		}
	}
	if n := r.TierCounts[0]; n > 0 {
		parts = append(parts, strconv.Itoa(n)+" "+Tier(0).Label())
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, "; ")
}

// --- a saved run -----------------------------------------------------------

// RunInput is what the caller supplies when a report is to be kept.
type RunInput struct {
	Reference      string
	Title          string
	PatternSetName string
	LogName        string
	RunDate        Date
	Library        string
	PatternSetText string
	LogText        string
}

// Field length limits, restated from db/migrations so a rejection names the
// field.
const (
	MaxReferenceChars = 40
	MaxTitleChars     = 120
	MaxFileNameChars  = 200
)

// Validate checks a save.
//
// The sample marker is refused here, not only shown in the interface. A run
// somebody actually did must not be able to take the badge that says a run was
// made up, or the badge stops meaning anything in either direction.
func (in RunInput) Validate() FieldErrors {
	errs := FieldErrors{}
	ref := strings.TrimSpace(in.Reference)
	if n := runeCount(ref); n < 1 || n > MaxReferenceChars {
		errs.Add("reference", "the reference must be between 1 and 40 characters")
	} else if strings.HasPrefix(ref, SampleReferencePrefix) {
		errs.Add("reference", "a reference beginning with "+SampleReferencePrefix+
			" is reserved for the made-up sample runs, so a real run cannot take it")
	}
	if n := runeCount(strings.TrimSpace(in.Title)); n < 1 || n > MaxTitleChars {
		errs.Add("title", "the title must be between 1 and 120 characters")
	}
	if n := runeCount(strings.TrimSpace(in.PatternSetName)); n < 1 || n > MaxFileNameChars {
		errs.Add("patternSetName", "name the pattern set, in 1 to 200 characters")
	}
	if n := runeCount(strings.TrimSpace(in.LogName)); n < 1 || n > MaxFileNameChars {
		errs.Add("logName", "name the log, in 1 to 200 characters")
	}
	if !ValidLibraryName(in.Library) {
		errs.Add("library", "name the pattern library this run used")
	}
	if n := len(in.PatternSetText); n < 1 || n > MaxPatternSetChars {
		errs.Add("patternSetText", "the pattern set must be between 1 and 200000 bytes")
	}
	if n := len(in.LogText); n < 1 || n > MaxLogChars {
		errs.Add("logText", "the log must be between 1 and 8000000 bytes")
	}
	if _, err := NewDate(in.RunDate.Year, in.RunDate.Month, in.RunDate.Day); err != nil {
		errs.Add("runDate", err.Error())
	}
	return errs
}

// Run is a saved report: the two inputs kept verbatim, the counts they produced
// and the findings that came with them.
type Run struct {
	ID             int64
	Reference      string
	Title          string
	PatternSetName string
	LogName        string
	RunDate        Date
	Library        string
	Engine         string
	PatternSetText string
	LogText        string

	Modelled    bool
	LineCount   int
	Examined    int
	Matched     int
	Unmatched   int
	Abandoned   int
	NotExamined int
	EntryCount  int
	Compiled    int
	Fired       int
	// CoverageBp is nil when the run produced no honest coverage figure. It is
	// a pointer rather than a zero because zero is a measurement.
	CoverageBp   *int
	FindingCount int

	Source    Source
	CreatedAt time.Time
	Findings  []Finding
}

// IsSample reports whether this run came out of the demonstration seed rather
// than out of somebody's own log.
func (r Run) IsSample() bool { return strings.HasPrefix(r.Reference, SampleReferencePrefix) }

// CoveragePercent renders a saved run's coverage, or an em-dash.
func (r Run) CoveragePercent() string {
	if r.CoverageBp == nil {
		return "—"
	}
	return FormatBasisPoints(*r.CoverageBp)
}
