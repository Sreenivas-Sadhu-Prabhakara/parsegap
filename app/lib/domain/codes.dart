/// The finding codes.
///
/// A port of backend/domain/codes.go. A code is a promise: it identifies the
/// same observation in every version of this app, so a script that greps for one
/// keeps working and a rule somebody has re-graded keeps its identity.
library;

// The configuration is not the ordered, first-match-wins list this app
// evaluates. Any one of these withholds the coverage figure.
const String codeConfigConditional = 'PGP-CFG-CONDITIONAL';
const String codeConfigSecondGrok = 'PGP-CFG-SECOND-GROK';
const String codeConfigBreakOnMatch = 'PGP-CFG-BREAK-ON-MATCH-OFF';
const String codeConfigOtherFilter = 'PGP-CFG-OTHER-FILTER';
const String codeConfigPatternsDir = 'PGP-CFG-PATTERNS-DIR';
const String codeConfigSecondField = 'PGP-CFG-SECOND-FIELD';
const String codeConfigUnreadable = 'PGP-CFG-UNREADABLE';

// One pattern in the set.
const String codePatternCompileFailed = 'PGP-PAT-COMPILE-FAILED';
const String codePatternUnknownName = 'PGP-PAT-UNKNOWN-NAME';
const String codePatternRecursiveName = 'PGP-PAT-RECURSIVE-NAME';
const String codePatternRetiredName = 'PGP-PAT-RETIRED-NAME';
const String codePatternNeverFired = 'PGP-PAT-NEVER-FIRED';

// The log.
const String codeLineFellThrough = 'PGP-LINE-FELL-THROUGH';
const String codeLineBudgetSpent = 'PGP-LINE-BUDGET-SPENT';
const String codeLineNotExamined = 'PGP-LINE-NOT-EXAMINED';

// A declared capture.
const String codeFieldAlwaysEmpty = 'PGP-FIELD-ALWAYS-EMPTY';
const String codeFieldSometimesEmpty = 'PGP-FIELD-SOMETIMES-EMPTY';
const String codeFieldDeclaredTwice = 'PGP-FIELD-DECLARED-TWICE';

/// Every code this app can produce, in the order the corpus ships them.
const List<String> allFindingCodes = <String>[
  codeConfigConditional,
  codeConfigSecondGrok,
  codeConfigBreakOnMatch,
  codeConfigOtherFilter,
  codeConfigPatternsDir,
  codeConfigSecondField,
  codeConfigUnreadable,
  codePatternCompileFailed,
  codePatternUnknownName,
  codePatternRecursiveName,
  codePatternRetiredName,
  codePatternNeverFired,
  codeLineFellThrough,
  codeLineBudgetSpent,
  codeLineNotExamined,
  codeFieldAlwaysEmpty,
  codeFieldSometimesEmpty,
  codeFieldDeclaredTwice,
];

/// The findings that withhold the coverage figure. A report carrying any of
/// them is not a measurement of what share of a log a pipeline parses, and says
/// so instead of printing a percentage it cannot stand behind.
const List<String> unmodelledCodes = <String>[
  codeConfigConditional,
  codeConfigSecondGrok,
  codeConfigBreakOnMatch,
  codeConfigOtherFilter,
  codeConfigPatternsDir,
  codeConfigSecondField,
  codeConfigUnreadable,
];

bool isUnmodelledCode(String code) => unmodelledCodes.contains(code);
