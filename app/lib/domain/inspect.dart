/// What the interface can work out about a pattern set without matching a line.
///
/// This is the half of the product that is pure string work: reading the set,
/// expanding every expression against the corpus, and saying which names could
/// not be resolved and which fields are declared twice. It runs the same way in
/// both builds, which is why the browser demonstration can show something real
/// rather than a picture of something real.
///
/// What it deliberately does NOT do is match lines. The product matches with
/// github.com/dlclark/regexp2; a browser has no such engine, and a page that
/// quietly matched with the browser's own would be reporting a different
/// engine's answer under the product's name. So the counts -- coverage, hits,
/// fall-through shapes -- come only from the binary, and the screen says so
/// where the binary is not there.
library;

import 'codes.dart';
import 'expand.dart';
import 'models.dart';
import 'patternset.dart';

/// One expression of the set and what expanding it produced.
class InspectedEntry {
  const InspectedEntry({
    required this.index,
    required this.expression,
    required this.line,
    required this.expansion,
    required this.duplicateNames,
    required this.recordedDivergences,
  });

  final int index;
  final String expression;
  final int line;
  final Expansion expansion;
  final List<String> duplicateNames;

  /// Shipped patterns this expression reaches that the product's engine is
  /// recorded as unable to build.
  final List<EngineDivergence> recordedDivergences;

  bool get resolved => expansion.resolved;
}

/// Everything a screen needs to show about a pattern set.
class Inspection {
  const Inspection({
    required this.form,
    required this.name,
    required this.modelled,
    required this.entries,
    required this.definitions,
    required this.sourceFields,
    required this.findings,
    required this.patternsUsed,
  });

  final SetForm form;
  final String name;

  /// Whether the set can be read as an ordered, first-match-wins list. When it
  /// cannot, no coverage figure may be shown for it, by either build.
  final bool modelled;
  final List<InspectedEntry> entries;
  final Map<String, String> definitions;
  final List<String> sourceFields;

  /// The findings the corpus allows, from what could be established without
  /// matching anything.
  final List<Finding> findings;

  /// How many distinct library names the whole set reached.
  final int patternsUsed;
}

/// Reads and expands a pattern set.
Inspection inspectPatternSet({
  required String text,
  required String name,
  required PatternLibrary library,
  required List<FindingRule> corpus,
  required List<EngineDivergence> divergences,
}) {
  final set = parsePatternSet(text, name);
  final lib = library.withInlineDefinitions(set.definitions);

  final raw = <Finding>[];
  for (final note in set.notes) {
    raw.add(_bare(note.code, 'pattern-set', set.name, note.line, 0, note.detail, note.excerpt));
  }

  final entries = <InspectedEntry>[];
  final used = <String>{};
  for (final entry in set.entries) {
    final exp = expand(entry.expression, lib);
    final duplicates = duplicateFieldNames(exp.fields);
    used.addAll(exp.usedNames);

    final recorded = <EngineDivergence>[];
    for (final d in divergences) {
      if (d.library == library.name && exp.usedNames.contains(d.name)) {
        recorded.add(d);
      }
    }

    entries.add(InspectedEntry(
      index: entry.index,
      expression: entry.expression,
      line: entry.line,
      expansion: exp,
      duplicateNames: duplicates,
      recordedDivergences: recorded,
    ));

    if (exp.unknownNames.isNotEmpty) {
      raw.add(_bare(
          codePatternUnknownName,
          'pattern-set',
          set.name,
          entry.line,
          entry.index,
          'the expression names %{${exp.unknownNames.join('}, %{')}}, '
              'which the ${library.name} library does not carry',
          entry.expression));
    }
    if (exp.retiredNames.isNotEmpty) {
      raw.add(_bare(
          codePatternRetiredName,
          'pattern-set',
          set.name,
          entry.line,
          entry.index,
          'the expression names %{${exp.retiredNames.join('}, %{')}}, '
              'which is in the library and has been retired',
          entry.expression));
    }
    if (exp.recursiveNames.isNotEmpty) {
      raw.add(_bare(
          codePatternRecursiveName,
          'pattern-set',
          set.name,
          entry.line,
          entry.index,
          '%{${exp.recursiveNames.join('}, %{')}} expands into itself',
          entry.expression));
    }
    for (final d in recorded) {
      raw.add(_bare(
          codePatternCompileFailed,
          'pattern-set',
          set.name,
          entry.line,
          entry.index,
          'the expression reaches %{${d.name}}, which this product records as a '
              'pattern its engine cannot build: ${d.reason}',
          entry.expression));
    }
    for (final name in duplicates) {
      raw.add(_bare(
          codeFieldDeclaredTwice,
          'pattern-set',
          set.name,
          entry.line,
          entry.index,
          'the expression declares the field $name more than once',
          entry.expression));
    }
  }

  // The corpus has the last word: an observation whose code it does not carry,
  // or whose rule has been retired, is dropped.
  final byCode = <String, FindingRule>{for (final r in corpus) r.code: r};
  final kept = <Finding>[];
  for (final f in raw) {
    final rule = byCode[f.code];
    if (rule == null || !rule.active) {
      continue;
    }
    kept.add(Finding(
      code: f.code,
      tier: rule.tier,
      title: rule.title,
      leavesOpen: rule.leavesOpen,
      locationKind: f.locationKind,
      locationName: f.locationName,
      locationLine: f.locationLine,
      entryIndex: f.entryIndex,
      detail: f.detail,
      excerpt: f.excerpt,
    ));
  }
  kept.sort((a, b) {
    if (a.tier.value != b.tier.value) {
      return a.tier.value.compareTo(b.tier.value);
    }
    if (a.locationLine != b.locationLine) {
      return a.locationLine.compareTo(b.locationLine);
    }
    if (a.code != b.code) {
      return a.code.compareTo(b.code);
    }
    return a.detail.compareTo(b.detail);
  });

  return Inspection(
    form: set.form,
    name: set.name,
    modelled: set.modelled,
    entries: entries,
    definitions: set.definitions,
    sourceFields: set.sourceFields,
    findings: kept,
    patternsUsed: used.length,
  );
}

Finding _bare(String code, String kind, String name, int line, int entryIndex,
        String detail, String excerpt) =>
    Finding(
      code: code,
      tier: const Tier(0),
      title: '',
      leavesOpen: '',
      locationKind: kind,
      locationName: name,
      locationLine: line,
      entryIndex: entryIndex,
      detail: detail,
      excerpt: excerpt,
    );
