import 'package:flutter/material.dart';

import '../data/api_client.dart';
import '../domain/models.dart';
import '../theme.dart';
import '../widgets/error_panel.dart';
import '../widgets/provenance_chip.dart';

/// Screen two: the pattern library, and which of it is still as shipped.
///
/// Every row says where its definition came from and whether anybody here has
/// changed it. That is the reference-seed merge rule made visible: a row still
/// marked as shipped will be brought up to date by the next version, and a row
/// somebody edited never will be.
///
/// The engine's recorded divergences are on this screen too, because they are
/// facts about these rows: three of the shipped patterns cannot be built by the
/// engine this product matches with, and a library screen that did not say so
/// would be hiding the one thing about the corpus a reader most needs.
class LibraryScreen extends StatefulWidget {
  const LibraryScreen({required this.client, this.onChanged, super.key});

  final ApiClient client;
  final VoidCallback? onChanged;

  @override
  State<LibraryScreen> createState() => _LibraryScreenState();
}

class _LibraryScreenState extends State<LibraryScreen> {
  final TextEditingController _search = TextEditingController();

  String _library = defaultLibrary;
  List<LibrarySummary> _libraries = <LibrarySummary>[];
  EngineInfo? _engine;
  PatternPage? _page;
  String? _error;
  bool _loading = true;
  int _offset = 0;

  static const int _pageSize = 25;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final engine = _engine ?? await widget.client.engine();
      final libraries =
          _libraries.isEmpty ? await widget.client.libraries() : _libraries;
      final library =
          libraries.any((l) => l.name == _library) || libraries.isEmpty
              ? _library
              : libraries.first.name;
      final page = await widget.client.patterns(
        library: library,
        search: _search.text,
        includeRetired: true,
        limit: _pageSize,
        offset: _offset,
      );
      if (!mounted) {
        return;
      }
      setState(() {
        _engine = engine;
        _libraries = libraries;
        _library = library;
        _page = page;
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

  List<EngineDivergence> _divergencesFor(String name) {
    final engine = _engine;
    if (engine == null) {
      return <EngineDivergence>[];
    }
    return engine.divergences
        .where((d) => d.library == _library && d.name == name)
        .toList();
  }

  Future<void> _edit(GrokPattern pattern) async {
    final definition = TextEditingController(text: pattern.definition);
    final citation = TextEditingController(text: pattern.citation);
    final saved = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('${pattern.library} · ${pattern.name}'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              TextField(
                controller: definition,
                minLines: 3,
                maxLines: 8,
                style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                decoration: const InputDecoration(labelText: 'Definition'),
              ),
              const SizedBox(height: 8),
              TextField(
                controller: citation,
                decoration: const InputDecoration(
                  labelText: 'Where it came from',
                  helperText: 'Say where this expression is from, so the next '
                      'reader can go and look.',
                ),
              ),
            ],
          ),
        ),
        actions: <Widget>[
          TextButton(
              onPressed: () => Navigator.of(context).pop(false),
              child: const Text('Leave it')),
          FilledButton(
              onPressed: () => Navigator.of(context).pop(true),
              child: const Text('Save')),
        ],
      ),
    );
    if (saved != true) {
      return;
    }
    try {
      await widget.client.updatePattern(
          pattern.library, pattern.name, definition.text, citation.text);
      widget.onChanged?.call();
      await _load();
    } on ApiException catch (e) {
      if (!mounted) {
        return;
      }
      setState(() => _error = e.toString());
    }
  }

  Future<void> _setActive(GrokPattern pattern, {required bool active}) async {
    try {
      await widget.client
          .setPatternActive(pattern.library, pattern.name, active: active);
      widget.onChanged?.call();
      await _load();
    } on ApiException catch (e) {
      if (!mounted) {
        return;
      }
      setState(() => _error = e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading && _page == null) {
      return const Center(child: CircularProgressIndicator());
    }
    final error = _error;
    if (error != null && _page == null) {
      return ErrorPanel(message: error, onRetry: _load);
    }
    final palette = AppTheme.of(context);
    final page = _page;
    final engine = _engine;

    return ListView(
      padding: const EdgeInsets.all(16),
      children: <Widget>[
        Text('The pattern library',
            style: Theme.of(context).textTheme.titleLarge),
        const SizedBox(height: 4),
        Text(
          'Every row is one line of a pattern file, copied as it stands. Edit '
          'one and it becomes yours: no later version of this app will write '
          'over it.',
          style: TextStyle(color: palette.mutedText),
        ),
        const SizedBox(height: 8),
        Row(
          children: <Widget>[
            if (_libraries.isNotEmpty)
              DropdownButton<String>(
                value: _library,
                items: _libraries
                    .map((l) => DropdownMenuItem<String>(
                          value: l.name,
                          child: Text(l.name),
                        ))
                    .toList(),
                onChanged: (value) {
                  if (value == null) {
                    return;
                  }
                  setState(() {
                    _library = value;
                    _offset = 0;
                  });
                  _load();
                },
              ),
            const SizedBox(width: 12),
            Expanded(
              child: TextField(
                controller: _search,
                decoration: const InputDecoration(labelText: 'Find a name'),
                onSubmitted: (_) {
                  setState(() => _offset = 0);
                  _load();
                },
              ),
            ),
          ],
        ),
        for (final summary in _libraries)
          if (summary.name == _library)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(
                '${summary.total} patterns · ${summary.active} in use · '
                '${summary.editedByYou} edited here',
                style: TextStyle(color: palette.mutedText),
              ),
            ),
        if (engine != null && engine.divergences.isNotEmpty)
          _DivergencePanel(engine: engine),
        if (error != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(error, style: TextStyle(color: palette.errorText)),
          ),
        const Divider(height: 24),
        if (page != null) ...<Widget>[
          Text(
            'Showing ${page.patterns.length} of ${page.total}',
            style: TextStyle(color: palette.mutedText),
          ),
          for (final pattern in page.patterns)
            _PatternCard(
              pattern: pattern,
              divergences: _divergencesFor(pattern.name),
              onEdit: () => _edit(pattern),
              onRetire: () => _setActive(pattern, active: !pattern.active),
            ),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: <Widget>[
              TextButton(
                onPressed: _offset == 0
                    ? null
                    : () {
                        setState(() =>
                            _offset = (_offset - _pageSize).clamp(0, 1 << 30));
                        _load();
                      },
                child: const Text('Back'),
              ),
              TextButton(
                onPressed: _offset + _pageSize >= page.total
                    ? null
                    : () {
                        setState(() => _offset = _offset + _pageSize);
                        _load();
                      },
                child: const Text('More'),
              ),
            ],
          ),
        ],
      ],
    );
  }
}

