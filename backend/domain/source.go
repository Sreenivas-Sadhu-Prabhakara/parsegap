package domain

import "time"

// Source records where a row's current values came from. It is the whole of the
// reference-seed merge rule: the seed updates rows that are still 'seed' and
// never touches rows that are 'user', and any write through the app flips a row
// to 'user' permanently.
type Source string

const (
	// SourceSeed marks a row whose values are still the shipped ones. The
	// reference seed may update it.
	SourceSeed Source = "seed"
	// SourceUser marks a row somebody has written to. The reference seed must
	// never touch it again.
	SourceUser Source = "user"
)

// Valid reports whether s is one of the two permitted values.
func (s Source) Valid() bool { return s == SourceSeed || s == SourceUser }

// IsDefault reports whether the row still carries the shipped values. Every
// screen that shows one of these rows has to show this, so a reader can tell a
// definition they wrote from one that arrived in the box.
func (s Source) IsDefault() bool { return s == SourceSeed }

// SampleReferencePrefix marks a saved run that came out of the demonstration
// seed rather than out of somebody's own log file.
//
// It is in the DATA, not only in the interface. A screen can be wrong about
// which rows are made up; a reference that begins with these characters cannot
// be, and RunInput.Validate refuses to let a real run take the marker, so the
// badge cannot be attached to genuine work either.
//
// app/lib/domain/models.dart declares the same string, and the gate compares
// the two.
const SampleReferencePrefix = "SAMPLE-"

// DefaultProfileID is the profile a single-machine install uses. Migration 0001
// creates it.
const DefaultProfileID int64 = 1

// Tier is how much a finding costs the reader of the report, on a four-way axis
// this app defines.
//
// The axis is deliberately not "how badly Logstash would behave". This app does
// not run Logstash, cannot see your pipeline, and matches with a different
// regular-expression engine; a scale built on what the pipeline would do would
// be a claim no test here can back. What it can rank is how much of its own
// report a finding takes away.
type Tier int

const (
	// TierUnmodelled means the report cannot be read as a coverage figure at
	// all: something in the configuration is not the ordered, first-match-wins
	// list this app evaluates.
	TierUnmodelled Tier = 1
	// TierPattern means a pattern in the set cannot do its job here -- it did
	// not compile, it names something unknown, or it was never reached.
	TierPattern Tier = 2
	// TierLine means lines the set does not cover: a fall-through shape, a line
	// whose matching ran out of budget, a line the run never reached.
	TierLine Tier = 3
	// TierField means a field the pattern declares and the log does not fill.
	TierField Tier = 4
)

// TierLowest and TierHighest bound the axis. The database column is not
// constrained to this range on purpose: the range is a semantic rule, and a
// semantic rule belongs where it can be answered with a message naming the
// field rather than as a driver error.
const (
	TierLowest  = 1
	TierHighest = 4
)

// Known reports whether t is one of the four tiers this app defines.
func (t Tier) Known() bool { return t >= TierLowest && t <= TierHighest }

// Label is the tier in words. A tier outside the four says so rather than
// rendering as a number the reader has no way to interpret.
func (t Tier) Label() string {
	switch t {
	case TierUnmodelled:
		return "the report is not a coverage figure"
	case TierPattern:
		return "a pattern cannot do its job"
	case TierLine:
		return "a line the set does not cover"
	case TierField:
		return "a field that is declared and not filled"
	default:
		return "outside the four-way scale"
	}
}

// Short is the one-word form the command line prints in its left column.
func (t Tier) Short() string {
	switch t {
	case TierUnmodelled:
		return "config"
	case TierPattern:
		return "pattern"
	case TierLine:
		return "lines"
	case TierField:
		return "field"
	default:
		return "other"
	}
}

// FindingRule is one row of the corpus that decides what this app may say.
//
// backend/domain can notice a dozen things about a pattern set and a log file,
// but it reports only what the corpus carries a rule for: an observation whose
// code is not there, or whose rule has been retired, is dropped. That is what
// makes these rows the product rather than documentation -- retire a rule and
// the findings stop, on the next run, with no code change.
type FindingRule struct {
	ID int64
	// Code is the stable identifier a finding reports and a script greps for.
	// It never changes meaning between versions.
	Code string
	// Title is what the finding means, in plain words.
	Title string
	// Tier is the severity on the four-way axis.
	Tier Tier
	// LeavesOpen is the honest half: what the finding does NOT settle.
	LeavesOpen string
	// Active is false for a rule that has been retired. A retired rule produces
	// no findings.
	Active    bool
	Source    Source
	UpdatedAt time.Time
}

// FindingRuleUpdate is an edit to one rule. Every editable field is replaced,
// so there is no partial update to reason about. Code is not here: a rule's
// code is its identity.
type FindingRuleUpdate struct {
	Title      string
	Tier       Tier
	LeavesOpen string
}

// Field length limits, restated from the column CHECKs in db/migrations so that
// a rejection arrives as a 400 naming the field rather than as a driver error.
const (
	MaxRuleTitleChars      = 200
	MaxRuleLeavesOpenChars = 600
)

// Validate checks a rule edit.
func (u FindingRuleUpdate) Validate() FieldErrors {
	errs := FieldErrors{}
	if n := runeCount(u.Title); n < 1 || n > MaxRuleTitleChars {
		errs.Add("title", "the meaning must be between 1 and 200 characters")
	}
	if !u.Tier.Known() {
		errs.Add("tier", "severity must be 1 (not a coverage figure), 2 (a pattern), 3 (lines) or 4 (a field)")
	}
	if n := runeCount(u.LeavesOpen); n < 1 || n > MaxRuleLeavesOpenChars {
		errs.Add("leavesOpen", "what the finding leaves open must be between 1 and 600 characters")
	}
	return errs
}

// RuleSet is the corpus as the evaluator uses it: rules by code.
type RuleSet struct {
	byCode map[string]FindingRule
}

// NewRuleSet indexes the corpus.
func NewRuleSet(rules []FindingRule) RuleSet {
	byCode := make(map[string]FindingRule, len(rules))
	for _, r := range rules {
		byCode[r.Code] = r
	}
	return RuleSet{byCode: byCode}
}

// Lookup returns the rule with this code and whether it is there and active.
func (s RuleSet) Lookup(code string) (FindingRule, bool) {
	r, ok := s.byCode[code]
	if !ok || !r.Active {
		return FindingRule{}, false
	}
	return r, true
}

// Len is how many rules the set carries, retired ones included.
func (s RuleSet) Len() int { return len(s.byCode) }

// ActiveCount is how many of them would produce a finding.
func (s RuleSet) ActiveCount() int {
	n := 0
	for _, r := range s.byCode {
		if r.Active {
			n++
		}
	}
	return n
}
