/// The types the interface works in.
///
/// They mirror backend/domain, field for field, because the browser
/// demonstration has no binary behind it and has to be able to say the same
/// things the product says. Where a name differs from the Go one it is because
/// Dart spells it differently, never because it means something else.
library;

/// Where a row's current values came from.
///
/// It is the whole of the reference-seed merge rule: the seed updates rows that
/// are still 'seed' and never touches rows that are 'user', and any write
/// through the app flips a row to 'user' permanently. Every screen that shows
/// one of these rows shows which it is, so a reader can tell a definition they
/// wrote from one that arrived in the box.
enum Source {
  seed('seed'),
  user('user');

  const Source(this.wire);

  final String wire;

  static Source fromWire(String s) =>
      s == 'user' ? Source.user : Source.seed;

  bool get isDefault => this == Source.seed;
}

/// The marker on a saved run that came out of the demonstration seed rather
/// than out of somebody's own log file.
///
/// backend/domain declares the same string, and the gate compares the two. It
/// is in the DATA, not only in the interface: a screen can be wrong about which
/// rows are made up, a reference that begins with these characters cannot be.
const String sampleReferencePrefix = 'SAMPLE-';

/// How much a finding costs the reader of the report, on the four-way axis this
/// app defines.
class Tier {
  const Tier(this.value);

  final int value;

  static const int lowest = 1;
  static const int highest = 4;

  bool get known => value >= lowest && value <= highest;

  String get label {
    switch (value) {
      case 1:
        return 'the report is not a coverage figure';
      case 2:
        return 'a pattern cannot do its job';
      case 3:
        return 'a line the set does not cover';
      case 4:
        return 'a field that is declared and not filled';
      default:
        return 'outside the four-way scale';
    }
  }

  String get short {
    switch (value) {
      case 1:
        return 'config';
      case 2:
        return 'pattern';
      case 3:
        return 'lines';
      case 4:
        return 'field';
      default:
        return 'other';
    }
  }

  @override
  bool operator ==(Object other) => other is Tier && other.value == value;

  @override
  int get hashCode => value.hashCode;
}

/// The two libraries that ship.
const String libraryEcsV1 = 'ecs-v1';
const String libraryLegacy = 'legacy';
const String defaultLibrary = libraryEcsV1;

/// One named piece a grok expression can be built out of.
class GrokPattern {
  const GrokPattern({
    required this.library,
    required this.name,
    required this.definition,
    required this.citation,
    required this.active,
    required this.source,
  });

  final String library;
  final String name;
  final String definition;

  /// Where [definition] was copied from. A test in backend/store reads that
  /// file back and fails if the two have drifted apart.
  final String citation;
  final bool active;
  final Source source;

  factory GrokPattern.fromJson(Map<String, dynamic> j) => GrokPattern(
        library: j['library'] as String,
        name: j['name'] as String,
        definition: j['definition'] as String,
        citation: j['citation'] as String,
        active: j['active'] as bool,
        source: Source.fromWire(j['source'] as String),
      );
}

/// A page of the library, with how many rows matched in all.
class PatternPage {
  const PatternPage({
    required this.patterns,
    required this.total,
    required this.limit,
    required this.offset,
  });

  final List<GrokPattern> patterns;
  final int total;
  final int limit;
  final int offset;
}

/// One library and how much of it the reader has made their own.
class LibrarySummary {
  const LibrarySummary({
    required this.name,
    required this.total,
    required this.active,
    required this.editedByYou,
  });

  final String name;
  final int total;
  final int active;
  final int editedByYou;

  factory LibrarySummary.fromJson(Map<String, dynamic> j) => LibrarySummary(
        name: j['name'] as String,
        total: j['total'] as int,
        active: j['active'] as int,
        editedByYou: j['editedByYou'] as int,
      );
}

/// One row of the corpus that decides what this app may say.
class FindingRule {
  const FindingRule({
    required this.code,
    required this.title,
    required this.tier,
    required this.leavesOpen,
    required this.active,
    required this.source,
  });

