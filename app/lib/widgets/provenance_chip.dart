import 'package:flutter/material.dart';

import '../domain/models.dart';
import '../theme.dart';

/// Says, on screen, whether a row is still the one this app shipped with or one
/// somebody here changed.
///
/// This is the reference-seed provenance rule surfacing in the interface. A
/// shipped pattern is a definition copied from a file with a name on it; an
/// edited one is somebody's own judgement. Showing the two side by side with no
/// way to tell them apart would let either be read as the other.
class ProvenanceChip extends StatelessWidget {
  const ProvenanceChip({required this.source, super.key});

  final Source source;

  /// The words on the chip. They are also what the tests look for, so the
  /// wording cannot drift without a test noticing.
  static const String defaultLabel = 'As shipped';
  static const String ownLabel = 'Edited here';

  /// The sentence under a shipped row, spelled out rather than implied.
  static const String defaultExplanation =
      'Copied from the file named beside it, and editable.';

  /// And the sentence under an edited one.
  static const String ownExplanation =
      'Changed on this machine. No later version of this app will overwrite it.';

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    final isDefault = source.isDefault;
    final background = isDefault
        ? palette.defaultChipBackground
        : palette.ownChipBackground;
    final foreground =
        isDefault ? palette.defaultChipText : palette.ownChipText;

    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
      decoration: BoxDecoration(
        color: background,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: foreground),
      ),
      child: Text(
        isDefault ? defaultLabel : ownLabel,
        style: TextStyle(
          color: foreground,
          fontSize: 12,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

/// The banner that stays up while made-up rows are on screen.
///
/// It goes away when the sample runs do, and not before: a demonstration that
/// looks like somebody's own traffic is a false claim, whatever the copy
/// underneath says.
class SampleDataBanner extends StatelessWidget {
  const SampleDataBanner({super.key});

  /// What the banner says, and only what the app can actually do.
  ///
  /// It names where the rows came from and stops there. There is no delete in
  /// this app, so an instruction to clear them would be a false claim in
  /// shipped copy.
  static const String message =
      'SAMPLE DATA — every run whose reference begins with $sampleReferencePrefix '
      'is made up. They are here because this copy was started with --seed=demo, '
      'or because this is the browser demonstration.';

  @override
  Widget build(BuildContext context) {
    final palette = AppTheme.of(context);
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
      color: palette.sampleBannerBackground,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Icon(Icons.info_outline, size: 18, color: palette.sampleBannerText),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              message,
              style: TextStyle(
                color: palette.sampleBannerText,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
