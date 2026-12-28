// Draws the landing page's app screenshots from the app's own widgets:
//   cd gui && flutter test --update-goldens tool/screenshots.dart
// INFO: macOS only, it loads San Francisco from the system.
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wharf_gui/daemon.dart';
import 'package:wharf_gui/models/state.dart';
import 'package:wharf_gui/pages/add_project.dart';
import 'package:wharf_gui/pages/projects_page.dart';
import 'package:wharf_gui/theme.dart';

const _snapshot = '''
{
  "root": "/Users/you/Wharf",
  "www": "/Users/you/Wharf/www",
  "ssl": {"installed": true, "trusted": true, "ca_root": "/Users/you/ca"},
  "services": {
    "webserver": {"active": "nginx", "available": ["apache", "nginx"], "state": "running",
      "servers": [
        {"name": "apache", "installed": true, "binary": "/opt/httpd", "projects": ["legacy-app"], "version": "2.4.62"},
        {"name": "nginx", "installed": true, "binary": "/opt/nginx", "projects": ["my-kirby-site"], "version": "1.27.3"}
      ]},
    "php": {"version": "8.4", "available": ["8.2", "8.4"], "recommended": "8.4", "status": "active",
      "installs": [
        {"version": "8.4", "full_version": "8.4.12", "dir": "/opt/php84", "fastcgi": "/opt/php84/php-fpm", "source": "system", "status": "active"},
        {"version": "8.2", "full_version": "8.2.29", "dir": "/opt/php82", "fastcgi": "/opt/php82/php-fpm", "source": "system", "status": "security"}
      ]}
  },
  "projects": [
    {"name": "my-kirby-site", "state": "running", "url": "https://my-kirby-site.localhost", "ssl": true,
     "webserver": "nginx", "php_version": "8.4", "port": 8080, "webserver_version": "1.27.3", "php_full_version": "8.4.12",
     "dir": "/Users/you/Code/my-kirby-site", "linked": true},
    {"name": "legacy-app", "state": "running", "url": "http://legacy-app.localhost",
     "webserver": "apache", "php_version": "8.2", "port": 8081, "webserver_version": "2.4.62", "php_full_version": "8.2.29",
     "dir": "/Users/you/Wharf/www/legacy-app"},
    {"name": "client-site", "state": "stopped", "url": "http://client-site.localhost",
     "webserver": "nginx", "php_version": "8.4", "port": 8082, "dir": "/Users/you/Code/Client Site", "linked": true}
  ],
  "unregistered": [],
  "config_templates": [{"id": "kirby", "name": "Kirby", "builtin": true, "changed": false, "projects": []}]
}
''';

Future<void> _font(String family, String path) async {
  final bytes = File(path).readAsBytesSync();
  await (FontLoader(family)..addFont(Future.value(ByteData.sublistView(bytes)))).load();
}

void main() {
  setUpAll(() async {
    for (final family in ['.AppleSystemUIFont', '.SF UI Text', '.SF UI Display']) {
      await _font(family, '/System/Library/Fonts/SFNS.ttf');
    }
    final flutter = Platform.environment['FLUTTER_ROOT']!;
    await _font(
      'MaterialIcons',
      '$flutter/bin/cache/artifacts/material_fonts/MaterialIcons-Regular.otf',
    );
  });

  for (final brightness in Brightness.values) {
    Future<void> shoot(
      WidgetTester tester,
      String name,
      Size size,
      Widget Function(Daemon) page,
    ) async {
      debugDisableShadows = false;
      tester.view.physicalSize = size * 2;
      tester.view.devicePixelRatio = 2;
      addTearDown(tester.view.reset);
      final daemon = Daemon(root: '/tmp/wharf-screenshots')
        ..state = WharfState.fromJson(jsonDecode(_snapshot) as Map<String, dynamic>);
      final theme = wharfTheme(brightness);
      await tester.pumpWidget(
        MaterialApp(
          debugShowCheckedModeBanner: false,
          theme: theme.copyWith(
            // INFO: the page frames the sheet, so it fills the picture edge to edge.
            dialogTheme: theme.dialogTheme.copyWith(
              insetPadding: EdgeInsets.zero,
              shape: const RoundedRectangleBorder(),
            ),
          ),
          home: page(daemon),
        ),
      );
      // INFO: a test decodes pictures only in real time; without this the mark is missing.
      await tester.runAsync(() async {
        for (final e in find.byType(Image).evaluate()) {
          await precacheImage((e.widget as Image).image, e);
        }
      });
      await tester.pumpAndSettle();
      await expectLater(
        find.byType(MaterialApp),
        matchesGoldenFile('../../docs/$name-${brightness.name}.png'),
      );
      debugDisableShadows = true;
    }

    testWidgets('project list, ${brightness.name}', (tester) async {
      await shoot(
        tester,
        'app',
        const Size(560, 440),
        (d) => ProjectsPage(daemon: d, onCastOff: () async {}),
      );
    }, variant: TargetPlatformVariant.only(TargetPlatform.macOS));

    testWidgets('add project, ${brightness.name}', (tester) async {
      await shoot(
        tester,
        'add',
        const Size(428, 439),
        (d) => Material(
          child: AddProjectSheet(
            daemon: d,
            proposal: const FolderProposal(
              path: '/Users/you/Code/my-kirby-site',
              name: 'my-kirby-site',
              template: 'kirby',
            ),
          ),
        ),
      );
    }, variant: TargetPlatformVariant.only(TargetPlatform.macOS));
  }
}
