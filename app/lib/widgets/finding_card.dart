import 'package:flutter/material.dart';

import '../domain/models.dart';
import '../theme.dart';

/// One finding, with the three things a finding here always carries: where in
/// the reader's own input it is about, what it means, and what it does NOT
/// settle.
///
/// The last of those is not decoration. A coverage report invites conclusions
/// it cannot support -- "this pattern is dead weight", "this pipeline parses 82%
/// of our traffic" -- and the only defence is to print the limit next to the
/// claim every single time.
class FindingCard extends StatelessWidget {
  const FindingCard({required this.finding, super.key});

  final Finding finding;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Wrap(
              spacing: 8,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: <Widget>[
                _TierBadge(tier: finding.tier),
                Text(
                  finding.where,
                  style: figureStyle.copyWith(color: palette.mutedText),
                ),
                Text(
                  finding.code,
                  style: TextStyle(
                    color: palette.mutedText,
                    fontFeatures: const <FontFeature>[
                      FontFeature.tabularFigures()
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 6),
            Text(finding.detail,
                style: const TextStyle(fontWeight: FontWeight.w600)),
            if (finding.excerpt.isNotEmpty) ...<Widget>[
              const SizedBox(height: 6),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: palette.background,
                  border: Border.all(color: palette.border),
                  borderRadius: BorderRadius.circular(6),
                ),
                child: SelectableText(
                  finding.excerpt,
                  style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                ),
              ),
            ],
            if (finding.title.isNotEmpty) ...<Widget>[
              const SizedBox(height: 8),
              Text('What it means: ${finding.title}',
                  style: TextStyle(color: palette.mutedText)),
            ],
            if (finding.leavesOpen.isNotEmpty) ...<Widget>[
              const SizedBox(height: 6),
              Text(
                'What it does not settle: ${finding.leavesOpen}',
                style: TextStyle(color: palette.notMeasuredText),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _TierBadge extends StatelessWidget {
  const _TierBadge({required this.tier});

  final Tier tier;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
      decoration: BoxDecoration(
        color: palette.defaultChipBackground,
        border: Border.all(color: palette.defaultChipText),
        borderRadius: BorderRadius.circular(4),
      ),
      child: Text(
        tier.short,
        style: TextStyle(
          color: palette.defaultChipText,
          fontSize: 12,
          fontWeight: FontWeight.w700,
        ),
      ),
    );
  }
}

/// The sentence every report carries about which engine produced it.
///
/// It is a widget rather than a line of copy on one screen because it has to
/// appear wherever a count does: a coverage figure without the engine beside it
/// is a claim about a pipeline this app cannot see.
class EngineNotice extends StatelessWidget {
  const EngineNotice({required this.note, super.key});

  final String note;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.symmetric(vertical: 8),
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        border: Border.all(color: palette.border),
        borderRadius: BorderRadius.circular(6),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Icon(Icons.memory_outlined, size: 18, color: palette.mutedText),
          const SizedBox(width: 8),
          Expanded(
            child: Text(note, style: TextStyle(color: palette.mutedText)),
          ),
        ],
      ),
    );
  }
}

/// A figure with the two things it was worked out from named beside it.
///
/// Two figures that look comparable must share a basis, or each must label its
/// own. Coverage is the figure a reader is most likely to carry away from here,
/// so it never appears without its numerator and denominator.
class RatioTile extends StatelessWidget {
  const RatioTile({
    required this.label,
    required this.value,
    required this.numerator,
    required this.denominator,
    this.caveat = '',
    super.key,
  });

  final String label;
  final String value;
  final String numerator;
  final String denominator;
  final String caveat;

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text(label, style: TextStyle(color: palette.mutedText)),
        Text(value, style: figureStyle.copyWith(fontSize: 28)),
        Text('$numerator ÷ $denominator',
            style: TextStyle(color: palette.mutedText, fontSize: 12)),
        if (caveat.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(caveat,
                style: TextStyle(color: palette.notMeasuredText, fontSize: 12)),
          ),
      ],
    );
  }
}
