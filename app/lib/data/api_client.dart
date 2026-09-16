/// Everything the screens need, behind one interface.
///
/// Two implementations sit behind it and the screens cannot tell which they
/// have: [HttpApiClient] talks to the Go service on localhost, and
/// [DemoApiClient] answers out of the corpus compiled into the page.
///
/// One thing they do differ about, and the screens ask about it rather than
/// guess: [canRunAgainstALog]. Matching a log needs a regular-expression engine
/// with lookbehind and atomic groups, which is what the binary carries and a
/// browser does not have. A demonstration that quietly matched with the
/// browser's own engine would be publishing one engine's answer under another
/// engine's name, which is the one thing this app exists not to do.
library;

import '../domain/models.dart';

abstract class ApiClient {
  /// Which regular-expression library does the matching, and which one it is
  /// not.
  Future<EngineInfo> engine();

  /// The libraries this install carries.
  Future<List<LibrarySummary>> libraries();

  /// A page of the pattern library.
  Future<PatternPage> patterns({
    String library,
    String search,
    bool includeRetired,
    int limit,
    int offset,
  });

  /// Every pattern of one library, for expanding a set against.
  Future<List<GrokPattern>> wholeLibrary(String library);

  Future<GrokPattern> updatePattern(
      String library, String name, String definition, String citation);

  Future<GrokPattern> setPatternActive(
      String library, String name, {required bool active});

  /// The corpus that decides what may be said.
  Future<List<FindingRule>> rules({bool includeRetired});

  /// The budgets and caps a run is carried out under.
  Future<List<RunSetting>> settings();

  /// Saved runs, newest first.
  Future<List<Run>> runs();

  /// One saved run, with its findings and both inputs.
  Future<Run> run(int id);

  /// Whether this build can match a pattern set against a log.
  bool get canRunAgainstALog;

  /// Why it cannot, in words a reader can act on. Empty when it can.
  String get cannotRunReason;

  /// Runs a pattern set against a log. Only called when [canRunAgainstALog].
  Future<Report> evaluate({
    required String patternSetText,
    required String patternSetName,
    required String logText,
    required String logName,
    required String library,
  });
}

/// The failure every screen renders the same way: something went wrong, and
/// what, in the app's own words rather than the driver's.
class ApiException implements Exception {
  ApiException(this.message, {this.fieldErrors = const <String, String>{}});

  final String message;
  final Map<String, String> fieldErrors;

  @override
  String toString() {
    if (fieldErrors.isEmpty) {
      return message;
    }
    final parts = fieldErrors.entries.map((e) => '${e.key}: ${e.value}').toList()
      ..sort();
    return '$message (${parts.join('; ')})';
  }
}
