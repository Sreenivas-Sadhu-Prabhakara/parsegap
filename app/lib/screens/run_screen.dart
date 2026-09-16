import 'package:flutter/material.dart';

import '../data/api_client.dart';
import '../domain/expand.dart';
import '../domain/inspect.dart';
import '../domain/models.dart';
import '../domain/patternset.dart';
import '../theme.dart';
import '../widgets/error_panel.dart';
import '../widgets/finding_card.dart';

/// Screen one: put a pattern set in, and find out what it is.
///
/// Two things happen here and they are deliberately separate, because one of
/// them needs a regular-expression engine and one does not:
///
///   * READ AND EXPAND. Reading the set, resolving every %{NAME} against the
///     library, and saying which names are unknown, which are retired, which
///     expression declares a field twice, and whether the configuration is the
///     ordered, first-match-wins list this app evaluates at all. All of that is
///     string work, so it happens here, in both builds.
///   * RUN IT AGAINST A LOG. Matching, counting, clustering the lines that fell
///     through. That needs the engine the binary carries, so the browser
///     demonstration says so instead of guessing.
class RunScreen extends StatefulWidget {
  const RunScreen({required this.client, super.key});

  final ApiClient client;

  @override
  State<RunScreen> createState() => _RunScreenState();
}

class _RunScreenState extends State<RunScreen> {
  final TextEditingController _patternSet = TextEditingController(text: _startingSet);
  final TextEditingController _log = TextEditingController(text: _startingLog);

  String _library = defaultLibrary;
  List<LibrarySummary> _libraries = <LibrarySummary>[];
  EngineInfo? _engine;
  List<FindingRule> _rules = <FindingRule>[];
  PatternLibrary? _patterns;

  Inspection? _inspection;
  Report? _report;
  String? _error;
  bool _loading = true;
  bool _busy = false;

  static const String _startingSet = 'filter {\n'
      '  grok {\n'
      '    match => { "message" => [\n'
      '      "%{IPORHOST:[source][address]} - %{NOTSPACE:[user][name]} \\[%{HTTPDATE:timestamp}\\] \\"%{WORD:[http][request][method]} %{NOTSPACE:[url][original]} HTTP/%{NUMBER:[http][version]}\\" %{NUMBER:[http][response][status_code]:int} %{NUMBER:[http][response][body][bytes]:int}",\n'
      '      "%{TIMESTAMP_ISO8601:timestamp} \\[%{LOGLEVEL:[log][level]}\\] %{GREEDYDATA:[error][message]}"\n'
      '    ] }\n'
      '  }\n'
      '}\n';

