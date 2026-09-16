import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/data/demo_seed.dart';
import 'package:parsegap_app/data/reference_seed.dart';
import 'package:parsegap_app/domain/models.dart';

/// THE SEED PARITY GATE.
///
/// The browser demonstration carries its own copy of the pattern library, the
/// finding corpus, the settings and the three sample runs, because it has no
/// binary behind it. A copy that has drifted from db/seed/ is a page that says
/// something about a pattern set which the product does not say, and that is the
/// one thing a demonstration must never do. So this reads the SQL that ships and
/// holds the Dart to it, row by row and field by field.
void main() {
  /// db/seed, relative to app/, which is where `flutter test` runs.
  File seedFile(String name) => File('../db/seed/$name');

  test('both seed files are there and are not empty', () {
    for (final name in <String>['reference.sql', 'demo.sql']) {
      final f = seedFile(name);
      expect(f.existsSync(), isTrue, reason: '${f.path} does not exist');
      expect(f.readAsStringSync().length, greaterThan(500));
    }
  });

  group('the reference corpus', () {
    final statements = sqlStatements(seedFile('reference.sql').readAsStringSync());

    test('every seeded pattern is in the Dart copy, unchanged', () {
      final fromSql = <String, GrokPattern>{};
      for (final s in statements) {
        if (!s.contains('INSERT INTO grok_pattern')) {
          continue;
        }
        final v = sqlStrings(s);
        // profile 1, library, name, definition, citation, 'seed', then the
        // clauses of the upsert.
        final pattern = GrokPattern(
          library: v[0],
          name: v[1],
          definition: v[2],
          citation: v[3],
          active: true,
          source: Source.seed,
        );
        fromSql['${pattern.library}/${pattern.name}'] = pattern;
      }
      expect(fromSql.length, greaterThan(600),
          reason: 'the reference seed should carry the whole shipped library');

      final fromDart = <String, GrokPattern>{
        for (final p in referencePatterns) '${p.library}/${p.name}': p,
      };
      expect(fromDart.length, fromSql.length,
          reason: 'the two copies hold different numbers of patterns');

      for (final entry in fromSql.entries) {
        final dart = fromDart[entry.key];
        expect(dart, isNotNull, reason: '${entry.key} is in the SQL and not in Dart');
        expect(dart!.definition, entry.value.definition,
            reason: '${entry.key} has a different definition');
        expect(dart.citation, entry.value.citation,
            reason: '${entry.key} cites a different file');
        expect(dart.source, Source.seed);
        expect(dart.active, isTrue);
      }
    });

    test('every seeded rule is in the Dart copy, unchanged', () {
      final fromSql = <String, FindingRule>{};
      for (final s in statements) {
        if (!s.contains('INSERT INTO finding_rule')) {
          continue;
        }
        final v = sqlStrings(s);
        final tier = RegExp(r"',\s*(\d+),\s*'").firstMatch(s);
        expect(tier, isNotNull, reason: 'cannot read the tier out of: $s');
        fromSql[v[0]] = FindingRule(
          code: v[0],
          title: v[1],
          tier: Tier(int.parse(tier!.group(1)!)),
          leavesOpen: v[2],
          active: true,
          source: Source.seed,
        );
      }
      expect(fromSql.length, greaterThan(10));

      final fromDart = <String, FindingRule>{
        for (final r in referenceRules) r.code: r,
      };
      expect(fromDart.length, fromSql.length);
      for (final entry in fromSql.entries) {
        final dart = fromDart[entry.key];
        expect(dart, isNotNull, reason: '${entry.key} is in the SQL and not in Dart');
        expect(dart!.title, entry.value.title);
        expect(dart.tier.value, entry.value.tier.value);
        expect(dart.leavesOpen, entry.value.leavesOpen);
        expect(dart.leavesOpen.trim(), isNotEmpty,
            reason: '${entry.key} says nothing about what it leaves open');
      }
    });

    test('every seeded setting is in the Dart copy, unchanged', () {
      final fromSql = <String, RunSetting>{};
      for (final s in statements) {
        if (!s.contains('INSERT INTO run_setting')) {
          continue;
        }
        final v = sqlStrings(s);
        final value = RegExp(r"',\s*(\d+),\s*'seed'").firstMatch(s);
        expect(value, isNotNull, reason: 'cannot read the value out of: $s');
        fromSql[v[0]] = RunSetting(
          key: v[0],
          label: v[1],
          unit: v[2],
          valueInt: int.parse(value!.group(1)!),
          source: Source.seed,
        );
      }
      expect(fromSql.length, greaterThan(5));

      final fromDart = <String, RunSetting>{
        for (final s in referenceSettings) s.key: s,
      };
      expect(fromDart.length, fromSql.length);
      for (final entry in fromSql.entries) {
        final dart = fromDart[entry.key];
        expect(dart, isNotNull, reason: '${entry.key} is in the SQL and not in Dart');
        expect(dart!.label, entry.value.label);
        expect(dart.unit, entry.value.unit);
        expect(dart.valueInt, entry.value.valueInt);
      }
    });
  });

  group('the three sample runs', () {
    final sql = seedFile('demo.sql').readAsStringSync();

    test('the same references, and every one of them marked as a sample', () {
      expect(demoRuns.length, greaterThan(2));
      for (final run in demoRuns) {
        expect(run.reference.startsWith(sampleReferencePrefix), isTrue,
            reason: '${run.reference} does not carry the sample marker');
        expect(sql.contains("'${run.reference}'"), isTrue,
            reason: '${run.reference} is in Dart and not in demo.sql');
      }
    });

    test('the counts in Dart are the counts in the SQL', () {
      for (final run in demoRuns) {
        final block = _runBlock(sql, run.reference);
        expect(block, isNotNull, reason: 'no INSERT for ${run.reference}');
        // The numeric tail of the VALUES list, in the order the columns are
        // written: modelled, lines, examined, matched, unmatched, timedOut,
        // notExamined, entries, compiled, fired, coverage, findings.
        final numbers = RegExp(r'(\d+|NULL),\s*\d+,\s*.user.\)$')
            .hasMatch(block!.replaceAll('\n', ' ').trim());
        expect(numbers, isTrue,
            reason: 'the VALUES tail of ${run.reference} is not the shape this '
                'test knows how to read');
        for (final n in <int>[
          run.lineCount,
          run.examined,
          run.matched,
          run.unmatched,
          run.entryCount,
          run.compiled,
          run.fired,
        ]) {
          expect(block.contains('$n'), isTrue,
              reason: '${run.reference} should carry the count $n');
        }
        if (run.coverageKnown) {
          expect(block.contains('${run.coverageBp},'), isTrue,
              reason: '${run.reference} should carry coverage ${run.coverageBp}');
        } else {
          expect(block.contains('NULL'), isTrue,
              reason: '${run.reference} has no coverage figure and the SQL '
                  'should store NULL, never a zero');
        }
      }
    });

    test('every finding in Dart is a finding in the SQL, with the same code and place', () {
      for (final run in demoRuns) {
        for (final f in run.findings) {
          expect(sql.contains("'${f.code}'"), isTrue,
              reason: '${run.reference}: ${f.code} is in Dart and not in the SQL');
          expect(sql.contains(_sqlQuoted(f.detail)), isTrue,
              reason: '${run.reference}: the detail of ${f.code} differs');
        }
      }
    });

    test('a saved run records which engine produced it', () {
      for (final run in demoRuns) {
        expect(run.engine, isNotEmpty);
        expect(sql.contains("'${run.engine}'"), isTrue);
      }
    });
  });
}

