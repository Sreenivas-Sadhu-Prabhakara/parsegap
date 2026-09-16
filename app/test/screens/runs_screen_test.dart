import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/data/demo_api_client.dart';
import 'package:parsegap_app/screens/runs_screen.dart';
import 'package:parsegap_app/widgets/provenance_chip.dart';

import '../support/harness.dart';

void main() {
  testWidgets('the saved runs are listed and the sample banner is up',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(
        harness(RunsScreen(client: DemoApiClient(), runsRevision: 0)));
    await tester.pumpAndSettle();

    expect(find.text('Saved runs'), findsOneWidget);
    expect(find.textContaining('SAMPLE DATA'), findsOneWidget);
    expect(find.text(SampleDataBanner.message), findsOneWidget);
    expect(find.text('SAMPLE'), findsWidgets);
  });

  testWidgets('opening a run shows its coverage with both sides of the ratio named',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(
        harness(RunsScreen(client: DemoApiClient(), runsRevision: 0)));
    await tester.pumpAndSettle();

    await tester.tap(find.textContaining('an access log').first);
    await tester.pumpAndSettle();

    expect(find.text('Coverage'), findsOneWidget);
    expect(find.text('70.00%'), findsOneWidget);
    expect(find.textContaining('lines a pattern matched ÷'), findsOneWidget);
    expect(find.textContaining('What it does not settle:'), findsWidgets);
  });

  testWidgets('the run made from a conditional shows no percentage at all',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(
        harness(RunsScreen(client: DemoApiClient(), runsRevision: 0)));
    await tester.pumpAndSettle();

    await tester.tap(find.textContaining('a conditional').first);
    await tester.pumpAndSettle();

    expect(find.text('Coverage'), findsNothing);
    expect(
        find.textContaining(
            'not an ordered, first-match-wins pattern set'),
        findsOneWidget);
  });
}
