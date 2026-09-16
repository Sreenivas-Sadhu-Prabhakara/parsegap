// Package api is the HTTP boundary: request and response shapes, validation of
// everything that arrives from a client, and the mapping from domain errors to
// status codes.
//
// It depends on domain.Store, never on the concrete SQLite type in
// backend/store.
package api

import (
	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// --- the engine -------------------------------------------------------------

// engineDTO is what every client is told about the regular-expression library
// that does the matching.
//
// It is an endpoint of its own, and it is repeated on every report, because a
// coverage figure produced by one engine is not a prediction about a pipeline
// running another. A screen that shows the number without the engine is a
// screen making a claim this app cannot back.
type engineDTO struct {
	Module       string          `json:"module"`
	Version      string          `json:"version"`
	Name         string          `json:"name"`
	TargetEngine string          `json:"targetEngine"`
	Note         string          `json:"note"`
	Divergences  []divergenceDTO `json:"divergences"`
}

type divergenceDTO struct {
	Library string `json:"library"`
	Name    string `json:"name"`
	Reason  string `json:"reason"`
}

func engineToDTO() engineDTO {
	out := engineDTO{
		Module:       domain.EngineModule,
		Version:      domain.EngineVersion,
		Name:         domain.EngineName(),
		TargetEngine: domain.TargetEngine,
		Note:         domain.EngineNote,
		Divergences:  []divergenceDTO{},
	}
	for _, d := range domain.KnownCompileDivergences {
		out.Divergences = append(out.Divergences, divergenceDTO{Library: d.Library, Name: d.Name, Reason: d.Reason})
	}
	return out
}

// --- the pattern library ----------------------------------------------------

// patternDTO is one library row on the wire.
//
// Source is on it deliberately. A screen that shows a definition has to show
// whether it is still the shipped one or one somebody wrote, and it can only do
// that if the API says which.
type patternDTO struct {
	Library    string `json:"library"`
	Name       string `json:"name"`
	Definition string `json:"definition"`
	Citation   string `json:"citation"`
	Active     bool   `json:"active"`
	Source     string `json:"source"`
	IsDefault  bool   `json:"isDefault"`
}

func patternToDTO(p domain.GrokPattern) patternDTO {
	return patternDTO{
		Library: p.Library, Name: p.Name, Definition: p.Definition, Citation: p.Citation,
		Active: p.Active, Source: string(p.Source), IsDefault: p.Source.IsDefault(),
	}
}

func patternsToDTO(in []domain.GrokPattern) []patternDTO {
	out := make([]patternDTO, 0, len(in))
	for _, p := range in {
		out = append(out, patternToDTO(p))
	}
	return out
}

// patternUpdateRequest is the body of PUT /api/patterns/{library}/{name}. Every
// field is required: the whole row is replaced, so there is no partial update
// whose omitted fields have to be guessed at.
type patternUpdateRequest struct {
	Definition *string `json:"definition"`
	Citation   *string `json:"citation"`
}

func (r patternUpdateRequest) toDomain() (domain.GrokPatternUpdate, domain.FieldErrors) {
	errs := domain.FieldErrors{}
	if r.Definition == nil {
		errs.Add("definition", "this field is required")
	}
	if r.Citation == nil {
		errs.Add("citation", "this field is required")
	}
	if !errs.OK() {
		return domain.GrokPatternUpdate{}, errs
	}
	return domain.GrokPatternUpdate{Definition: *r.Definition, Citation: *r.Citation}, errs
}

type librarySummaryDTO struct {
	Name        string `json:"name"`
	Total       int    `json:"total"`
	Active      int    `json:"active"`
	EditedByYou int    `json:"editedByYou"`
}

// --- what the app is allowed to say -----------------------------------------

type ruleDTO struct {
	Code       string `json:"code"`
	Title      string `json:"title"`
	Tier       int    `json:"tier"`
	TierLabel  string `json:"tierLabel"`
	TierShort  string `json:"tierShort"`
	TierKnown  bool   `json:"tierKnown"`
	LeavesOpen string `json:"leavesOpen"`
	Active     bool   `json:"active"`
	Source     string `json:"source"`
	IsDefault  bool   `json:"isDefault"`
}

func ruleToDTO(r domain.FindingRule) ruleDTO {
	return ruleDTO{
		Code: r.Code, Title: r.Title,
		Tier: int(r.Tier), TierLabel: r.Tier.Label(), TierShort: r.Tier.Short(), TierKnown: r.Tier.Known(),
		LeavesOpen: r.LeavesOpen, Active: r.Active,
		Source: string(r.Source), IsDefault: r.Source.IsDefault(),
	}
}

func rulesToDTO(in []domain.FindingRule) []ruleDTO {
	out := make([]ruleDTO, 0, len(in))
	for _, r := range in {
		out = append(out, ruleToDTO(r))
	}
	return out
}

type ruleUpdateRequest struct {
	Title      *string `json:"title"`
	Tier       *int    `json:"tier"`
	LeavesOpen *string `json:"leavesOpen"`
}

func (r ruleUpdateRequest) toDomain() (domain.FindingRuleUpdate, domain.FieldErrors) {
	errs := domain.FieldErrors{}
	required := map[string]bool{
		"title":      r.Title != nil,
		"tier":       r.Tier != nil,
		"leavesOpen": r.LeavesOpen != nil,
	}
	for field, present := range required {
		if !present {
			errs.Add(field, "this field is required")
		}
	}
	if !errs.OK() {
		return domain.FindingRuleUpdate{}, errs
	}
	return domain.FindingRuleUpdate{
		Title:      *r.Title,
		Tier:       domain.Tier(*r.Tier),
		LeavesOpen: *r.LeavesOpen,
	}, errs
}

type activeRequest struct {
	Active *bool `json:"active"`
}

// --- the budgets and caps ---------------------------------------------------

type settingDTO struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Unit      string `json:"unit"`
	ValueInt  int64  `json:"valueInt"`
	Source    string `json:"source"`
	IsDefault bool   `json:"isDefault"`
}

