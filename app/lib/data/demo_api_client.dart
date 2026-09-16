/// The client the browser demonstration runs against.
///
/// It answers out of the corpus compiled into the page -- the same rows
/// db/seed/reference.sql writes -- and out of the three saved runs
/// db/seed/demo.sql writes. Nothing here reaches a network, and nothing here is
/// stored: reload the page and it is back as it was.
///
/// One thing it refuses to do. Matching a pattern set against a log needs a
/// regular-expression engine with lookbehind, negative lookahead and atomic
/// groups, which is what the binary carries and a browser does not. A
/// demonstration that quietly matched with the browser's own engine would be
/// publishing one engine's answer under another engine's name, and the whole
/// point of this app is that those are different things. So
/// [canRunAgainstALog] is false here, and the screens say so where the binary
/// is not there.
library;

import '../domain/models.dart';
import 'api_client.dart';
import 'demo_seed.dart';
import 'reference_seed.dart';

class DemoApiClient implements ApiClient {
  DemoApiClient()
      : _patterns = List<GrokPattern>.of(referencePatterns),
        _rules = List<FindingRule>.of(referenceRules),
        _settings = List<RunSetting>.of(referenceSettings);

  final List<GrokPattern> _patterns;
  final List<FindingRule> _rules;
  final List<RunSetting> _settings;

  @override
  bool get canRunAgainstALog => false;

  @override
  String get cannotRunReason =>
      'This page has no matching engine behind it. The product matches with '
      '$_engineName, which a browser does not have, and matching with the '
      "browser's own engine would report a different engine's answer under this "
      "one's name. So this page reads and expands a pattern set, and the saved "
      'runs it shows were produced by the binary.';

  static const String _engineName = 'github.com/dlclark/regexp2 v1.12.0';

  @override
  Future<EngineInfo> engine() async => const EngineInfo(
        module: 'github.com/dlclark/regexp2',
        version: 'v1.12.0',
        name: _engineName,
        targetEngine: 'Joni (a Java port of Oniguruma)',
        note: 'Matched with github.com/dlclark/regexp2 v1.12.0, a backtracking '
            'engine in Go. Logstash matches with Joni (a Java port of Oniguruma). '
            'They are different engines and can disagree, so this report says what '
            'this engine did, not what your pipeline will do.',
        divergences: <EngineDivergence>[
          EngineDivergence(
            library: 'ecs-v1',
            name: 'RUUID',
            reason: r'the definition is \h{32}, and \h is an Oniguruma shorthand '
                'for a hexadecimal digit that this engine does not have',
          ),
          EngineDivergence(
            library: 'legacy',
            name: 'RUUID',
            reason: r'the definition is \h{32}, and \h is an Oniguruma shorthand '
                'for a hexadecimal digit that this engine does not have',
          ),
          EngineDivergence(
            library: 'legacy',
            name: 'SHOREWALL',
            reason: 'the definition writes .?* in five places, a quantifier '
                'applied to a quantifier, which this engine refuses and '
                'Oniguruma accepts',
          ),
        ],
      );

  @override
  Future<List<LibrarySummary>> libraries() async {
    final byName = <String, List<GrokPattern>>{};
    for (final p in _patterns) {
      byName.putIfAbsent(p.library, () => <GrokPattern>[]).add(p);
    }
    final out = byName.entries
        .map((e) => LibrarySummary(
              name: e.key,
              total: e.value.length,
              active: e.value.where((p) => p.active).length,
              editedByYou: e.value.where((p) => p.source == Source.user).length,
            ))
        .toList()
      ..sort((a, b) => a.name.compareTo(b.name));
    return out;
  }

  List<GrokPattern> _matching(String library, String search, bool includeRetired) {
    final out = _patterns.where((p) {
      if (library.isNotEmpty && p.library != library) {
        return false;
      }
      if (search.isNotEmpty &&
          !p.name.toLowerCase().contains(search.toLowerCase())) {
        return false;
      }
      if (!p.active && !includeRetired) {
        return false;
      }
      return true;
    }).toList()
      ..sort((a, b) {
        if (a.library != b.library) {
          return a.library.compareTo(b.library);
        }
        return a.name.compareTo(b.name);
      });
    return out;
  }

