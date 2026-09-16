import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/data/demo_api_client.dart';
import 'package:parsegap_app/screens/run_screen.dart';

import '../support/harness.dart';

void main() {
  testWidgets('the pattern-set screen reads the shipped set and says what it is',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(harness(RunScreen(client: DemoApiClient())));
    await tester.pumpAndSettle();

    expect(find.text('Your pattern set'), findsOneWidget);
    expect(find.text('What this set is'), findsOneWidget);
    expect(find.textContaining('Read as a Logstash configuration fragment'),
        findsOneWidget);
    expect(find.textContaining('Pattern 1 · line'), findsOneWidget);
  });

  testWidgets('it says on the page that it cannot match a log here, and why',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(harness(RunScreen(client: DemoApiClient())));
    await tester.pumpAndSettle();

    expect(find.text('No log can be run here'), findsOneWidget);
    expect(find.textContaining('regexp2'), findsWidgets);
    // And there is no button offering to do the thing it cannot do.
    expect(find.text('Run it against this log'), findsNothing);
  });

  testWidgets('every screen that shows a count names the engine that produced it',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(harness(RunScreen(client: DemoApiClient())));
    await tester.pumpAndSettle();
    expect(find.textContaining('Logstash matches with'), findsWidgets);
  });
}
