import 'package:parsegap_app/theme.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

/// The contrast gate.
///
/// Nothing in this app writes a contrast ratio down. Each pairing the theme
/// actually renders is computed here, printed, and asserted against its WCAG
/// threshold, in light and in dark. A hand-authored ratio in a README is a
/// claim; this is the only place the app is allowed to make one.
void main() {
  for (final entry in <String, AppPalette>{
    'light': lightPalette,
    'dark': darkPalette,
  }.entries) {
    group('${entry.key} palette', () {
      for (final pairing in contrastPairings(entry.value)) {
        test('${pairing.name} clears ${pairing.minimumRatio}:1', () {
          final ratio = contrastRatio(pairing.foreground, pairing.background);
          // Printed so the gate shows its working rather than only its verdict.
          debugPrint('${entry.key} · ${pairing.name}: '
              '${ratio.toStringAsFixed(2)}:1 '
              '(needs ${pairing.minimumRatio}:1)');
          expect(ratio, greaterThanOrEqualTo(pairing.minimumRatio),
              reason: '${entry.key} ${pairing.name} is '
                  '${ratio.toStringAsFixed(2)}:1');
        });
      }
    });
  }

  test('the two palettes define the same roles', () {
    expect(contrastPairings(lightPalette).map((p) => p.name),
        contrastPairings(darkPalette).map((p) => p.name));
  });

  group('the ratio itself is computed correctly', () {
    test('black on white is the maximum', () {
      expect(
        contrastRatio(const Color(0xFF000000), const Color(0xFFFFFFFF)),
        closeTo(21.0, 0.01),
      );
    });

    test('a colour against itself is the minimum', () {
      expect(
        contrastRatio(const Color(0xFF3B5BA5), const Color(0xFF3B5BA5)),
        closeTo(1.0, 0.0001),
      );
    });

    test('the order of the two colours does not matter', () {
      const a = Color(0xFF1F4E79);
      const b = Color(0xFFF7F6F3);
      expect(contrastRatio(a, b), closeTo(contrastRatio(b, a), 0.0001));
    });
  });
}
