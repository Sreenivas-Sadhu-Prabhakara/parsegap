import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/data/demo_api_client.dart';
import 'package:parsegap_app/main.dart';

import 'support/harness.dart';

void main() {
  testWidgets('the app starts on the pattern-set screen and reaches the other two',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(ParsegapApp(client: DemoApiClient()));
    await tester.pumpAndSettle();

    expect(find.text('Your pattern set'), findsOneWidget);

    await tester.tap(find.text('Library'));
    await tester.pumpAndSettle();
    expect(find.text('The pattern library'), findsOneWidget);

    await tester.tap(find.text('Saved runs'));
    await tester.pumpAndSettle();
    expect(find.text('Saved runs'), findsWidgets);
  });

  testWidgets('a half-typed pattern set survives switching screens',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(ParsegapApp(client: DemoApiClient()));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField).first, '%{WORD:typed}');
    await tester.pumpAndSettle();

    await tester.tap(find.text('Library'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Pattern set'));
    await tester.pumpAndSettle();

    // The text is in the field and, because typing re-reads the set, in the
    // card that shows what the first expression is.
    expect(find.text('%{WORD:typed}'), findsWidgets);
  });
}