  static const String _startingLog =
      '10.0.0.7 - - [16/Sep/2026:10:00:01 +0000] "GET /index.html HTTP/1.1" 200 4096\n'
      '2026-09-16T10:00:05Z [error] upstream timed out\n'
      'health-check ok\n';

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _patternSet.dispose();
    _log.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final engine = await widget.client.engine();
      final libraries = await widget.client.libraries();
      final rules = await widget.client.rules(includeRetired: true);
      final library = libraries.any((l) => l.name == _library)
          ? _library
          : (libraries.isEmpty ? _library : libraries.first.name);
      final patterns = await widget.client.wholeLibrary(library);
      if (!mounted) {
        return;
      }
      setState(() {
        _engine = engine;
        _libraries = libraries;
        _rules = rules;
        _library = library;
        _patterns = PatternLibrary(library, patterns);
        _loading = false;
      });
      _inspect();
    } on ApiException catch (e) {
      if (!mounted) {
        return;
      }
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  void _inspect() {
    final patterns = _patterns;
    final engine = _engine;
    if (patterns == null || engine == null) {
      return;
    }
    setState(() {
      _report = null;
      _inspection = inspectPatternSet(
        text: _patternSet.text,
        name: 'your pattern set',
        library: patterns,
        corpus: _rules,
        divergences: engine.divergences,
      );
    });
  }

  Future<void> _run() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final report = await widget.client.evaluate(
        patternSetText: _patternSet.text,
        patternSetName: 'your pattern set',
        logText: _log.text,
        logName: 'your log',
        library: _library,
      );
      if (!mounted) {
        return;
      }
      setState(() {
        _report = report;
        _busy = false;
      });
    } on ApiException catch (e) {
      if (!mounted) {
        return;
      }
      setState(() {
        _error = e.toString();
        _busy = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    final error = _error;
    if (error != null && _inspection == null) {
      return ErrorPanel(message: error, onRetry: _load);
    }
    final palette = AppTheme.of(context);
    final engine = _engine;

    return ListView(
      padding: const EdgeInsets.all(16),
      children: <Widget>[
        Text('Your pattern set', style: Theme.of(context).textTheme.titleLarge),
        const SizedBox(height: 4),
        Text(
          'A Logstash grok filter block, or one expression per line. It is read '
          'as an ordered list, first match wins.',
          style: TextStyle(color: palette.mutedText),
        ),
        const SizedBox(height: 8),
        if (_libraries.isNotEmpty)
          Row(
            children: <Widget>[
              Text('Library ', style: TextStyle(color: palette.mutedText)),
              DropdownButton<String>(
                value: _library,
                items: _libraries
                    .map((l) => DropdownMenuItem<String>(
                          value: l.name,
                          child: Text('${l.name} · ${l.active} patterns'),
                        ))
                    .toList(),
                onChanged: (value) {
                  if (value == null) {
                    return;
                  }
                  setState(() => _library = value);
                  _load();
                },
              ),
            ],
          ),
        TextField(
          controller: _patternSet,
          minLines: 6,
          maxLines: 14,
          style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
          decoration: const InputDecoration(labelText: 'Pattern set'),
          onChanged: (_) => _inspect(),
        ),
        const SizedBox(height: 12),
        if (widget.client.canRunAgainstALog) ...<Widget>[
          TextField(
            controller: _log,
            minLines: 4,
            maxLines: 12,
            style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
            decoration: const InputDecoration(labelText: 'Log lines'),
          ),
          const SizedBox(height: 8),
          FilledButton.icon(
            onPressed: _busy ? null : _run,
            icon: const Icon(Icons.play_arrow),
            label: const Text('Run it against this log'),
          ),
        ] else
          _CannotRunNotice(reason: widget.client.cannotRunReason),
        if (error != null) ...<Widget>[
          const SizedBox(height: 8),
          Text(error, style: TextStyle(color: palette.errorText)),
        ],
        if (engine != null) EngineNotice(note: engine.note),
        const Divider(height: 24),
        if (_report != null)
          _ReportView(report: _report!)
        else if (_inspection != null)
          _InspectionView(inspection: _inspection!, libraryName: _library),
      ],
    );
  }
}

class _CannotRunNotice extends StatelessWidget {
  const _CannotRunNotice({required this.reason});

  final String reason;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        border: Border.all(color: palette.border),
        borderRadius: BorderRadius.circular(6),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text('No log can be run here',
              style: TextStyle(
                  color: palette.notMeasuredText,
                  fontWeight: FontWeight.w700)),
          const SizedBox(height: 4),
          Text(reason, style: TextStyle(color: palette.mutedText)),
        ],
      ),
    );
  }
}

/// What can be said about a pattern set without matching a line.
class _InspectionView extends StatelessWidget {
  const _InspectionView({required this.inspection, required this.libraryName});