func settingToDTO(s domain.RunSetting) settingDTO {
	return settingDTO{
		Key: s.Key, Label: s.Label, Unit: s.Unit, ValueInt: s.ValueInt,
		Source: string(s.Source), IsDefault: s.Source.IsDefault(),
	}
}

func settingsToDTO(in []domain.RunSetting) []settingDTO {
	out := make([]settingDTO, 0, len(in))
	for _, s := range in {
		out = append(out, settingToDTO(s))
	}
	return out
}

type settingUpdateRequest struct {
	ValueInt *int64 `json:"valueInt"`
}

// --- a report ---------------------------------------------------------------

type findingDTO struct {
	Code         string `json:"code"`
	Tier         int    `json:"tier"`
	TierLabel    string `json:"tierLabel"`
	TierShort    string `json:"tierShort"`
	Title        string `json:"title"`
	LeavesOpen   string `json:"leavesOpen"`
	LocationKind string `json:"locationKind"`
	LocationName string `json:"locationName"`
	LocationLine int    `json:"locationLine"`
	Where        string `json:"where"`
	EntryIndex   int    `json:"entryIndex"`
	Detail       string `json:"detail"`
	Excerpt      string `json:"excerpt"`
}

func findingToDTO(f domain.Finding) findingDTO {
	return findingDTO{
		Code: f.Code, Tier: int(f.Tier), TierLabel: f.Tier.Label(), TierShort: f.Tier.Short(),
		Title: f.Title, LeavesOpen: f.LeavesOpen,
		LocationKind: f.LocationKind, LocationName: f.LocationName, LocationLine: f.LocationLine,
		Where: f.Where(), EntryIndex: f.EntryIndex, Detail: f.Detail, Excerpt: f.Excerpt,
	}
}

func findingsToDTO(in []domain.Finding) []findingDTO {
	out := make([]findingDTO, 0, len(in))
	for _, f := range in {
		out = append(out, findingToDTO(f))
	}
	return out
}