  final String code;
  final String title;
  final Tier tier;

  /// The honest half: what a finding with this code does NOT settle.
  final String leavesOpen;
  final bool active;
  final Source source;

  factory FindingRule.fromJson(Map<String, dynamic> j) => FindingRule(
        code: j['code'] as String,
        title: j['title'] as String,
        tier: Tier(j['tier'] as int),
        leavesOpen: j['leavesOpen'] as String,
        active: j['active'] as bool,
        source: Source.fromWire(j['source'] as String),
      );
}

/// One operational default: a budget or a cap.
class RunSetting {
  const RunSetting({
    required this.key,
    required this.label,
    required this.unit,
    required this.valueInt,
    required this.source,
  });

  final String key;
  final String label;
  final String unit;
  final int valueInt;
  final Source source;

  factory RunSetting.fromJson(Map<String, dynamic> j) => RunSetting(
        key: j['key'] as String,
        label: j['label'] as String,
        unit: j['unit'] as String,
        valueInt: j['valueInt'] as int,
        source: Source.fromWire(j['source'] as String),
      );
}

/// Which regular-expression library did the matching, and which one it is not.
class EngineInfo {
  const EngineInfo({
    required this.module,
    required this.version,
    required this.name,
    required this.targetEngine,
    required this.note,
    required this.divergences,
  });

  final String module;
  final String version;
  final String name;

  /// The engine the pipeline this is being compared against actually runs.
  final String targetEngine;

  /// The sentence every report carries.
  final String note;

  /// The shipped patterns this engine is known not to build.
  final List<EngineDivergence> divergences;

  factory EngineInfo.fromJson(Map<String, dynamic> j) => EngineInfo(
        module: j['module'] as String,
        version: j['version'] as String,
        name: j['name'] as String,
        targetEngine: j['targetEngine'] as String,
        note: j['note'] as String,
        divergences: (j['divergences'] as List<dynamic>)
            .map((d) => EngineDivergence.fromJson(d as Map<String, dynamic>))
            .toList(),
      );
}

class EngineDivergence {
  const EngineDivergence({
    required this.library,
    required this.name,
    required this.reason,
  });

  final String library;
  final String name;
  final String reason;

  factory EngineDivergence.fromJson(Map<String, dynamic> j) => EngineDivergence(
        library: j['library'] as String,
        name: j['name'] as String,
        reason: j['reason'] as String,
      );
}

/// One thing a report says, anchored to a place in what the user put in, with
/// the part it does not settle stated beside it.
class Finding {
  const Finding({
    required this.code,
    required this.tier,
    required this.title,
    required this.leavesOpen,
    required this.locationKind,
    required this.locationName,
    required this.locationLine,
    required this.entryIndex,
    required this.detail,
    required this.excerpt,
  });

  final String code;
  final Tier tier;
  final String title;
  final String leavesOpen;
  final String locationKind;
  final String locationName;
  final int locationLine;
  final int entryIndex;
  final String detail;
  final String excerpt;

  String get where =>
      locationLine > 0 ? '$locationName:$locationLine' : locationName;

  factory Finding.fromJson(Map<String, dynamic> j) => Finding(
        code: j['code'] as String,
        tier: Tier(j['tier'] as int),
        title: j['title'] as String,
        leavesOpen: j['leavesOpen'] as String,
        locationKind: j['locationKind'] as String,
        locationName: j['locationName'] as String,
        locationLine: j['locationLine'] as int,
        entryIndex: j['entryIndex'] as int,
        detail: j['detail'] as String,
        excerpt: j['excerpt'] as String,
      );
}

/// The absence of a share, as opposed to a share of nothing.
const int shareUnknown = -1;

