package domain

import (
	"fmt"
	"time"
)

// Setting keys. A setting missing from the database is not an error:
// RunSettingsFrom falls back to the constant named beside each key, and every
// screen says the figure is an editable default.
const (
	// SettingMatchBudgetMs is how long one line may spend being matched before
	// the attempt is abandoned.
	SettingMatchBudgetMs = "match_budget_ms"
	// SettingRunBudgetMs is how long a whole run may take before the remaining
	// lines are left unexamined.
	SettingRunBudgetMs = "run_budget_ms"
	// SettingMaxLines is how many lines one run examines.
	SettingMaxLines = "max_lines"
	// SettingMaxLogBytes is the largest log this app will read.
	SettingMaxLogBytes = "max_log_bytes"
	// SettingMaxPatternSetBytes is the largest pattern set this app will read.
	SettingMaxPatternSetBytes = "max_pattern_set_bytes"
	// SettingMaxClusters is how many fall-through shapes a report lists.
	SettingMaxClusters = "max_clusters"
	// SettingClusterExemplars is how many real lines are shown per shape.
	SettingClusterExemplars = "cluster_exemplars"
	// SettingShapeChars is how much of a line its normalised shape keeps.
	SettingShapeChars = "shape_chars"
	// SettingMaxFindings caps how many findings one report carries.
	SettingMaxFindings = "max_findings"
	// SettingExcerptChars caps how much of a line is quoted back.
	SettingExcerptChars = "excerpt_chars"
)

// Fallback values, used only when the row is missing. They are round numbers
// chosen so that a run finishes and a report stays readable. They are not
// measurements of anything, and every screen labels them editable defaults with
// no source.
const (
	DefaultMatchBudgetMs = 250
	DefaultRunBudgetMs   = 60000
	DefaultMaxLines      = 200000
	// DefaultMaxLogBytes is MaxLogChars, deliberately, and the two must stay
	// equal: this is the size of a log the app will READ, and MaxLogChars is
	// the length of one it will SAVE, restated from the run_report.log_text
	// column's CHECK. A limit a user is shown has to be one the app can honour,
	// and a read limit above the save limit produces a report that cannot be
	// stored.
	DefaultMaxLogBytes        = MaxLogChars
	DefaultMaxPatternSetBytes = MaxPatternSetChars
	DefaultMaxClusters        = 20
	DefaultClusterExemplars   = 2
	DefaultShapeChars         = 160
	DefaultMaxFindings        = 500
	DefaultExcerptChars       = 200
)

// Upper bounds a user may raise a setting to, restated from the column CHECKs
// and from what the rest of the app can honour.
const (
	// MaxLogChars is run_report.log_text's CHECK.
	MaxLogChars = 8000000
	// MaxPatternSetChars is run_report.pattern_set_text's CHECK.
	MaxPatternSetChars = 200000
	maxMatchBudgetMs   = 60000
	maxRunBudgetMs     = 3600000
	maxLinesEver       = 5000000
	maxClustersEver    = 500
	maxExemplarsEver   = 20
	maxShapeCharsEver  = 2000
	maxFindingsEver    = 100000
	maxExcerptChars    = 2000
)

// RunSetting is one operational default. Like the two corpora it is
// reference-seeded, so it carries provenance.
type RunSetting struct {
	ID        int64
	Key       string
	Label     string
	Unit      string
	ValueInt  int64
	Source    Source
	UpdatedAt time.Time
}

// RunSettings is the ten figures the evaluator actually uses, resolved from the
// stored rows.
type RunSettings struct {
	MatchBudgetMs      int
	RunBudgetMs        int
	MaxLines           int
	MaxLogBytes        int
	MaxPatternSetBytes int
	MaxClusters        int
	ClusterExemplars   int
	ShapeChars         int
	MaxFindings        int
	ExcerptChars       int
}