type fieldDTO struct {
	Name      string `json:"name"`
	Converter string `json:"converter"`
	Filled    int    `json:"filled"`
	Empty     int    `json:"empty"`
	Absent    int    `json:"absent"`
}

type entryDTO struct {
	Index          int        `json:"index"`
	Expression     string     `json:"expression"`
	Line           int        `json:"line"`
	Status         string     `json:"status"`
	Compiled       bool       `json:"compiled"`
	Reason         string     `json:"reason"`
	RegexSource    string     `json:"regexSource"`
	UnknownNames   []string   `json:"unknownNames"`
	RetiredNames   []string   `json:"retiredNames"`
	RecursiveNames []string   `json:"recursiveNames"`
	UsedNames      []string   `json:"usedNames"`
	DuplicateNames []string   `json:"duplicateNames"`
	Fields         []fieldDTO `json:"fields"`
	Hits           int        `json:"hits"`
	ShareBp        int        `json:"shareBp"`
	Share          string     `json:"share"`
}

type exemplarDTO struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

type clusterDTO struct {
	Shape     string        `json:"shape"`
	Count     int           `json:"count"`
	FirstLine int           `json:"firstLine"`
	Exemplars []exemplarDTO `json:"exemplars"`
}

// reportDTO is a whole report on the wire.
//
// CoverageBp is a plain integer in basis points and Coverage is the string the
// interface prints. Both are here on purpose: the number so that a client can
// compare two runs, the string so that no client has to decide for itself how to
// render the case where there is no honest figure. That case is an em-dash, and
// CoverageKnown says which case it is rather than leaving a reader to guess
// whether a zero means nothing matched or nothing was measured.
type reportDTO struct {
	PatternSetName    string `json:"patternSetName"`
	LogName           string `json:"logName"`
	Form              string `json:"form"`
	Library           string `json:"library"`
	Engine            string `json:"engine"`
	EngineNote        string `json:"engineNote"`
	Modelled          bool   `json:"modelled"`
	OK                bool   `json:"ok"`
	NeutralReason     string `json:"neutralReason"`
	LineCount         int    `json:"lineCount"`
	Examined          int    `json:"examined"`
	Matched           int    `json:"matched"`
	Unmatched         int    `json:"unmatched"`
	Abandoned         int    `json:"abandoned"`
	NotExamined       int    `json:"notExamined"`
	NotExaminedReason string `json:"notExaminedReason"`
	CoverageKnown     bool   `json:"coverageKnown"`
	// CoverageUnknownReason is why a run that happened produced no figure. It
	// comes from the domain rather than being written again on every surface,
	// because three surfaces wording the same absence differently is how one of
	// them ends up wording it wrongly.
	CoverageUnknownReason string       `json:"coverageUnknownReason"`
	CoverageBp            int          `json:"coverageBp"`
	Coverage              string       `json:"coverage"`
	CoverageNumerator     string       `json:"coverageNumerator"`
	CoverageDenominator   string       `json:"coverageDenominator"`
	PartialSet            bool         `json:"partialSet"`
	Entries               []entryDTO   `json:"entries"`
	Clusters              []clusterDTO `json:"clusters"`
	ClustersOmitted       int          `json:"clustersOmitted"`
	ClusterLinesOmitted   int          `json:"clusterLinesOmitted"`
	Findings              []findingDTO `json:"findings"`
	FindingCount          int          `json:"findingCount"`
	Truncated             bool         `json:"truncated"`
	TruncatedAt           int          `json:"truncatedAt"`
	LogTooLarge           bool         `json:"logTooLarge"`
	PatternSetTooLarge    bool         `json:"patternSetTooLarge"`
	LogBytes              int          `json:"logBytes"`
	LogLimitBytes         int          `json:"logLimitBytes"`
	PatternSetBytes       int          `json:"patternSetBytes"`
	PatternSetLimit       int          `json:"patternSetLimit"`
	RulesConsidered       int          `json:"rulesConsidered"`
	PatternsConsidered    int          `json:"patternsConsidered"`
	PatternsUsed          int          `json:"patternsUsed"`
	InlineDefinitions     int          `json:"inlineDefinitions"`
	CompiledEntryCount    int          `json:"compiledEntryCount"`
	FiredEntryCount       int          `json:"firedEntryCount"`
	SourceFields          []string     `json:"sourceFields"`
	Text                  string       `json:"text"`
}