  @override
  Future<PatternPage> patterns({
    String library = defaultLibrary,
    String search = '',
    bool includeRetired = true,
    int limit = 50,
    int offset = 0,
  }) async {
    final all = _matching(library, search, includeRetired);
    final page = all.skip(offset).take(limit).toList();
    return PatternPage(
        patterns: page, total: all.length, limit: limit, offset: offset);
  }

  @override
  Future<List<GrokPattern>> wholeLibrary(String library) async =>
      _matching(library, '', true);

  @override
  Future<GrokPattern> updatePattern(
      String library, String name, String definition, String citation) async {
    final i = _patterns.indexWhere((p) => p.library == library && p.name == name);
    if (i < 0) {
      throw ApiException('there is no pattern by that name');
    }
    final updated = GrokPattern(
      library: library,
      name: name,
      definition: definition,
      citation: citation,
      active: _patterns[i].active,
      source: Source.user,
    );
    _patterns[i] = updated;
    return updated;
  }

  @override
  Future<GrokPattern> setPatternActive(String library, String name,
      {required bool active}) async {
    final i = _patterns.indexWhere((p) => p.library == library && p.name == name);
    if (i < 0) {
      throw ApiException('there is no pattern by that name');
    }
    final old = _patterns[i];
    final updated = GrokPattern(
      library: library,
      name: name,
      definition: old.definition,
      citation: old.citation,
      active: active,
      source: Source.user,
    );
    _patterns[i] = updated;
    return updated;
  }

  @override
  Future<List<FindingRule>> rules({bool includeRetired = true}) async =>
      _rules.where((r) => includeRetired || r.active).toList();

  @override
  Future<List<RunSetting>> settings() async => List<RunSetting>.of(_settings);

  @override
  Future<List<Run>> runs() async {
    final out = <Run>[];
    for (var i = 0; i < demoRuns.length; i++) {
      out.add(_toRun(demoRuns[i], i + 1, withFindings: false));
    }
    return out;
  }

  @override
  Future<Run> run(int id) async {
    if (id < 1 || id > demoRuns.length) {
      throw ApiException('there is no saved run with that number');
    }
    return _toRun(demoRuns[id - 1], id, withFindings: true);
  }

  @override
  Future<Report> evaluate({
    required String patternSetText,
    required String patternSetName,
    required String logText,
    required String logName,
    required String library,
  }) async {
    throw ApiException(cannotRunReason);
  }

  Run _toRun(DemoRun d, int id, {required bool withFindings}) {
    final byCode = <String, FindingRule>{for (final r in _rules) r.code: r};
    final findings = <Finding>[];
    if (withFindings) {
      for (final f in d.findings) {
        final rule = byCode[f.code];
        findings.add(Finding(
          code: f.code,
          // The wording and the tier come from the corpus row the code names,
          // exactly as db/seed/demo.sql takes them from finding_rule, so the
          // samples and the corpus cannot disagree about what a code means.
          tier: rule?.tier ?? const Tier(0),
          title: rule?.title ?? '',
          leavesOpen: rule?.leavesOpen ?? '',
          locationKind: f.locationKind,
          locationName: f.locationName,
          locationLine: f.locationLine,
          entryIndex: f.entryIndex,
          detail: f.detail,
          excerpt: f.excerpt,
        ));
      }
    }
    return Run(
      id: id,
      reference: d.reference,
      title: d.title,
      patternSetName: d.patternSetName,
      logName: d.logName,
      runDate: d.runDate,
      library: d.library,
      engine: d.engine,
      patternSetText: d.patternSetText,
      logText: d.logText,
      modelled: d.modelled,
      lineCount: d.lineCount,
      examined: d.examined,
      matched: d.matched,
      unmatched: d.unmatched,
      abandoned: d.abandoned,
      notExamined: d.notExamined,
      entryCount: d.entryCount,
      compiled: d.compiled,
      fired: d.fired,
      coverageKnown: d.coverageKnown,
      coverageBp: d.coverageBp,
      findingCount: d.findings.length,
      source: Source.user,
      findings: findings,
    );
  }
}