/// Renders basis points as a percentage to two places, or an em-dash when there
/// is no honest figure.
///
/// A quantised number that hit a boundary is a wrong number presented as fact,
/// so the absence of a figure is rendered as an absence and never as 0.00%.
String formatBasisPoints(int bp) {
  if (bp == shareUnknown) {
    return '—';
  }
  final whole = bp ~/ 100;
  final frac = (bp % 100).abs();
  return '$whole.${frac.toString().padLeft(2, '0')}%';
}

/// n over d in basis points, truncated downwards, or [shareUnknown].
int shareOf(int n, int d) {
  if (d <= 0) {
    return shareUnknown;
  }
  if (n <= 0) {
    return 0;
  }
  final bp = (n * 10000) ~/ d;
  return bp > 10000 ? 10000 : bp;
}

/// A saved run: the two inputs kept verbatim, and the counts they produced.
class Run {
  const Run({
    required this.id,
    required this.reference,
    required this.title,
    required this.patternSetName,
    required this.logName,
    required this.runDate,
    required this.library,
    required this.engine,
    required this.patternSetText,
    required this.logText,
    required this.modelled,
    required this.lineCount,
    required this.examined,
    required this.matched,
    required this.unmatched,
    required this.abandoned,
    required this.notExamined,
    required this.entryCount,
    required this.compiled,
    required this.fired,
    required this.coverageKnown,
    required this.coverageBp,
    required this.findingCount,
    required this.source,
    required this.findings,
  });

  final int id;
  final String reference;
  final String title;
  final String patternSetName;
  final String logName;
  final String runDate;
  final String library;
  final String engine;
  final String patternSetText;
  final String logText;
  final bool modelled;
  final int lineCount;
  final int examined;
  final int matched;
  final int unmatched;
  final int abandoned;
  final int notExamined;
  final int entryCount;
  final int compiled;
  final int fired;
  final bool coverageKnown;
  final int coverageBp;
  final int findingCount;
  final Source source;
  final List<Finding> findings;

  /// Whether this run came out of the demonstration seed rather than out of
  /// somebody's own log.
  bool get isSample => reference.startsWith(sampleReferencePrefix);

  String get coverage => coverageKnown ? formatBasisPoints(coverageBp) : '—';

  factory Run.fromJson(Map<String, dynamic> j) => Run(
        id: j['id'] as int,
        reference: j['reference'] as String,
        title: j['title'] as String,
        patternSetName: j['patternSetName'] as String,
        logName: j['logName'] as String,
        runDate: j['runDate'] as String,
        library: j['library'] as String,
        engine: j['engine'] as String,
        patternSetText: j['patternSetText'] as String,
        logText: j['logText'] as String,
        modelled: j['modelled'] as bool,
        lineCount: j['lineCount'] as int,
        examined: j['examined'] as int,
        matched: j['matched'] as int,
        unmatched: j['unmatched'] as int,
        abandoned: j['abandoned'] as int,
        notExamined: j['notExamined'] as int,
        entryCount: j['entryCount'] as int,
        compiled: j['compiled'] as int,
        fired: j['fired'] as int,
        coverageKnown: j['coverageKnown'] as bool,
        coverageBp: j['coverageBp'] as int,
        findingCount: j['findingCount'] as int,
        source: Source.fromWire(j['source'] as String),
        findings: (j['findings'] as List<dynamic>? ?? <dynamic>[])
            .map((f) => Finding.fromJson(f as Map<String, dynamic>))
            .toList(),
      );
}

/// One declared capture and what arrived in it.
class FieldReport {
  const FieldReport({
    required this.name,
    required this.converter,
    required this.filled,
    required this.empty,
    required this.absent,
  });

  final String name;
  final String converter;
  final int filled;
  final int empty;
  final int absent;

  int get missing => empty + absent;

  factory FieldReport.fromJson(Map<String, dynamic> j) => FieldReport(
        name: j['name'] as String,
        converter: j['converter'] as String,
        filled: j['filled'] as int,
        empty: j['empty'] as int,
        absent: j['absent'] as int,
      );
}

