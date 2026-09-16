import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/data/api_client.dart';
import 'package:parsegap_app/data/demo_api_client.dart';
import 'package:parsegap_app/domain/models.dart';

void main() {
  test('the demonstration carries the whole shipped library', () async {
    final client = DemoApiClient();
    final libraries = await client.libraries();
    expect(libraries.map((l) => l.name), containsAll(<String>['ecs-v1', 'legacy']));
    final ecs = libraries.firstWhere((l) => l.name == 'ecs-v1');
    expect(ecs.total, greaterThan(300));
    expect(ecs.editedByYou, 0,
        reason: 'nothing has been edited on a page that has just loaded');
  });

  test('a page of the library is a page, and the total is the whole', () async {
    final client = DemoApiClient();
    final page = await client.patterns(library: 'ecs-v1', limit: 5);
    expect(page.patterns.length, 5);
    expect(page.total, greaterThan(300));
  });

  test('editing a pattern flips its provenance and never flips back', () async {
    final client = DemoApiClient();
    final before = (await client.patterns(library: 'ecs-v1', search: 'WORD')).patterns
        .firstWhere((p) => p.name == 'WORD');
    expect(before.source, Source.seed);

    final after = await client.updatePattern('ecs-v1', 'WORD', '[a-z]+', 'mine');
    expect(after.source, Source.user);
    expect(after.definition, '[a-z]+');

    final again = (await client.patterns(library: 'ecs-v1', search: 'WORD')).patterns
        .firstWhere((p) => p.name == 'WORD');
    expect(again.source, Source.user);
  });

  test('retiring a pattern keeps its definition', () async {
    final client = DemoApiClient();
    final retired = await client.setPatternActive('ecs-v1', 'WORD', active: false);
    expect(retired.active, isFalse);
    expect(retired.definition, isNotEmpty);
  });

  // The whole reason this client exists as a separate thing: it must not
  // pretend to match lines with an engine that is not the product's.
  test('the demonstration refuses to run a log, and says why', () async {
    final client = DemoApiClient();
    expect(client.canRunAgainstALog, isFalse);
    expect(client.cannotRunReason, contains('regexp2'));
    await expectLater(
      client.evaluate(
        patternSetText: '%{WORD:w}',
        patternSetName: 'p',
        logText: 'x\n',
        logName: 'l',
        library: 'ecs-v1',
      ),
      throwsA(isA<ApiException>()),
    );
  });

  test('the engine it names is the one the product matches with, and it says '
      'which one it is not', () async {
    final engine = await DemoApiClient().engine();
    expect(engine.module, 'github.com/dlclark/regexp2');
    expect(engine.targetEngine, contains('Oniguruma'));
    expect(engine.note, contains('different engines and can disagree'));
    expect(engine.divergences, isNotEmpty);
    for (final d in engine.divergences) {
      expect(d.reason.trim(), isNotEmpty);
    }
  });

  test('every saved run is a sample, and carries its engine and its wording',
      () async {
    final client = DemoApiClient();
    final runs = await client.runs();
    expect(runs, isNotEmpty);
    for (final summary in runs) {
      expect(summary.isSample, isTrue);
      final full = await client.run(summary.id);
      expect(full.engine, isNotEmpty);
      expect(full.patternSetText, isNotEmpty);
      expect(full.logText, isNotEmpty);
      for (final f in full.findings) {
        expect(f.title.trim(), isNotEmpty,
            reason: '${f.code} was shown with no meaning');
        expect(f.leavesOpen.trim(), isNotEmpty,
            reason: '${f.code} was shown with nothing it leaves open');
        expect(f.tier.known, isTrue);
      }
    }
  });

  test('the run made from a conditional configuration carries no coverage figure',
      () async {
    final client = DemoApiClient();
    final runs = await client.runs();
    final unmodelled = runs.where((r) => !r.modelled).toList();
    expect(unmodelled, isNotEmpty,
        reason: 'one of the samples exists to show this case');
    for (final r in unmodelled) {
      expect(r.coverageKnown, isFalse);
      expect(r.coverage, '—');
    }
  });

  test('the run with patterns that would not build reports them and does not '
      'call them dead weight', () async {
    final client = DemoApiClient();
    final runs = await client.runs();
    var found = false;
    for (final summary in runs) {
      final full = await client.run(summary.id);
      final failed = full.findings.where((f) => f.code == 'PGP-PAT-COMPILE-FAILED');
      if (failed.isEmpty) {
        continue;
      }
      found = true;
      final failedEntries = failed.map((f) => f.entryIndex).toSet();
      for (final f in full.findings) {
        if (f.code == 'PGP-PAT-NEVER-FIRED') {
          expect(failedEntries.contains(f.entryIndex), isFalse,
              reason: 'a pattern that never compiled was also called never fired');
        }
      }
    }
    expect(found, isTrue, reason: 'one of the samples exists to show this case');
  });
}
