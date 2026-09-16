import 'dart:math' as math;

import 'package:flutter/material.dart';

/// The one theme file. Light and dark are built from the same palette class, so
/// a colour that exists in one exists in the other and neither can quietly fall
/// behind.
///
/// No contrast ratio is written down anywhere in this app. The pairings below
/// are the input to [contrastRatio], and test/theme_contrast_test.dart computes
/// each one and asserts it against its threshold — a hand-authored ratio is a
/// claim, a computed one is a fact.
class AppPalette {
  const AppPalette({
    required this.brightness,
    required this.background,
    required this.surface,
    required this.onSurface,
    required this.mutedText,
    required this.primary,
    required this.onPrimary,
    required this.defaultChipBackground,
    required this.defaultChipText,
    required this.ownChipBackground,
    required this.ownChipText,
    required this.sampleBannerBackground,
    required this.sampleBannerText,
    required this.notMeasuredText,
    required this.errorText,
    required this.border,
  });

  final Brightness brightness;
  final Color background;
  final Color surface;

  /// Body text on [surface] and on [background].
  final Color onSurface;

  /// Secondary text: units, captions, the basis of a figure.
  final Color mutedText;
  final Color primary;
  final Color onPrimary;

  /// The chip on a value that is still a shipped default.
  final Color defaultChipBackground;
  final Color defaultChipText;

  /// The chip on a value the shopkeeper has written.
  final Color ownChipBackground;
  final Color ownChipText;

  /// The banner that stays up while sample data is on screen.
  final Color sampleBannerBackground;
  final Color sampleBannerText;

  /// The note on a figure this app declined to compute, and on a pattern that
  /// could not be built.
  final Color notMeasuredText;
  final Color errorText;

  /// Input outlines and dividers: a UI boundary, not text.
  final Color border;
}

/// The light palette. Ink on paper, with one cool accent: this is a tool for
/// people who spend the day in a terminal, and nothing here competes with the
/// text.
const AppPalette lightPalette = AppPalette(
  brightness: Brightness.light,
  background: Color(0xFFF4F5F7),
  surface: Color(0xFFFFFFFF),
  onSurface: Color(0xFF14181C),
  mutedText: Color(0xFF515C66),
  primary: Color(0xFF00575E),
  onPrimary: Color(0xFFFFFFFF),
  defaultChipBackground: Color(0xFFE6EDF2),
  defaultChipText: Color(0xFF2E4756),
  ownChipBackground: Color(0xFFDCEEDF),
  ownChipText: Color(0xFF14522A),
  sampleBannerBackground: Color(0xFFF6E6C8),
  sampleBannerText: Color(0xFF5E3D00),
  notMeasuredText: Color(0xFF6A4B00),
  errorText: Color(0xFF9C1B1B),
  border: Color(0xFF79838D),
);

/// The dark palette. Same names, same roles, independently checked.
const AppPalette darkPalette = AppPalette(
  brightness: Brightness.dark,
  background: Color(0xFF0F1417),
  surface: Color(0xFF181F24),
  onSurface: Color(0xFFE9EEF2),
  mutedText: Color(0xFFA9B4BE),
  primary: Color(0xFF6FD3DA),
  onPrimary: Color(0xFF041518),
  defaultChipBackground: Color(0xFF22323B),
  defaultChipText: Color(0xFFA9C6D6),
  ownChipBackground: Color(0xFF13301D),
  ownChipText: Color(0xFF9BD6AE),
  sampleBannerBackground: Color(0xFF3A2A12),
  sampleBannerText: Color(0xFFF3C489),
  notMeasuredText: Color(0xFFEDBB7C),
  errorText: Color(0xFFF09E9E),
  border: Color(0xFF69737C),
);

/// One foreground/background pairing the theme actually renders, with the WCAG
/// threshold it has to clear. The contrast test walks this list for both
/// palettes; adding a colour to the theme without adding it here is the one way
/// to escape the check, so every new pairing goes in.
class ContrastPairing {
  const ContrastPairing(
    this.name,
    this.foreground,
    this.background,
    this.minimumRatio,
  );

  final String name;
  final Color foreground;
  final Color background;

  /// 4.5 for body text, 3.0 for large text and for UI boundaries.
  final double minimumRatio;
}

/// Threshold for ordinary text.
const double wcagAaBodyText = 4.5;

/// Threshold for large text and for non-text UI boundaries.
const double wcagAaLargeTextOrUi = 3.0;