/// One expression of the set and what it did.
class EntryReport {
  const EntryReport({
    required this.index,
    required this.expression,
    required this.line,
    required this.status,
    required this.compiled,
    required this.reason,
    required this.regexSource,
    required this.unknownNames,
    required this.retiredNames,
    required this.recursiveNames,
    required this.usedNames,
    required this.duplicateNames,
    required this.fields,
    required this.hits,
    required this.shareBp,
    required this.share,
  });

  final int index;
  final String expression;
  final int line;
  final String status;

  /// Whether this expression was actually tried against lines. An expression
  /// that was not compiled has [hits] of zero, and that zero must never be read
  /// as "this pattern is dead weight".
  final bool compiled;
  final String reason;
  final String regexSource;
  final List<String> unknownNames;
  final List<String> retiredNames;
  final List<String> recursiveNames;
  final List<String> usedNames;
  final List<String> duplicateNames;
  final List<FieldReport> fields;
  final int hits;
  final int shareBp;
  final String share;

  factory EntryReport.fromJson(Map<String, dynamic> j) => EntryReport(
        index: j['index'] as int,
        expression: j['expression'] as String,
        line: j['line'] as int,
        status: j['status'] as String,
        compiled: j['compiled'] as bool,
        reason: j['reason'] as String,
        regexSource: j['regexSource'] as String,
        unknownNames: _strings(j['unknownNames']),
        retiredNames: _strings(j['retiredNames']),
        recursiveNames: _strings(j['recursiveNames']),
        usedNames: _strings(j['usedNames']),
        duplicateNames: _strings(j['duplicateNames']),
        fields: (j['fields'] as List<dynamic>)
            .map((f) => FieldReport.fromJson(f as Map<String, dynamic>))
            .toList(),
        hits: j['hits'] as int,
        shareBp: j['shareBp'] as int,
        share: j['share'] as String,
      );
}

List<String> _strings(dynamic v) =>
    (v as List<dynamic>? ?? <dynamic>[]).map((e) => e as String).toList();

/// One real line of the user's log.
class Exemplar {
  const Exemplar({required this.line, required this.text});

  final int line;
  final String text;

  factory Exemplar.fromJson(Map<String, dynamic> j) =>
      Exemplar(line: j['line'] as int, text: j['text'] as String);
}

/// One shape of unmatched line, with how many lines had it.
class Cluster {
  const Cluster({
    required this.shape,
    required this.count,
    required this.firstLine,
    required this.exemplars,
  });

  final String shape;
  final int count;
  final int firstLine;
  final List<Exemplar> exemplars;

  factory Cluster.fromJson(Map<String, dynamic> j) => Cluster(
        shape: j['shape'] as String,
        count: j['count'] as int,
        firstLine: j['firstLine'] as int,
        exemplars: (j['exemplars'] as List<dynamic>)
            .map((e) => Exemplar.fromJson(e as Map<String, dynamic>))
            .toList(),
      );
}

/// A whole report: what was put in, what came out, and what it does not say.
class Report {
  const Report({
    required this.patternSetName,
    required this.logName,
    required this.form,
    required this.library,
    required this.engine,
    required this.engineNote,
    required this.modelled,
    required this.ok,
    required this.neutralReason,
    required this.lineCount,
    required this.examined,
    required this.matched,
    required this.unmatched,
    required this.abandoned,
    required this.notExamined,
    required this.notExaminedReason,
    required this.coverageKnown,
    required this.coverageUnknownReason,
    required this.coverageBp,
    required this.coverage,
    required this.coverageNumerator,
    required this.coverageDenominator,
    required this.partialSet,
    required this.entries,
    required this.clusters,
    required this.clustersOmitted,
    required this.clusterLinesOmitted,
    required this.findings,
    required this.truncated,
    required this.truncatedAt,
    required this.logTooLarge,
    required this.patternSetTooLarge,
    required this.patternsConsidered,
    required this.patternsUsed,
    required this.compiledEntryCount,
    required this.firedEntryCount,
    required this.text,
  });