  final Inspection inspection;
  final String libraryName;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text('What this set is', style: Theme.of(context).textTheme.titleLarge),
        const SizedBox(height: 6),
        Text(
          inspection.form == SetForm.logstash
              ? 'Read as a Logstash configuration fragment.'
              : 'Read as a plain list, one expression per line.',
          style: TextStyle(color: palette.mutedText),
        ),
        Text(
          '${inspection.entries.length} expression(s), reaching '
          '${inspection.patternsUsed} name(s) in the $libraryName library.',
          style: TextStyle(color: palette.mutedText),
        ),
        if (!inspection.modelled)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              'This configuration is not an ordered, first-match-wins pattern '
              'set, so no coverage figure will be shown for it. A percentage of '
              'it would not describe your pipeline.',
              style: TextStyle(
                  color: palette.notMeasuredText, fontWeight: FontWeight.w600),
            ),
          ),
        const SizedBox(height: 12),
        for (final entry in inspection.entries)
          _EntryCard(entry: entry, libraryName: libraryName),
        if (inspection.findings.isNotEmpty) ...<Widget>[
          const SizedBox(height: 12),
          Text('What came back',
              style: Theme.of(context).textTheme.titleLarge),
          for (final f in inspection.findings) FindingCard(finding: f),
        ],
      ],
    );
  }
}

class _EntryCard extends StatelessWidget {
  const _EntryCard({required this.entry, required this.libraryName});

  final InspectedEntry entry;
  final String libraryName;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    final fields = entry.expansion.fields;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text('Pattern ${entry.index} · line ${entry.line}',
                style: figureStyle.copyWith(color: palette.mutedText)),
            const SizedBox(height: 4),
            SelectableText(entry.expression,
                style: const TextStyle(fontFamily: 'monospace', fontSize: 12)),
            const SizedBox(height: 8),
            Text('Declares ${fields.length} field(s)',
                style: TextStyle(color: palette.mutedText)),
            if (fields.isNotEmpty)
              Wrap(
                spacing: 6,
                runSpacing: 4,
                children: fields
                    .map((f) => Chip(
                          label: Text(
                            f.converter.isEmpty
                                ? f.name
                                : '${f.name} : ${f.converter}',
                            style: const TextStyle(fontSize: 12),
                          ),
                          visualDensity: VisualDensity.compact,
                        ))
                    .toList(),
              ),
            if (entry.resolved) ...<Widget>[
              const SizedBox(height: 8),
              ExpansionTile(
                title: Text('What it expands to',
                    style: TextStyle(color: palette.mutedText, fontSize: 13)),
                tilePadding: EdgeInsets.zero,
                childrenPadding: EdgeInsets.zero,
                children: <Widget>[
                  SelectableText(
                    entry.expansion.source,
                    style:
                        const TextStyle(fontFamily: 'monospace', fontSize: 11),
                  ),
                ],
              ),
            ] else
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  'This expression cannot be built: '
                  '${_unresolvedReason(entry, libraryName)}',
                  style: TextStyle(
                      color: palette.notMeasuredText,
                      fontWeight: FontWeight.w600),
                ),
              ),
          ],
        ),
      ),
    );
  }

  static String _unresolvedReason(InspectedEntry e, String libraryName) {
    final parts = <String>[];
    if (e.expansion.unknownNames.isNotEmpty) {
      parts.add('%{${e.expansion.unknownNames.join('}, %{')}} '
          'is not in the $libraryName library');
    }
    if (e.expansion.retiredNames.isNotEmpty) {
      parts.add('%{${e.expansion.retiredNames.join('}, %{')}} has been retired here');
    }
    if (e.expansion.recursiveNames.isNotEmpty) {
      parts.add('%{${e.expansion.recursiveNames.join('}, %{')}} expands into itself');
    }
    return parts.join('; ');
  }
}

/// A report the binary produced.
class _ReportView extends StatelessWidget {
  const _ReportView({required this.report});

