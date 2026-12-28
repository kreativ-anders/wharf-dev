import 'dart:io';

import 'package:flutter/material.dart';
// TODO(window): move to the native API once window_manager removes legacy.dart.
// ignore_for_file: deprecated_member_use
import 'package:window_manager/legacy.dart';

import 'daemon.dart';
import 'folders.dart';
import 'pages/projects_page.dart';
import 'theme.dart';
import 'tray.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await windowManager.ensureInitialized();

  // INFO: One window, no multi-window layouts (dev/design-principles.md §3). It is
  // narrow on purpose: the content is a list of names.
  await windowManager.waitUntilReadyToShow(
    const WindowOptions(
      size: Size(560, 720),
      minimumSize: Size(420, 480),
      title: 'Wharf',
      // WARNING: No transparent backgroundColor. macOS paints the title bar
      // with the window's background, and a clear one lets whatever sits
      // behind the window show through the title.
      titleBarStyle: TitleBarStyle.normal,
    ),
    () async {
      await windowManager.show();
      await windowManager.focus();
    },
  );

  runApp(const WharfApp());
}

class WharfApp extends StatefulWidget {
  const WharfApp({super.key});

  @override
  State<WharfApp> createState() => _WharfAppState();
}

/// Extra wharfd arguments from the environment. Only `make gui` sets this, to
/// keep the daemon from raising a password prompt; a user never needs it.
List<String> _daemonArgsFromEnv() {
  final raw = Platform.environment['WHARFD_ARGS'] ?? '';
  return raw.split(RegExp(r'\s+')).where((a) => a.isNotEmpty).toList();
}

class _WharfAppState extends State<WharfApp> with WindowListener, WidgetsBindingObserver {
  // INFO: Built once. The app rebuilds on every snapshot, and a fresh
  // ThemeData each time would be compared and resolved anew each time.
  static final _lightTheme = wharfTheme(Brightness.light);
  static final _darkTheme = wharfTheme(Brightness.dark);

  final _daemon = Daemon(daemonArgs: _daemonArgsFromEnv());
  final _navigator = GlobalKey<NavigatorState>();
  TrayController? _tray;
  Brightness? _titleBarBrightness;

  @override
  void initState() {
    super.initState();
    windowManager.addListener(this);
    WidgetsBinding.instance.addObserver(this);
    _daemon.addListener(_syncTitleBar);
    _syncTitleBar();
    // INFO: Closing the window leaves the tray running: this is a tray-resident app,
    // and quitting is an explicit choice in the tray menu.
    windowManager.setPreventClose(true);
    _daemon.start();
    _startTray();
  }

  Future<void> _startTray() async {
    final tray = TrayController(
      _daemon,
      onOpenWindow: _showWindow,
      onAddProject: _addProject,
      onQuit: _quit,
    );
    await tray.start();
    if (mounted) setState(() => _tray = tray);
  }

  /// Quit from the tray. The daemon this app started goes with it, taking
  /// its webservers along; a daemon that was already running is left alone.
  /// A force quit skips this — the daemon's parent watchdog covers that.
  Future<void> _quit() => _leave(_daemon.shutdown);

  /// "Cast off" from the window: every service stops first, then the app
  /// quits as it does from the tray.
  Future<void> _castOff() => _leave(_daemon.castOff);

  Future<void> _leave(Future<void> Function() stopDaemon) async {
    await _tray?.dispose();
    await stopDaemon();
    await windowManager.destroy();
  }

  Future<void> _showWindow() async {
    await windowManager.show();
    await windowManager.focus();
  }

  /// "Add project…" from the tray: a folder picker, and the chosen folder is
  /// added without opening the main window (features/tray-actions.feature).
  Future<void> _addProject() => pickAndAddFolder(_daemon);

  @override
  void onWindowClose() async {
    if (await windowManager.isPreventClose()) {
      await windowManager.hide();
    }
  }

  @override
  void didChangePlatformBrightness() => _syncTitleBar();

  /// The native title bar follows the system appearance on its own; when
  /// Settings picks Light or Dark, it must be told, or a dark page sits under
  /// a light title bar.
  void _syncTitleBar() {
    final brightness = switch (themeModeFor(_daemon.state.appearance)) {
      ThemeMode.light => Brightness.light,
      ThemeMode.dark => Brightness.dark,
      ThemeMode.system => WidgetsBinding.instance.platformDispatcher.platformBrightness,
    };
    if (brightness == _titleBarBrightness) return;
    _titleBarBrightness = brightness;
    windowManager.setBrightness(brightness);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _daemon.removeListener(_syncTitleBar);
    windowManager.removeListener(this);
    _tray?.dispose();
    _daemon.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // INFO: The theme follows the snapshot like everything else, so choosing Dark
    // in Settings switches the window at once (features/settings.feature).
    return ListenableBuilder(
      listenable: _daemon,
      builder: (context, _) => MaterialApp(
        title: 'Wharf',
        themeMode: themeModeFor(_daemon.state.appearance),
        navigatorKey: _navigator,
        debugShowCheckedModeBanner: false,
        theme: _lightTheme,
        darkTheme: _darkTheme,
        home: ProjectsPage(daemon: _daemon, onCastOff: _castOff),
      ),
    );
  }
}