// coverageUnknownReason is empty for a report that HAS a figure, and for one
// that has none for a reason another sentence on the screen already gives: a
// degenerate run says so in NeutralReason, and an unmodelled configuration says
// so in its own words.
func coverageUnknownReason(r domain.Report) string {
	if r.CoverageBp != domain.ShareUnknown || !r.OK || !r.Modelled {
		return ""
	}
	return r.CoverageUnknownReason()
}

func reportToDTO(r domain.Report) reportDTO {
	out := reportDTO{
		PatternSetName: r.PatternSetName, LogName: r.LogName, Form: string(r.Form),
		Library: r.Library, Engine: r.Engine, EngineNote: r.EngineNote,
		Modelled: r.Modelled, OK: r.OK, NeutralReason: r.NeutralReason,
		LineCount: r.LineCount, Examined: r.Examined, Matched: r.Matched,
		Unmatched: r.Unmatched, Abandoned: r.Abandoned, NotExamined: r.NotExamined,
		NotExaminedReason:     r.NotExaminedReason,
		CoverageKnown:         r.CoverageBp != domain.ShareUnknown,
		CoverageUnknownReason: coverageUnknownReason(r),
		CoverageBp:            r.CoverageBp, Coverage: r.CoveragePercent(),
		CoverageNumerator: r.CoverageNumerator, CoverageDenominator: r.CoverageDenominator,
		PartialSet:      r.PartialSet,
		Entries:         make([]entryDTO, 0, len(r.Entries)),
		Clusters:        make([]clusterDTO, 0, len(r.Clusters)),
		ClustersOmitted: r.ClustersOmitted, ClusterLinesOmitted: r.ClusterLinesOmitted,
		Findings: findingsToDTO(r.Findings), FindingCount: r.Count(),
		Truncated: r.Truncated, TruncatedAt: r.TruncatedAt,
		LogTooLarge: r.LogTooLarge, PatternSetTooLarge: r.PatternSetTooLarge,
		LogBytes: r.LogBytes, LogLimitBytes: r.LogLimitBytes,
		PatternSetBytes: r.PatternSetBytes, PatternSetLimit: r.PatternSetLimit,
		RulesConsidered: r.RulesConsidered, PatternsConsidered: r.PatternsConsidered,
		PatternsUsed: r.PatternsUsed, InlineDefinitions: r.InlineDefinitions,
		CompiledEntryCount: r.CompiledEntryCount, FiredEntryCount: r.FiredEntryCount,
		SourceFields: r.SourceFields,
		Text:         r.Text(domain.TextOptions{Verbose: true}),
	}
	if out.SourceFields == nil {
		out.SourceFields = []string{}
	}
	for _, e := range r.Entries {
		entry := entryDTO{
			Index: e.Index, Expression: e.Expression, Line: e.Line,
			Status: string(e.Status), Compiled: e.Compiled(), Reason: e.Reason,
			RegexSource:  e.RegexSource,
			UnknownNames: orEmpty(e.UnknownNames), RetiredNames: orEmpty(e.RetiredNames),
			RecursiveNames: orEmpty(e.RecursiveNames), UsedNames: orEmpty(e.UsedNames),
			DuplicateNames: orEmpty(e.DuplicateNames),
			Fields:         make([]fieldDTO, 0, len(e.Fields)),
			Hits:           e.Hits, ShareBp: e.ShareBp, Share: domain.FormatBasisPoints(e.ShareBp),
		}
		for _, f := range e.Fields {
			entry.Fields = append(entry.Fields, fieldDTO{
				Name: f.Name, Converter: f.Converter,
				Filled: f.Filled, Empty: f.Empty, Absent: f.Absent,
			})
		}
		out.Entries = append(out.Entries, entry)
	}
	for _, c := range r.Clusters {
		cl := clusterDTO{Shape: c.Shape, Count: c.Count, FirstLine: c.FirstLine,
			Exemplars: make([]exemplarDTO, 0, len(c.Exemplars))}
		for _, e := range c.Exemplars {
			cl.Exemplars = append(cl.Exemplars, exemplarDTO{Line: e.Line, Text: e.Text})
		}
		out.Clusters = append(out.Clusters, cl)
	}
	return out
}