  final Report report;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text('What came back', style: Theme.of(context).textTheme.titleLarge),
        const SizedBox(height: 8),
        if (!report.ok)
          Text(
            'No coverage figure: ${report.neutralReason}',
            style: TextStyle(
                color: palette.notMeasuredText, fontWeight: FontWeight.w600),
          )
        else if (!report.modelled)
          Text(
            'No coverage figure: this configuration is not an ordered, '
            'first-match-wins pattern set, so a percentage of it would not '
            'describe your pipeline.',
            style: TextStyle(
                color: palette.notMeasuredText, fontWeight: FontWeight.w600),
          )
        else if (!report.coverageKnown)
          Text(
            'No coverage figure: ${report.coverageUnknownReason}.',
            style: TextStyle(
                color: palette.notMeasuredText, fontWeight: FontWeight.w600),
          )
        else
          RatioTile(
            label: 'Coverage',
            value: report.coverage,
            numerator: '${report.matched} ${report.coverageNumerator}',
            denominator: '${report.examined - report.abandoned} '
                '${report.coverageDenominator}',
            caveat: <String>[
              if (report.partialSet)
                '${report.entries.length - report.compiledEntryCount} of the '
                    '${report.entries.length} patterns did not compile, so this is '
                    'not the coverage the whole set would give.',
              // The abandoned lines are out of the division entirely. Saying so
              // beside the figure is the difference between a denominator a
              // reader can check and one they have to reverse-engineer.
              if (report.abandoned > 0)
                '${report.abandoned} of the ${report.examined} lines examined ran '
                    'past the match budget and are not in this figure: a stopped '
                    'attempt says nothing about whether the line would have matched.',
            ].join(' '),
          ),
        const SizedBox(height: 12),
        _CountsTable(report: report),
        if (report.clusters.isNotEmpty) ...<Widget>[
          const SizedBox(height: 16),
          Text('Lines that fell through',
              style: Theme.of(context).textTheme.titleMedium),
          Text(
            'Grouped by shape: every run of digits becomes #, every quoted run '
            'becomes "…". Two different messages that reduce alike are counted '
            'together.',
            style: TextStyle(color: palette.mutedText, fontSize: 12),
          ),
          for (final c in report.clusters)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(10),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text('${c.count} line(s)', style: figureStyle),
                    SelectableText(c.shape,
                        style: const TextStyle(
                            fontFamily: 'monospace', fontSize: 12)),
                    for (final e in c.exemplars)
                      Padding(
                        padding: const EdgeInsets.only(top: 4),
                        child: Text('line ${e.line}: ${e.text}',
                            style: TextStyle(
                                color: palette.mutedText, fontSize: 12)),
                      ),
                  ],
                ),
              ),
            ),
          if (report.clustersOmitted > 0)
            Text(
              'and ${report.clustersOmitted} more shape(s), covering '
              '${report.clusterLinesOmitted} line(s), not listed because the '
              'setting stops here',
              style: TextStyle(color: palette.mutedText, fontSize: 12),
            ),
        ],
        if (report.findings.isNotEmpty) ...<Widget>[
          const SizedBox(height: 16),
          Text('Findings', style: Theme.of(context).textTheme.titleMedium),
          for (final f in report.findings) FindingCard(finding: f),
        ],
      ],
    );
  }
}

class _CountsTable extends StatelessWidget {
  const _CountsTable({required this.report});

  final Report report;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    final rows = <List<String>>[
      <String>['matched', '${report.matched}'],
      <String>['unmatched', '${report.unmatched}'],
      <String>['abandoned on budget', '${report.abandoned}'],
      <String>['never examined', '${report.notExamined}'],
      <String>['patterns in the set', '${report.entries.length}'],
      <String>['patterns that compiled', '${report.compiledEntryCount}'],
      <String>['patterns that fired', '${report.firedEntryCount}'],
      <String>[
        'patterns that did not compile',
        '${report.entries.length - report.compiledEntryCount}'
      ],
    ];
    return Column(
      children: rows
          .map((r) => Padding(
                padding: const EdgeInsets.symmetric(vertical: 2),
                child: Row(
                  children: <Widget>[
                    Expanded(
                        child: Text(r[0],
                            style: TextStyle(color: palette.mutedText))),
                    Text(r[1], style: figureStyle),
                  ],
                ),
              ))
          .toList(),
    );
  }
}
