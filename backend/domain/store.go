package domain

import "context"

// Store is everything this app needs from persistence, declared here and
// implemented in backend/store. The dependency points inward: this package
// never sees the implementation, so the expander, the evaluator and the report
// above can be tested with no database at all.
//
// Every method takes a context and a profile id first. The profile id is always
// passed, even though one person runs this on one machine, because every query
// filters on it and every foreign key is composite on it -- a single-column
// reference to a parent row does not enforce tenancy, and a schema that can be
// wrong about whose data it returned is a schema worth not having.
//
// A row belonging to another profile comes back as ErrNotFound, never as a
// permission error: the caller must not be able to tell the two apart.
//
// Any write through this interface sets the row's source to 'user' and leaves
// it there. There is no method that sets a row back to 'seed'.
type Store interface {
	// ListPatterns returns pattern-library rows matching q, ordered by library
	// then name.
	ListPatterns(ctx context.Context, profileID int64, q PatternQuery) ([]GrokPattern, error)

	// CountPatterns returns how many rows match q, ignoring its limit and
	// offset, so a screen can say what it is showing a page of.
	CountPatterns(ctx context.Context, profileID int64, q PatternQuery) (int, error)

	// GetPattern returns one pattern by library and name, retired or not.
	GetPattern(ctx context.Context, profileID int64, library, name string) (GrokPattern, error)

	// UpdatePattern replaces the editable fields of one pattern and marks the
	// row as the user's, permanently.
	UpdatePattern(ctx context.Context, profileID int64, library, name string, in GrokPatternUpdate) (GrokPattern, error)

	// SetPatternActive retires or restores one pattern and marks the row as the
	// user's. Retiring is how a pattern is taken out of use: deleting it would
	// only invite the next reference seed to put it back.
	SetPatternActive(ctx context.Context, profileID int64, library, name string, active bool) (GrokPattern, error)

	// ListLibraryNames returns the libraries the corpus holds, sorted, with how
	// many patterns each carries.
	ListLibraryNames(ctx context.Context, profileID int64) ([]LibrarySummary, error)

	// ListRules returns the finding corpus, ordered by code. Retired rules are
	// included only when includeRetired is true.
	ListRules(ctx context.Context, profileID int64, includeRetired bool) ([]FindingRule, error)

	// GetRule returns one rule by its code, retired or not.
	GetRule(ctx context.Context, profileID int64, code string) (FindingRule, error)

	// UpdateRule replaces the editable fields of one rule and marks the row as
	// the user's, permanently.
	UpdateRule(ctx context.Context, profileID int64, code string, in FindingRuleUpdate) (FindingRule, error)

	// SetRuleActive retires or restores one rule and marks the row as the
	// user's.
	SetRuleActive(ctx context.Context, profileID int64, code string, active bool) (FindingRule, error)

	// ListSettings returns the run settings, ordered by key.
	ListSettings(ctx context.Context, profileID int64) ([]RunSetting, error)

	// UpdateSetting replaces one setting's value and marks the row as the
	// user's.
	UpdateSetting(ctx context.Context, profileID int64, key string, valueInt int64) (RunSetting, error)

	// ListRuns returns saved runs, newest first, without their findings.
	ListRuns(ctx context.Context, profileID int64, limit int) ([]Run, error)

	// GetRun returns one saved run with its findings and both of its inputs.
	GetRun(ctx context.Context, profileID int64, id int64) (Run, error)

	// CreateRun saves a report together with the findings it was produced with.
	//
	// The findings are passed in rather than recomputed here: a saved run is a
	// snapshot of what the corpus and the engine said on the day, and
	// recomputing it on read would let an edit to a pattern silently rewrite a
	// report somebody has already acted on.
	CreateRun(ctx context.Context, profileID int64, in RunInput, report Report) (Run, error)
}

// PatternQuery narrows a listing of the pattern library. The library carries
// hundreds of rows, so a screen asks for a page of it rather than all of it.
type PatternQuery struct {
	// Library restricts the listing to one library. Empty means every library.
	Library string
	// Search is a case-insensitive substring of the name. Empty matches all.
	Search string
	// IncludeRetired adds rows that have been retired.
	IncludeRetired bool
	// Limit caps the rows returned. Zero or less means DefaultPatternLimit.
	Limit int
	// Offset skips rows, for paging.
	Offset int
}

// DefaultPatternLimit and MaxPatternLimit bound a pattern listing.
const (
	DefaultPatternLimit = 100
	MaxPatternLimit     = 1000
)

// Normalised returns q with its limit and offset brought inside their bounds.
func (q PatternQuery) Normalised() PatternQuery {
	if q.Limit <= 0 {
		q.Limit = DefaultPatternLimit
	}
	if q.Limit > MaxPatternLimit {
		q.Limit = MaxPatternLimit
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// LibrarySummary is one row of ListLibraryNames.
type LibrarySummary struct {
	Name        string
	Total       int
	Active      int
	EditedByYou int
}