/// Every pairing [palette] renders.
List<ContrastPairing> contrastPairings(AppPalette palette) => <ContrastPairing>[
      ContrastPairing(
          'body on surface', palette.onSurface, palette.surface, wcagAaBodyText),
      ContrastPairing('body on background', palette.onSurface,
          palette.background, wcagAaBodyText),
      ContrastPairing('muted on surface', palette.mutedText, palette.surface,
          wcagAaBodyText),
      ContrastPairing('muted on background', palette.mutedText,
          palette.background, wcagAaBodyText),
      ContrastPairing('primary on surface', palette.primary, palette.surface,
          wcagAaBodyText),
      ContrastPairing('primary on background', palette.primary,
          palette.background, wcagAaBodyText),
      ContrastPairing('on-primary on primary', palette.onPrimary,
          palette.primary, wcagAaBodyText),
      ContrastPairing('default chip text', palette.defaultChipText,
          palette.defaultChipBackground, wcagAaBodyText),
      ContrastPairing('own chip text', palette.ownChipText,
          palette.ownChipBackground, wcagAaBodyText),
      ContrastPairing('sample banner text', palette.sampleBannerText,
          palette.sampleBannerBackground, wcagAaBodyText),
      ContrastPairing('not-measured note on surface', palette.notMeasuredText,
          palette.surface, wcagAaBodyText),
      ContrastPairing('error text on surface', palette.errorText,
          palette.surface, wcagAaBodyText),
      ContrastPairing(
          'border on surface', palette.border, palette.surface, wcagAaLargeTextOrUi),
      ContrastPairing('border on background', palette.border,
          palette.background, wcagAaLargeTextOrUi),
      // The chip's outline is what tells the two markers apart for a reader
      // who cannot separate the two fills, so it is the boundary that has to
      // clear the UI threshold, not the fill behind the words.
      ContrastPairing('default chip outline on surface', palette.defaultChipText,
          palette.surface, wcagAaLargeTextOrUi),
      ContrastPairing('own chip outline on surface', palette.ownChipText,
          palette.surface, wcagAaLargeTextOrUi),
    ];

/// The WCAG 2.x contrast ratio between two opaque colours, from 1.0 to 21.0.
double contrastRatio(Color foreground, Color background) {
  final lighter =
      math.max(_relativeLuminance(foreground), _relativeLuminance(background));
  final darker =
      math.min(_relativeLuminance(foreground), _relativeLuminance(background));
  return (lighter + 0.05) / (darker + 0.05);
}

/// WCAG relative luminance of an opaque colour.
double _relativeLuminance(Color c) {
  final r = _channel(c.r);
  final g = _channel(c.g);
  final b = _channel(c.b);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/// One sRGB channel, already normalised to 0..1, linearised.
double _channel(double value) =>
    value <= 0.03928 ? value / 12.92 : math.pow((value + 0.055) / 1.055, 2.4).toDouble();

/// The text style for any count, share or line number.
///
/// Tabular figures, so a column of counts lines up and a figure cannot be
/// misread because its digits are different widths.
const TextStyle figureStyle = TextStyle(
  fontFeatures: <FontFeature>[FontFeature.tabularFigures()],
  fontWeight: FontWeight.w600,
);

/// Builds the Material theme from a palette.
ThemeData buildTheme(AppPalette palette) {
  final scheme = ColorScheme(
    brightness: palette.brightness,
    primary: palette.primary,
    onPrimary: palette.onPrimary,
    secondary: palette.primary,
    onSecondary: palette.onPrimary,
    error: palette.errorText,
    onError: palette.surface,
    surface: palette.surface,
    onSurface: palette.onSurface,
  );

  return ThemeData(
    useMaterial3: true,
    brightness: palette.brightness,
    colorScheme: scheme,
    scaffoldBackgroundColor: palette.background,
    dividerColor: palette.border,
    cardTheme: CardThemeData(
      color: palette.surface,
      elevation: 0,
      margin: const EdgeInsets.symmetric(vertical: 6),
      shape: RoundedRectangleBorder(
        side: BorderSide(color: palette.border),
        borderRadius: BorderRadius.circular(10),
      ),
    ),
    inputDecorationTheme: InputDecorationTheme(
      border: OutlineInputBorder(
        borderSide: BorderSide(color: palette.border),
      ),
      enabledBorder: OutlineInputBorder(
        borderSide: BorderSide(color: palette.border),
      ),
      labelStyle: TextStyle(color: palette.mutedText),
      helperStyle: TextStyle(color: palette.mutedText),
    ),
    appBarTheme: AppBarTheme(
      backgroundColor: palette.surface,
      foregroundColor: palette.onSurface,
      elevation: 0,
    ),
  );
}

/// Makes the palette reachable from any widget without passing it down by hand.
class AppTheme extends InheritedWidget {
  const AppTheme({required this.palette, required super.child, super.key});

  final AppPalette palette;

  static AppPalette of(BuildContext context) {
    final inherited = context.dependOnInheritedWidgetOfExactType<AppTheme>();
    if (inherited != null) {
      return inherited.palette;
    }
    return Theme.of(context).brightness == Brightness.dark
        ? darkPalette
        : lightPalette;
  }

  @override
  bool updateShouldNotify(AppTheme oldWidget) => oldWidget.palette != palette;
}
