import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/domain/expand.dart';
import 'package:parsegap_app/domain/models.dart';
import 'package:parsegap_app/domain/patternset.dart';
import 'package:parsegap_app/domain/shape.dart';

/// THE PARITY GATE.
///
/// Three pieces of backend/domain are written a second time in Dart, because
/// the browser demonstration has no Go behind it: the pattern-set reader, the
/// expander and the line-shape normaliser. Two implementations of the same rule
/// is two chances to be wrong, so the answer is written down once, in
/// test/fixtures/domain_parity.json, by the Go side.
///
/// TestParityFixtureIsCurrent in backend/store fails if that file is no longer
/// what Go produces. This fails if Dart does not produce it. Neither side can
/// drift without a red test.
void main() {
  final file = File('test/fixtures/domain_parity.json');
  final fixture = jsonDecode(file.readAsStringSync()) as Map<String, dynamic>;

  final library = PatternLibrary(
    fixture['libraryName'] as String,
    (fixture['patterns'] as List<dynamic>).map((p) {
      final m = p as Map<String, dynamic>;
      return GrokPattern(
        library: fixture['libraryName'] as String,
        name: m['name'] as String,
        definition: m['definition'] as String,
        citation: 'the parity fixture',
        active: m['active'] as bool,
        source: Source.seed,
      );
    }),
  );

  test('the fixture is not empty, so its silence would not be a pass', () {
    expect((fixture['expand'] as List<dynamic>).length, greaterThan(10));
    expect((fixture['patternSets'] as List<dynamic>).length, greaterThan(10));
    expect((fixture['shapes'] as List<dynamic>).length, greaterThan(5));
  });

  group('the expander agrees with the Go one', () {
    for (final raw in fixture['expand'] as List<dynamic>) {
      final c = raw as Map<String, dynamic>;
      test(c['name'] as String, () {
        final got = expand(c['expr'] as String, library);
        expect(got.source, c['source'] as String? ?? '',
            reason: 'the expanded expression');
        expect(got.fields.map((f) => f.name).toList(), _strings(c['fields']),
            reason: 'the declared field names');
        expect(got.fields.map((f) => f.group).toList(), _strings(c['groups']),
            reason: 'the synthetic group names');
        expect(got.fields.map((f) => f.converter).toList(),
            _strings(c['converters']),
            reason: 'the converters');
        expect(got.unknownNames, _strings(c['unknownNames']));
        expect(got.retiredNames, _strings(c['retiredNames']));
        expect(got.recursiveNames, _strings(c['recursiveNames']));
        expect(got.usedNames, _strings(c['usedNames']));
        expect(duplicateFieldNames(got.fields), _strings(c['duplicates']));
      });
    }
  });

  group('the pattern-set reader agrees with the Go one', () {
    for (final raw in fixture['patternSets'] as List<dynamic>) {
      final c = raw as Map<String, dynamic>;
      test(c['name'] as String, () {
        final set = parsePatternSet(c['text'] as String, 'fixture.conf');
        expect(set.form.wire, c['form'] as String);
        expect(set.modelled, c['modelled'] as bool);
        expect(set.entries.map((e) => e.expression).toList(),
            _strings(c['expressions']),
            reason: 'the expressions, in order');
        expect(set.entries.map((e) => e.line).toList(), _ints(c['lines']),
            reason: 'the line each expression was written on');
        expect(set.notes.map((n) => n.code).toList(), _strings(c['noteCodes']),
            reason: 'the notes about the shape of the configuration');
        expect(set.notes.map((n) => n.line).toList(), _ints(c['noteLines']));
        expect(set.sourceFields, _strings(c['sourceFields']));
        final definitions = set.definitions.entries
            .map((e) => '${e.key}=${e.value}')
            .toList()
          ..sort();
        expect(definitions, _strings(c['definitions'])..sort());
      });
    }
  });

  group('the shape normaliser agrees with the Go one', () {
    for (final raw in fixture['shapes'] as List<dynamic>) {
      final c = raw as Map<String, dynamic>;
      test(c['name'] as String, () {
        expect(
          normaliseShape(c['line'] as String? ?? '', c['maxChars'] as int? ?? 0),
          c['shape'] as String? ?? '',
        );
      });
    }
  });

  group('the figures render the same way on both sides', () {
    test('basis points', () {
      expect(formatBasisPoints(10000), '100.00%');
      expect(formatBasisPoints(8250), '82.50%');
      expect(formatBasisPoints(3333), '33.33%');
      expect(formatBasisPoints(0), '0.00%');
      expect(formatBasisPoints(5), '0.05%');
      // The absence of a figure renders as an absence, never as a zero.
      expect(formatBasisPoints(shareUnknown), '—');
    });

    test('a share truncates downwards and refuses a zero denominator', () {
      expect(shareOf(1, 3), 3333);
      expect(shareOf(2, 3), 6666);
      expect(shareOf(33, 40), 8250);
      expect(shareOf(0, 40), 0);
      expect(shareOf(0, 0), shareUnknown);
      expect(shareOf(5, 0), shareUnknown);
    });
  });
}

List<String> _strings(dynamic v) =>
    (v as List<dynamic>? ?? <dynamic>[]).map((e) => e as String).toList();

List<int> _ints(dynamic v) =>
    (v as List<dynamic>? ?? <dynamic>[]).map((e) => e as int).toList();