  final String patternSetName;
  final String logName;
  final String form;
  final String library;

  /// Which regular-expression library did the matching. It is on every report
  /// because a coverage figure produced by one engine is not a prediction about
  /// a pipeline running another.
  final String engine;
  final String engineNote;
  final bool modelled;
  final bool ok;
  final String neutralReason;
  final int lineCount;
  final int examined;
  final int matched;
  final int unmatched;
  final int abandoned;
  final int notExamined;
  final String notExaminedReason;

  /// Whether there is an honest coverage figure at all. A zero means nothing
  /// matched; the absence of a figure means nothing was measured, and the two
  /// are not the same.
  final bool coverageKnown;

  /// Why a run that happened produced no figure, in the words the binary uses,
  /// or empty when there is a figure or another sentence on the screen already
  /// explains the absence.
  final String coverageUnknownReason;
  final int coverageBp;
  final String coverage;
  final String coverageNumerator;
  final String coverageDenominator;

  /// Whether at least one expression did not compile, so the coverage figure is
  /// about the patterns that ran and not about the set.
  final bool partialSet;
  final List<EntryReport> entries;
  final List<Cluster> clusters;
  final int clustersOmitted;
  final int clusterLinesOmitted;
  final List<Finding> findings;
  final bool truncated;
  final int truncatedAt;
  final bool logTooLarge;
  final bool patternSetTooLarge;
  final int patternsConsidered;
  final int patternsUsed;
  final int compiledEntryCount;
  final int firedEntryCount;

  /// The report as the command line prints it.
  final String text;

  factory Report.fromJson(Map<String, dynamic> j) => Report(
        patternSetName: j['patternSetName'] as String,
        logName: j['logName'] as String,
        form: j['form'] as String,
        library: j['library'] as String,
        engine: j['engine'] as String,
        engineNote: j['engineNote'] as String,
        modelled: j['modelled'] as bool,
        ok: j['ok'] as bool,
        neutralReason: j['neutralReason'] as String,
        lineCount: j['lineCount'] as int,
        examined: j['examined'] as int,
        matched: j['matched'] as int,
        unmatched: j['unmatched'] as int,
        abandoned: j['abandoned'] as int,
        notExamined: j['notExamined'] as int,
        notExaminedReason: j['notExaminedReason'] as String,
        coverageKnown: j['coverageKnown'] as bool,
        coverageUnknownReason: j['coverageUnknownReason'] as String? ?? '',
        coverageBp: j['coverageBp'] as int,
        coverage: j['coverage'] as String,
        coverageNumerator: j['coverageNumerator'] as String,
        coverageDenominator: j['coverageDenominator'] as String,
        partialSet: j['partialSet'] as bool,
        entries: (j['entries'] as List<dynamic>)
            .map((e) => EntryReport.fromJson(e as Map<String, dynamic>))
            .toList(),
        clusters: (j['clusters'] as List<dynamic>)
            .map((c) => Cluster.fromJson(c as Map<String, dynamic>))
            .toList(),
        clustersOmitted: j['clustersOmitted'] as int,
        clusterLinesOmitted: j['clusterLinesOmitted'] as int,
        findings: (j['findings'] as List<dynamic>)
            .map((f) => Finding.fromJson(f as Map<String, dynamic>))
            .toList(),
        truncated: j['truncated'] as bool,
        truncatedAt: j['truncatedAt'] as int,
        logTooLarge: j['logTooLarge'] as bool,
        patternSetTooLarge: j['patternSetTooLarge'] as bool,
        patternsConsidered: j['patternsConsidered'] as int,
        patternsUsed: j['patternsUsed'] as int,
        compiledEntryCount: j['compiledEntryCount'] as int,
        firedEntryCount: j['firedEntryCount'] as int,
        text: j['text'] as String,
      );
}