String _sqlQuoted(String s) => s.replaceAll("'", "''");

String? _runBlock(String sql, String reference) {
  final start = sql.indexOf("VALUES (1, '$reference'");
  if (start < 0) {
    return null;
  }
  final end = sql.indexOf('ON CONFLICT', start);
  return end < 0 ? sql.substring(start) : sql.substring(start, end);
}

/// Unwraps a single-quoted SQL string starting at [start], returning the value
/// with doubled quotes collapsed, and the index after the closing quote.
({String value, int next}) readSqlString(String sql, int start) {
  final buf = StringBuffer();
  var i = start + 1;
  while (i < sql.length) {
    if (sql[i] == "'") {
      if (i + 1 < sql.length && sql[i + 1] == "'") {
        buf.write("'");
        i += 2;
        continue;
      }
      return (value: buf.toString(), next: i + 1);
    }
    buf.write(sql[i]);
    i++;
  }
  return (value: buf.toString(), next: i);
}

/// Every single-quoted string in one statement, in order, stopping at the
/// ON CONFLICT clause so the guard's own literals are not counted as values.
List<String> sqlStrings(String statement) {
  final head = statement.contains('ON CONFLICT')
      ? statement.substring(0, statement.indexOf('ON CONFLICT'))
      : statement;
  final out = <String>[];
  var i = 0;
  while (i < head.length) {
    if (head[i] == "'") {
      final read = readSqlString(head, i);
      out.add(read.value);
      i = read.next;
      continue;
    }
    i++;
  }
  // The last string of every reference-seed VALUES list is the provenance
  // marker, which is not a value column.
  if (out.isNotEmpty && out.last == 'seed') {
    out.removeLast();
  }
  return out;
}

/// Splits a seed file into its statements, respecting quoted strings and
/// dropping line comments.
List<String> sqlStatements(String sql) {
  final out = <String>[];
  final buf = StringBuffer();
  var i = 0;
  while (i < sql.length) {
    if (sql[i] == "'") {
      final read = readSqlString(sql, i);
      buf.write("'${read.value.replaceAll("'", "''")}'");
      i = read.next;
      continue;
    }
    if (sql[i] == '-' && i + 1 < sql.length && sql[i + 1] == '-') {
      final nl = sql.indexOf('\n', i);
      i = nl < 0 ? sql.length : nl;
      continue;
    }
    if (sql[i] == ';') {
      out.add(buf.toString());
      buf.clear();
      i++;
      continue;
    }
    buf.write(sql[i]);
    i++;
  }
  if (buf.toString().trim().isNotEmpty) {
    out.add(buf.toString());
  }
  return out;
}