// DefaultRunSettings is what an unseeded database behaves as.
func DefaultRunSettings() RunSettings {
	return RunSettings{
		MatchBudgetMs:      DefaultMatchBudgetMs,
		RunBudgetMs:        DefaultRunBudgetMs,
		MaxLines:           DefaultMaxLines,
		MaxLogBytes:        DefaultMaxLogBytes,
		MaxPatternSetBytes: DefaultMaxPatternSetBytes,
		MaxClusters:        DefaultMaxClusters,
		ClusterExemplars:   DefaultClusterExemplars,
		ShapeChars:         DefaultShapeChars,
		MaxFindings:        DefaultMaxFindings,
		ExcerptChars:       DefaultExcerptChars,
	}
}

// RunSettingsFrom resolves stored rows into the values the evaluator needs.
// Unknown keys are ignored and a missing or non-positive value falls back to
// the constant above, so a database that has not been seeded yet still produces
// a report rather than an error.
func RunSettingsFrom(settings []RunSetting) RunSettings {
	out := DefaultRunSettings()
	for _, s := range settings {
		if s.ValueInt <= 0 {
			continue
		}
		v := int(s.ValueInt)
		switch s.Key {
		case SettingMatchBudgetMs:
			out.MatchBudgetMs = v
		case SettingRunBudgetMs:
			out.RunBudgetMs = v
		case SettingMaxLines:
			out.MaxLines = v
		case SettingMaxLogBytes:
			out.MaxLogBytes = v
		case SettingMaxPatternSetBytes:
			out.MaxPatternSetBytes = v
		case SettingMaxClusters:
			out.MaxClusters = v
		case SettingClusterExemplars:
			out.ClusterExemplars = v
		case SettingShapeChars:
			out.ShapeChars = v
		case SettingMaxFindings:
			out.MaxFindings = v
		case SettingExcerptChars:
			out.ExcerptChars = v
		}
	}
	return out
}

// ValidateSettingValue checks a setting edit. The upper bounds are what the
// rest of the app can honour, restated here so the rejection names the field
// rather than arriving as a driver error or as a report that cannot be saved.
func ValidateSettingValue(key string, value int64) FieldErrors {
	errs := FieldErrors{}
	if value <= 0 {
		errs.Add("valueInt", "the value must be greater than zero")
		return errs
	}
	bound := func(max int64, msg string) {
		if value > max {
			errs.Add("valueInt", msg)
		}
	}
	switch key {
	case SettingMatchBudgetMs:
		bound(maxMatchBudgetMs, fmt.Sprintf("one line cannot be given more than %d ms", maxMatchBudgetMs))
	case SettingRunBudgetMs:
		bound(maxRunBudgetMs, fmt.Sprintf("one run cannot be given more than %d ms", maxRunBudgetMs))
	case SettingMaxLines:
		bound(maxLinesEver, fmt.Sprintf("a run cannot examine more than %d lines", maxLinesEver))
	case SettingMaxLogBytes:
		bound(MaxLogChars, fmt.Sprintf("this app does not read logs larger than %d bytes", MaxLogChars))
	case SettingMaxPatternSetBytes:
		bound(MaxPatternSetChars, fmt.Sprintf("this app does not read pattern sets larger than %d bytes", MaxPatternSetChars))
	case SettingMaxClusters:
		bound(maxClustersEver, fmt.Sprintf("a report cannot list more than %d shapes", maxClustersEver))
	case SettingClusterExemplars:
		bound(maxExemplarsEver, fmt.Sprintf("a shape cannot show more than %d example lines", maxExemplarsEver))
	case SettingShapeChars:
		bound(maxShapeCharsEver, fmt.Sprintf("a shape cannot keep more than %d characters", maxShapeCharsEver))
	case SettingMaxFindings:
		bound(maxFindingsEver, fmt.Sprintf("a report cannot carry more than %d findings", maxFindingsEver))
	case SettingExcerptChars:
		bound(maxExcerptChars, fmt.Sprintf("an excerpt cannot be longer than %d characters", maxExcerptChars))
	default:
		errs.Add("key", "this app has no setting with that name")
	}
	return errs
}
