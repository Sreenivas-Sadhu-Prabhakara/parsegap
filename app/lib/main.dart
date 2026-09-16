import 'package:flutter/material.dart';

import 'data/api_client.dart';
import 'data/demo_api_client.dart';
import 'data/http_api_client.dart';
import 'screens/library_screen.dart';
import 'screens/run_screen.dart';
import 'screens/runs_screen.dart';
import 'theme.dart';

/// Whether this build is the browser demonstration.
///
/// The published page is compiled with `--dart-define=DEMO=true` and runs
/// against [DemoApiClient]; every other build talks to the Go service. The
/// screens are identical either way, and where the two differ in what they can
/// DO -- the demonstration cannot match a log, because a browser has no engine
/// that agrees with the product's -- the screens ask the client rather than
/// guess.
const bool isDemoBuild = bool.fromEnvironment('DEMO');

/// The client this build uses.
ApiClient defaultApiClient() => isDemoBuild ? DemoApiClient() : HttpApiClient();

void main() => runApp(ParsegapApp(client: defaultApiClient()));

/// The app: a pattern set to try, the library it resolves against, and the runs
/// that have been kept.
class ParsegapApp extends StatelessWidget {
  const ParsegapApp({required this.client, super.key});

  final ApiClient client;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Pattern set check',
      debugShowCheckedModeBanner: false,
      theme: buildTheme(lightPalette),
      darkTheme: buildTheme(darkPalette),
      builder: (context, child) {
        final palette = Theme.of(context).brightness == Brightness.dark
            ? darkPalette
            : lightPalette;
        return AppTheme(
          palette: palette,
          child: child ?? const SizedBox.shrink(),
        );
      },
      home: HomePage(client: client),
    );
  }
}

/// The three screens, kept alive side by side so switching away from a
/// half-typed pattern set does not throw it away.
class HomePage extends StatefulWidget {
  const HomePage({required this.client, super.key});

  final ApiClient client;

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> {
  int _tab = 0;

  /// Bumped whenever a saved run is added, so the list reloads.
  final int _runsRevision = 0;

  /// Bumped whenever the library is written to, so a screen holding a copy of
  /// it can pick the change up.
  int _libraryRevision = 0;

  @override
  Widget build(BuildContext context) {
    final screens = <Widget>[
      RunScreen(
        key: ValueKey<int>(_libraryRevision),
        client: widget.client,
      ),
      LibraryScreen(
        client: widget.client,
        onChanged: () => setState(() => _libraryRevision++),
      ),
      RunsScreen(client: widget.client, runsRevision: _runsRevision),
    ];

    return Scaffold(
      body: SafeArea(
        child: IndexedStack(index: _tab, children: screens),
      ),
      bottomNavigationBar: NavigationBar(
        selectedIndex: _tab,
        onDestinationSelected: (i) => setState(() => _tab = i),
        destinations: const <NavigationDestination>[
          NavigationDestination(
            icon: Icon(Icons.rule_folder_outlined),
            selectedIcon: Icon(Icons.rule_folder),
            label: 'Pattern set',
          ),
          NavigationDestination(
            icon: Icon(Icons.library_books_outlined),
            selectedIcon: Icon(Icons.library_books),
            label: 'Library',
          ),
          NavigationDestination(
            icon: Icon(Icons.history_outlined),
            selectedIcon: Icon(Icons.history),
            label: 'Saved runs',
          ),
        ],
      ),
    );
  }
}