func orEmpty(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// --- a saved run ------------------------------------------------------------

type runDTO struct {
	ID             int64        `json:"id"`
	Reference      string       `json:"reference"`
	Title          string       `json:"title"`
	PatternSetName string       `json:"patternSetName"`
	LogName        string       `json:"logName"`
	RunDate        string       `json:"runDate"`
	Library        string       `json:"library"`
	Engine         string       `json:"engine"`
	PatternSetText string       `json:"patternSetText"`
	LogText        string       `json:"logText"`
	Modelled       bool         `json:"modelled"`
	LineCount      int          `json:"lineCount"`
	Examined       int          `json:"examined"`
	Matched        int          `json:"matched"`
	Unmatched      int          `json:"unmatched"`
	Abandoned      int          `json:"abandoned"`
	NotExamined    int          `json:"notExamined"`
	EntryCount     int          `json:"entryCount"`
	Compiled       int          `json:"compiled"`
	Fired          int          `json:"fired"`
	CoverageKnown  bool         `json:"coverageKnown"`
	CoverageBp     int          `json:"coverageBp"`
	Coverage       string       `json:"coverage"`
	FindingCount   int          `json:"findingCount"`
	IsSample       bool         `json:"isSample"`
	Source         string       `json:"source"`
	Findings       []findingDTO `json:"findings"`
}

func runToDTO(r domain.Run) runDTO {
	out := runDTO{
		ID: r.ID, Reference: r.Reference, Title: r.Title,
		PatternSetName: r.PatternSetName, LogName: r.LogName, RunDate: r.RunDate.String(),
		Library: r.Library, Engine: r.Engine,
		PatternSetText: r.PatternSetText, LogText: r.LogText,
		Modelled: r.Modelled, LineCount: r.LineCount, Examined: r.Examined,
		Matched: r.Matched, Unmatched: r.Unmatched, Abandoned: r.Abandoned,
		NotExamined: r.NotExamined, EntryCount: r.EntryCount, Compiled: r.Compiled, Fired: r.Fired,
		CoverageBp: domain.ShareUnknown, Coverage: r.CoveragePercent(),
		FindingCount: r.FindingCount, IsSample: r.IsSample(), Source: string(r.Source),
		Findings: findingsToDTO(r.Findings),
	}
	if r.CoverageBp != nil {
		out.CoverageKnown = true
		out.CoverageBp = *r.CoverageBp
	}
	return out
}

func runsToDTO(in []domain.Run) []runDTO {
	out := make([]runDTO, 0, len(in))
	for _, r := range in {
		out = append(out, runToDTO(r))
	}
	return out
}

// evaluateRequest is the body of POST /api/reports: run a pattern set against a
// log and say what came back, without saving anything. A run from the interface
// is a question, not a record, until somebody asks for it to be kept.
type evaluateRequest struct {
	PatternSetText *string `json:"patternSetText"`
	PatternSetName *string `json:"patternSetName"`
	LogText        *string `json:"logText"`
	LogName        *string `json:"logName"`
	Library        *string `json:"library"`
}

// createRunRequest is the body of POST /api/runs: the same two texts, plus what
// to file the result under.
type createRunRequest struct {
	Reference      *string `json:"reference"`
	Title          *string `json:"title"`
	PatternSetText *string `json:"patternSetText"`
	PatternSetName *string `json:"patternSetName"`
	LogText        *string `json:"logText"`
	LogName        *string `json:"logName"`
	Library        *string `json:"library"`
	RunDate        *string `json:"runDate"`
}
