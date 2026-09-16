import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/theme.dart';

/// Wraps a screen in the app's theme so a widget test renders what a reader
/// sees, not an unstyled approximation of it.
Widget harness(Widget child, {Brightness brightness = Brightness.light}) {
  final palette = brightness == Brightness.dark ? darkPalette : lightPalette;
  return MaterialApp(
    theme: buildTheme(palette),
    home: AppTheme(palette: palette, child: Scaffold(body: child)),
  );
}

/// Gives a widget test a tall window.
///
/// The default test surface is 800x600, and these screens are long: a list that
/// scrolls builds only what fits, so an assertion about something further down
/// would fail for the window's size rather than for anything about the app. A
/// tall window is the honest way to assert on the whole page.
void useATallWindow(WidgetTester tester) {
  tester.view.physicalSize = const Size(1200, 6000);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(() {
    tester.view.resetPhysicalSize();
    tester.view.resetDevicePixelRatio();
  });
}
