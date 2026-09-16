package domain

import "unicode/utf8"

// The finding codes.
//
// A code is a promise: it identifies the same observation in every version of
// this app, so a script that greps for one keeps working and a rule somebody
// has re-graded keeps its identity. A code is never reused for a different
// observation and never renamed to mean something else.
//
// The word after PGP- says what the finding is about -- CFG for the shape of
// the configuration, PAT for one pattern in the set, LINE for the log, FIELD
// for a declared capture. That word is a mnemonic only: the tier that counts is
// the one in the corpus row, which a reader may have changed.
const (
	// The configuration is not the ordered, first-match-wins list this app
	// evaluates. Any one of these withholds the coverage figure.
	CodeConfigConditional  = "PGP-CFG-CONDITIONAL"
	CodeConfigSecondGrok   = "PGP-CFG-SECOND-GROK"
	CodeConfigBreakOnMatch = "PGP-CFG-BREAK-ON-MATCH-OFF"
	CodeConfigOtherFilter  = "PGP-CFG-OTHER-FILTER"
	CodeConfigPatternsDir  = "PGP-CFG-PATTERNS-DIR"
	CodeConfigSecondField  = "PGP-CFG-SECOND-FIELD"
	CodeConfigUnreadable   = "PGP-CFG-UNREADABLE"

	// One pattern in the set.
	CodePatternCompileFailed = "PGP-PAT-COMPILE-FAILED"
	CodePatternUnknownName   = "PGP-PAT-UNKNOWN-NAME"
	CodePatternRecursiveName = "PGP-PAT-RECURSIVE-NAME"
	CodePatternRetiredName   = "PGP-PAT-RETIRED-NAME"
	CodePatternNeverFired    = "PGP-PAT-NEVER-FIRED"

	// The log.
	CodeLineFellThrough = "PGP-LINE-FELL-THROUGH"
	CodeLineBudgetSpent = "PGP-LINE-BUDGET-SPENT"
	CodeLineNotExamined = "PGP-LINE-NOT-EXAMINED"

	// A declared capture.
	CodeFieldAlwaysEmpty    = "PGP-FIELD-ALWAYS-EMPTY"
	CodeFieldSometimesEmpty = "PGP-FIELD-SOMETIMES-EMPTY"
	CodeFieldDeclaredTwice  = "PGP-FIELD-DECLARED-TWICE"
)

// AllFindingCodes is every code this package can produce, in the order the
// corpus ships them.
//
// It exists so that a test can assert the corpus and the code have not drifted
// apart: a corpus row with no producer is a promise nothing keeps, and a
// producer with no corpus row makes a finding that cannot be explained, re-worded
// or switched off.
var AllFindingCodes = []string{
	CodeConfigConditional,
	CodeConfigSecondGrok,
	CodeConfigBreakOnMatch,
	CodeConfigOtherFilter,
	CodeConfigPatternsDir,
	CodeConfigSecondField,
	CodeConfigUnreadable,

	CodePatternCompileFailed,
	CodePatternUnknownName,
	CodePatternRecursiveName,
	CodePatternRetiredName,
	CodePatternNeverFired,

	CodeLineFellThrough,
	CodeLineBudgetSpent,
	CodeLineNotExamined,

	CodeFieldAlwaysEmpty,
	CodeFieldSometimesEmpty,
	CodeFieldDeclaredTwice,
}

// UnmodelledCodes are the findings that withhold the coverage figure. A report
// carrying any of them is not a measurement of what share of a log a pipeline
// parses, and says so instead of printing a percentage it cannot stand behind.
var UnmodelledCodes = []string{
	CodeConfigConditional,
	CodeConfigSecondGrok,
	CodeConfigBreakOnMatch,
	CodeConfigOtherFilter,
	CodeConfigPatternsDir,
	CodeConfigSecondField,
	CodeConfigUnreadable,
}

// IsUnmodelledCode reports whether a code is one of the seven above.
func IsUnmodelledCode(code string) bool {
	for _, c := range UnmodelledCodes {
		if c == code {
			return true
		}
	}
	return false
}

func runeCount(s string) int { return utf8.RuneCountInString(s) }

// ShippedTierFor is the tier db/seed/reference.sql gives each code.
//
// It is here, and not only in the SQL, because two other things need to agree
// with the seed: the demonstration seed, which stores a tier per saved finding,
// and the tests. A test in backend/store reads db/seed/reference.sql and fails
// if this function and that file disagree, so neither can drift.
func ShippedTierFor(code string) Tier {
	switch code {
	case CodeConfigConditional, CodeConfigSecondGrok, CodeConfigBreakOnMatch,
		CodeConfigOtherFilter, CodeConfigPatternsDir, CodeConfigSecondField,
		CodeConfigUnreadable:
		return TierUnmodelled
	case CodePatternCompileFailed, CodePatternUnknownName, CodePatternRecursiveName,
		CodePatternRetiredName, CodePatternNeverFired:
		return TierPattern
	case CodeLineFellThrough, CodeLineBudgetSpent, CodeLineNotExamined:
		return TierLine
	case CodeFieldAlwaysEmpty, CodeFieldSometimesEmpty, CodeFieldDeclaredTwice:
		return TierField
	default:
		return 0
	}
}