class _DivergencePanel extends StatelessWidget {
  const _DivergencePanel({required this.engine});

  final EngineInfo engine;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(top: 12),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        border: Border.all(color: palette.border),
        borderRadius: BorderRadius.circular(6),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text('Shipped patterns this engine cannot build',
              style: TextStyle(
                  color: palette.notMeasuredText,
                  fontWeight: FontWeight.w700)),
          const SizedBox(height: 4),
          Text(
            'Matching here is done by ${engine.name}. Logstash matches with '
            '${engine.targetEngine}. The patterns below are in the library and '
            'this engine refuses them; that is a fact about this engine, not '
            'about the patterns.',
            style: TextStyle(color: palette.mutedText, fontSize: 12),
          ),
          for (final d in engine.divergences)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text('%{${d.name}} (${d.library}) — ${d.reason}',
                  style: const TextStyle(fontSize: 12)),
            ),
        ],
      ),
    );
  }
}

class _PatternCard extends StatelessWidget {
  const _PatternCard({
    required this.pattern,
    required this.divergences,
    required this.onEdit,
    required this.onRetire,
  });

  final GrokPattern pattern;
  final List<EngineDivergence> divergences;
  final VoidCallback onEdit;
  final VoidCallback onRetire;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text('%{${pattern.name}}',
                      style: figureStyle.copyWith(fontSize: 15)),
                ),
                ProvenanceChip(source: pattern.source),
              ],
            ),
            const SizedBox(height: 6),
            SelectableText(
              pattern.definition,
              style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
            ),
            const SizedBox(height: 6),
            Text(
              pattern.source.isDefault
                  ? '${ProvenanceChip.defaultExplanation} ${pattern.citation}'
                  : '${ProvenanceChip.ownExplanation} ${pattern.citation}',
              style: TextStyle(color: palette.mutedText, fontSize: 12),
            ),
            if (!pattern.active)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  'Retired here. An expression that names it is told so rather '
                  'than told the name does not exist.',
                  style: TextStyle(
                      color: palette.notMeasuredText, fontSize: 12),
                ),
              ),
            for (final d in divergences)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  'This engine cannot build it: ${d.reason}',
                  style:
                      TextStyle(color: palette.notMeasuredText, fontSize: 12),
                ),
              ),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: <Widget>[
                TextButton(
                  onPressed: onRetire,
                  child: Text(pattern.active ? 'Retire' : 'Put back'),
                ),
                TextButton(onPressed: onEdit, child: const Text('Edit')),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
