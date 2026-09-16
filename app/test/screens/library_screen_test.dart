import 'package:flutter_test/flutter_test.dart';
import 'package:parsegap_app/data/demo_api_client.dart';
import 'package:parsegap_app/screens/library_screen.dart';
import 'package:parsegap_app/widgets/provenance_chip.dart';

import '../support/harness.dart';

void main() {
  testWidgets('the library lists patterns and marks every one as shipped or edited',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(harness(LibraryScreen(client: DemoApiClient())));
    await tester.pumpAndSettle();

    expect(find.text('The pattern library'), findsOneWidget);
    expect(find.text(ProvenanceChip.defaultLabel), findsWidgets);
    expect(find.textContaining('patterns ·'), findsOneWidget);
  });

  testWidgets('the patterns this engine cannot build are on the library screen',
      (tester) async {
    useATallWindow(tester);
    await tester.pumpWidget(harness(LibraryScreen(client: DemoApiClient())));
    await tester.pumpAndSettle();

    expect(find.text('Shipped patterns this engine cannot build'), findsOneWidget);
    expect(find.textContaining('Oniguruma'), findsWidgets);
  });
}
