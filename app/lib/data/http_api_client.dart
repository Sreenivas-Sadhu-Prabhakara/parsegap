/// The client that talks to the Go service on localhost.
library;

import 'dart:convert';

import 'package:http/http.dart' as http;

import '../domain/models.dart';
import 'api_client.dart';

/// Talks to the API the binary serves.
///
/// The base URL is empty by default, so every request is relative to wherever
/// the page was served from. That is the same origin the binary is listening
/// on, so nothing here reaches any other host, and the app makes no
/// cross-origin request at all.
class HttpApiClient implements ApiClient {
  HttpApiClient({String baseUrl = '', http.Client? client, this.profileId = 1})
      : _baseUrl = baseUrl.endsWith('/')
            ? baseUrl.substring(0, baseUrl.length - 1)
            : baseUrl,
        _client = client ?? http.Client();

  final String _baseUrl;
  final http.Client _client;

  /// The profile every request is scoped to. One machine runs one, but it is
  /// always sent, because every query on the other side filters on it.
  final int profileId;

  Map<String, String> get _headers => <String, String>{
        'Content-Type': 'application/json; charset=utf-8',
        'Accept': 'application/json',
        'X-Profile-Id': '$profileId',
      };

  @override
  bool get canRunAgainstALog => true;

  @override
  String get cannotRunReason => '';

  Uri _uri(String path, [Map<String, String>? query]) => Uri.parse(
        '$_baseUrl$path',
      ).replace(queryParameters: query == null || query.isEmpty ? null : query);

  Future<Map<String, dynamic>> _send(
      String method, Uri uri, Map<String, dynamic>? body) async {
    final encoded = body == null ? null : jsonEncode(body);
    late http.Response response;
    switch (method) {
      case 'GET':
        response = await _client.get(uri, headers: _headers);
      case 'PUT':
        response = await _client.put(uri, headers: _headers, body: encoded);
      case 'POST':
        response = await _client.post(uri, headers: _headers, body: encoded);
      default:
        throw ApiException('this client does not send $method requests');
    }
    return _decode(response);
  }

  Map<String, dynamic> _decode(http.Response response) {
    Map<String, dynamic> decoded;
    try {
      decoded = jsonDecode(response.body) as Map<String, dynamic>;
    } on FormatException {
      throw ApiException('the service answered with something that is not JSON');
    }
    if (response.statusCode >= 200 && response.statusCode < 300) {
      return decoded;
    }
    final errors = <String, String>{};
    final raw = decoded['errors'];
    if (raw is Map) {
      raw.forEach((k, v) => errors['$k'] = '$v');
    }
    throw ApiException('the service refused the request', fieldErrors: errors);
  }

  @override
  Future<EngineInfo> engine() async {
    final body = await _send('GET', _uri('/api/engine'), null);
    return EngineInfo.fromJson(body['engine'] as Map<String, dynamic>);
  }

  @override
  Future<List<LibrarySummary>> libraries() async {
    final body = await _send('GET', _uri('/api/libraries'), null);
    return (body['libraries'] as List<dynamic>)
        .map((l) => LibrarySummary.fromJson(l as Map<String, dynamic>))
        .toList();
  }

  @override
  Future<PatternPage> patterns({
    String library = defaultLibrary,
    String search = '',
    bool includeRetired = true,
    int limit = 50,
    int offset = 0,
  }) async {
    final body = await _send(
        'GET',
        _uri('/api/patterns', <String, String>{
          'library': library,
          'search': search,
          'includeRetired': includeRetired.toString(),
          'limit': limit.toString(),
          'offset': offset.toString(),
        }),
        null);
    return PatternPage(
      patterns: (body['patterns'] as List<dynamic>)
          .map((p) => GrokPattern.fromJson(p as Map<String, dynamic>))
          .toList(),
      total: body['total'] as int,
      limit: body['limit'] as int,
      offset: body['offset'] as int,
    );
  }

  @override
  Future<List<GrokPattern>> wholeLibrary(String library) async {
    final out = <GrokPattern>[];
    while (true) {
      final page = await patterns(
          library: library, includeRetired: true, limit: 1000, offset: out.length);
      if (page.patterns.isEmpty) {
        return out;
      }
      out.addAll(page.patterns);
      if (out.length >= page.total) {
        return out;
      }
    }
  }

  @override
  Future<GrokPattern> updatePattern(
      String library, String name, String definition, String citation) async {
    final body = await _send('PUT', _uri('/api/patterns/$library/$name'),
        <String, dynamic>{'definition': definition, 'citation': citation});
    return GrokPattern.fromJson(body['pattern'] as Map<String, dynamic>);
  }

  @override
  Future<GrokPattern> setPatternActive(String library, String name,
      {required bool active}) async {
    final body = await _send('PUT', _uri('/api/patterns/$library/$name/active'),
        <String, dynamic>{'active': active});
    return GrokPattern.fromJson(body['pattern'] as Map<String, dynamic>);
  }

  @override
  Future<List<FindingRule>> rules({bool includeRetired = true}) async {
    final body = await _send('GET',
        _uri('/api/rules', <String, String>{'includeRetired': includeRetired.toString()}), null);
    return (body['rules'] as List<dynamic>)
        .map((r) => FindingRule.fromJson(r as Map<String, dynamic>))
        .toList();
  }

  @override
  Future<List<RunSetting>> settings() async {
    final body = await _send('GET', _uri('/api/settings'), null);
    return (body['settings'] as List<dynamic>)
        .map((s) => RunSetting.fromJson(s as Map<String, dynamic>))
        .toList();
  }

  @override
  Future<List<Run>> runs() async {
    final body = await _send('GET', _uri('/api/runs'), null);
    return (body['runs'] as List<dynamic>)
        .map((r) => Run.fromJson(r as Map<String, dynamic>))
        .toList();
  }

  @override
  Future<Run> run(int id) async {
    final body = await _send('GET', _uri('/api/runs/$id'), null);
    return Run.fromJson(body['run'] as Map<String, dynamic>);
  }

  @override
  Future<Report> evaluate({
    required String patternSetText,
    required String patternSetName,
    required String logText,
    required String logName,
    required String library,
  }) async {
    final body = await _send('POST', _uri('/api/reports'), <String, dynamic>{
      'patternSetText': patternSetText,
      'patternSetName': patternSetName,
      'logText': logText,
      'logName': logName,
      'library': library,
    });
    return Report.fromJson(body['report'] as Map<String, dynamic>);
  }
}
