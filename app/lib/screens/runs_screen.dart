import 'package:flutter/material.dart';

import '../data/api_client.dart';
import '../domain/models.dart';
import '../theme.dart';
import '../widgets/error_panel.dart';
import '../widgets/finding_card.dart';
import '../widgets/provenance_chip.dart';

/// Screen three: the runs that have been kept.
///
/// A saved run holds both texts it was made from, so every figure on it can be
/// re-derived rather than taken on trust, and it records which engine produced
/// it. It keeps the wording it was made under too: re-wording a rule changes
/// what the next report says, never what an old one said.
class RunsScreen extends StatefulWidget {
  const RunsScreen({required this.client, required this.runsRevision, super.key});

  final ApiClient client;

  /// Bumped when a run is saved, so this list reloads.
  final int runsRevision;

  @override
  State<RunsScreen> createState() => _RunsScreenState();
}

class _RunsScreenState extends State<RunsScreen> {
  List<Run> _runs = <Run>[];
  Run? _open;
  String? _error;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void didUpdateWidget(RunsScreen old) {
    super.didUpdateWidget(old);
    if (old.runsRevision != widget.runsRevision) {
      _load();
    }
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final runs = await widget.client.runs();
      if (!mounted) {
        return;
      }
      setState(() {
        _runs = runs;
        _loading = false;
      });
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

  Future<void> _openRun(Run summary) async {
    try {
      final full = await widget.client.run(summary.id);
      if (!mounted) {
        return;
      }
      setState(() => _open = full);
    } on ApiException catch (e) {
      if (!mounted) {
        return;
      }
      setState(() => _error = e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    final error = _error;
    if (error != null && _runs.isEmpty) {
      return ErrorPanel(message: error, onRetry: _load);
    }
    final palette = AppTheme.of(context);
    final open = _open;
    final anySample = _runs.any((r) => r.isSample);

    if (open != null) {
      return ListView(
        padding: const EdgeInsets.all(16),
        children: <Widget>[
          if (open.isSample) const SampleDataBanner(),
          TextButton.icon(
            onPressed: () => setState(() => _open = null),
            icon: const Icon(Icons.arrow_back),
            label: const Text('All runs'),
          ),
          Text(open.title, style: Theme.of(context).textTheme.titleLarge),
          Text('${open.reference} · ${open.runDate} · ${open.library}',
              style: TextStyle(color: palette.mutedText)),
          EngineNotice(
            note: 'This run was produced by ${open.engine}. Logstash matches '
                'with a different engine, so this says what that engine did, '
                'not what a pipeline will do.',
          ),
          if (!open.modelled)
            Text(
              'No coverage figure: the configuration this run was made from is '
              'not an ordered, first-match-wins pattern set.',
              style: TextStyle(
                  color: palette.notMeasuredText, fontWeight: FontWeight.w600),
            )
          else if (!open.coverageKnown)
            Text(
              'No coverage figure: there was nothing to divide by.',
              style: TextStyle(
                  color: palette.notMeasuredText, fontWeight: FontWeight.w600),
            )
          else
            RatioTile(
              label: 'Coverage',
              value: open.coverage,
              numerator: '${open.matched} lines a pattern matched',
              denominator: '${open.examined - open.abandoned} '
                  'lines the run answered',
              caveat: open.abandoned > 0
                  ? '${open.abandoned} of the ${open.examined} lines examined ran '
                      'past the match budget and are not in this figure: a stopped '
                      'attempt says nothing about whether the line would have '
                      'matched.'
                  : '',
            ),
          const SizedBox(height: 12),
          _RunCounts(run: open),
          const SizedBox(height: 12),
          Text('The pattern set', style: Theme.of(context).textTheme.titleMedium),
          _Mono(text: open.patternSetText),
          const SizedBox(height: 12),
          Text('The log', style: Theme.of(context).textTheme.titleMedium),
          _Mono(text: open.logText),
          const SizedBox(height: 12),
          Text('Findings', style: Theme.of(context).textTheme.titleMedium),
          for (final f in open.findings) FindingCard(finding: f),
          if (open.findings.isEmpty)
            Text('Nothing came back for this run.',
                style: TextStyle(color: palette.mutedText)),
        ],
      );
    }

    return ListView(
      padding: const EdgeInsets.all(16),
      children: <Widget>[
        if (anySample) const SampleDataBanner(),
        Text('Saved runs', style: Theme.of(context).textTheme.titleLarge),
        const SizedBox(height: 4),
        Text(
          'Each one keeps both texts it was made from, so every figure on it can '
          'be worked out again rather than taken on trust.',
          style: TextStyle(color: palette.mutedText),
        ),
        if (error != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(error, style: TextStyle(color: palette.errorText)),
          ),
        const SizedBox(height: 8),
        if (_runs.isEmpty)
          Text('Nothing has been saved yet.',
              style: TextStyle(color: palette.mutedText)),
        for (final r in _runs)
          Card(
            child: ListTile(
              title: Text(r.title),
              subtitle: Text(
                '${r.reference} · ${r.runDate} · '
                '${r.modelled ? "coverage ${r.coverage}" : "no coverage figure"} · '
                '${r.findingCount} finding(s)',
              ),
              trailing: r.isSample
                  ? Text('SAMPLE',
                      style: TextStyle(
                          color: palette.sampleBannerText,
                          fontWeight: FontWeight.w700,
                          fontSize: 12))
                  : const Icon(Icons.chevron_right),
              onTap: () => _openRun(r),
            ),
          ),
      ],
    );
  }
}

class _RunCounts extends StatelessWidget {
  const _RunCounts({required this.run});

  final Run run;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    final rows = <List<String>>[
      <String>['lines in the log', '${run.lineCount}'],
      <String>['examined', '${run.examined}'],
      <String>['matched', '${run.matched}'],
      <String>['unmatched', '${run.unmatched}'],
      <String>['abandoned on budget', '${run.abandoned}'],
      <String>['never examined', '${run.notExamined}'],
      <String>['patterns in the set', '${run.entryCount}'],
      <String>['patterns that compiled', '${run.compiled}'],
      <String>['patterns that fired', '${run.fired}'],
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

class _Mono extends StatelessWidget {
  const _Mono({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(top: 4),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: palette.background,
        border: Border.all(color: palette.border),
        borderRadius: BorderRadius.circular(6),
      ),
      child: SelectableText(
        text,
        style: const TextStyle(fontFamily: 'monospace', fontSize: 11),
      ),
    );
  }
}
