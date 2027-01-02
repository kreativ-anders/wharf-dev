import 'dart:async';
import 'dart:ffi' show Abi;
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher_string.dart';

import '../daemon.dart';
import '../folders.dart';
import '../ipc/endpoint.dart';
import '../models/state.dart';
import '../theme.dart';
import 'config_editor.dart';

/// The settings pages, in the order the navigation lists them. A roadmap
/// service — a database, mail, another runtime — becomes one more entry
/// here, with its page, once it exists; v1 lists none of them
/// (features/settings.feature, "Settings screen hides roadmap services in
/// v1").
enum SettingsSection {
  general('General', Icons.settings_outlined),
  webserver('Webserver', Icons.dns_outlined),
  php('PHP', Icons.code),
  ssl('SSL', Icons.lock_outline);

  const SettingsSection(this.label, this.icon);
  final String label;
  final IconData icon;
}

/// Global settings: a navigation on the left, one page on the right
/// (features/settings.feature, "Settings pages are chosen from a side
/// navigation"). Which page is showing is all this view keeps; every setting
/// on it comes from the daemon's snapshot.
class SettingsPage extends StatefulWidget {
  const SettingsPage({super.key, required this.daemon, this.initial = SettingsSection.general});

  final Daemon daemon;
  final SettingsSection initial;

  @override
  State<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends State<SettingsPage> {
  late var _section = widget.initial;

  Daemon get daemon => widget.daemon;

  @override
  void initState() {
    super.initState();
    _opened(_section);
  }

  void _select(SettingsSection section) {
    setState(() => _section = section);
    _opened(section);
  }

  /// Opening the PHP page looks up the release each download would fetch
  /// (features/php-runtime.feature, "A download offer names the release it
  /// downloads"), and opening General which browsers are installed
  /// (features/settings.feature, "The browser list comes from the operating
  /// system").
  void _opened(SettingsSection section) {
    if (section == SettingsSection.general) daemon.detectBrowsers();
    if (section == SettingsSection.php) daemon.checkPhpReleases();
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: daemon,
      builder: (context, _) {
        return Scaffold(
          appBar: AppBar(
            title: const Text('Settings'),
            bottom: WorkingBar(working: daemon.working),
          ),
          body: LayoutBuilder(
            builder: (context, constraints) => Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                _Navigation(
                  selected: _section,
                  // INFO: A narrow window keeps the room for the page's paths and
                  // buttons; the navigation shows its icons only.
                  compact: constraints.maxWidth < 560,
                  onSelect: _select,
                ),
                const VerticalDivider(width: 1),
                Expanded(
                  child: ListView(
                    key: ValueKey(_section),
                    padding: const EdgeInsets.only(top: 8, bottom: 40),
                    children: [
                      if (daemon.notice != null) _NoticeBar(daemon: daemon),
                      ..._page(),
                    ],
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  List<Widget> _page() {
    final state = daemon.state;
    final services = state.services;
    return switch (_section) {
      SettingsSection.general => [
        _SectionHeader('Appearance'),
        _AppearanceSection(daemon: daemon, mode: state.appearance),
        const SizedBox(height: 28),
        _SectionHeader('Browser'),
        _BrowserSection(daemon: daemon, browser: state.browser, installed: state.browsers),
        const SizedBox(height: 28),
        _SectionHeader('Config file'),
        _ConfigSection(daemon: daemon, config: state.config),
        const SizedBox(height: 28),
        _SectionHeader('About'),
        _AboutSection(daemon: daemon, state: state),
        const SizedBox(height: 28),
        _SectionHeader('Help'),
        _HelpSection(state: state),
        const SizedBox(height: 28),
        _SectionHeader('Reset'),
        _ResetSection(daemon: daemon),
      ],
      SettingsSection.webserver => [
        _SectionHeader('Webserver'),
        _WebserverSection(webserver: services.webserver, daemon: daemon),
        const SizedBox(height: 28),
        _SectionHeader('Config templates'),
        _ConfigTemplatesSection(daemon: daemon, templates: state.configTemplates),
      ],
      SettingsSection.php => [
        _SectionHeader('PHP runtime'),
        _PhpSection(daemon: daemon, php: services.php),
        const SizedBox(height: 28),
        _SectionHeader('PHP updates'),
        _PhpUpdatesSection(daemon: daemon, php: services.php),
        const SizedBox(height: 28),
        _SectionHeader('PHP settings'),
        _PhpSettingsSection(daemon: daemon, php: services.php),
        const SizedBox(height: 28),
        _SectionHeader('Terminal'),
        _PhpTerminalSection(daemon: daemon, php: services.php),
      ],
      SettingsSection.ssl => [_SectionHeader('SSL'), _SslSection(daemon: daemon, ssl: state.ssl)],
    };
  }
}

/// What went wrong with the last action, announced, and gone with one tap —
/// it belongs to that action, not to whichever page is showing.
class _NoticeBar extends StatelessWidget {
  const _NoticeBar({required this.daemon});
  final Daemon daemon;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
      child: Semantics(
        liveRegion: true,
        child: Material(
          color: Theme.of(context).colorScheme.surfaceContainerHighest,
          borderRadius: BorderRadius.circular(4),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 4, 4, 4),
            child: Row(
              children: [
                Expanded(child: Text(daemon.notice!)),
                IconButton(
                  tooltip: 'Dismiss',
                  icon: const Icon(Icons.close, size: 16),
                  onPressed: daemon.dismissNotice,
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// The list of settings pages. The selected one is marked by a bar, bold text
/// and its background, and announced as selected — never by colour alone.
class _Navigation extends StatelessWidget {
  const _Navigation({required this.selected, required this.compact, required this.onSelect});

  final SettingsSection selected;
  final bool compact;
  final ValueChanged<SettingsSection> onSelect;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: compact ? 64 : 176,
      child: FocusTraversalGroup(
        child: ListView(
          padding: const EdgeInsets.all(8),
          children: [
            for (final section in SettingsSection.values)
              _NavItem(
                section: section,
                selected: section == selected,
                compact: compact,
                onTap: () => onSelect(section),
              ),
          ],
        ),
      ),
    );
  }
}

class _NavItem extends StatelessWidget {
  const _NavItem({
    required this.section,
    required this.selected,
    required this.compact,
    required this.onTap,
  });

  final SettingsSection section;
  final bool selected;
  final bool compact;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final item = Material(
      color: selected ? theme.colorScheme.surfaceContainerHighest : Colors.transparent,
      borderRadius: BorderRadius.circular(4),
      child: InkWell(
        key: ValueKey('nav:${section.name}'),
        borderRadius: BorderRadius.circular(4),
        onTap: onTap,
        child: Container(
          height: 40,
          padding: const EdgeInsets.symmetric(horizontal: 12),
          decoration: BoxDecoration(
            border: Border(
              left: BorderSide(
                color: selected ? theme.colorScheme.onSurface : Colors.transparent,
                width: 3,
              ),
            ),
          ),
          child: Row(
            mainAxisAlignment: compact ? MainAxisAlignment.center : MainAxisAlignment.start,
            children: [
              Icon(section.icon, size: 18),
              if (!compact) ...[
                const SizedBox(width: 12),
                Flexible(
                  child: Text(
                    section.label,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontWeight: selected ? FontWeight.w600 : FontWeight.normal),
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
    return Padding(
      padding: const EdgeInsets.only(bottom: 2),
      child: Semantics(
        button: true,
        selected: selected,
        label: compact ? section.label : null,
        child: compact ? Tooltip(message: section.label, child: item) : item,
      ),
    );
  }
}

/// Light, dark, or whatever the system uses (features/settings.feature,
/// "Choosing light or dark appearance").
class _AppearanceSection extends StatelessWidget {
  const _AppearanceSection({required this.daemon, required this.mode});

  final Daemon daemon;
  final String mode;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Align(
        alignment: Alignment.centerLeft,
        child: SegmentedButton<String>(
          showSelectedIcon: false,
          segments: const [
            ButtonSegment(value: 'system', label: Text('System')),
            ButtonSegment(value: 'light', label: Text('Light')),
            ButtonSegment(value: 'dark', label: Text('Dark')),
          ],
          selected: {mode},
          onSelectionChanged: (s) => daemon.setAppearance(s.first),
        ),
      ),
    );
  }
}

/// The browser every "Open" uses: the system's default, one of those the OS
/// says are installed, or one picked by hand (features/settings.feature,
/// "Choosing the browser projects open in").
class _BrowserSection extends StatelessWidget {
  const _BrowserSection({required this.daemon, required this.browser, required this.installed});

  final Daemon daemon;
  final Browser browser;
  final List<Browser> installed;

  static const _default = '';

  /// Not a path, so it cannot be a browser's.
  static const _other = '…';

  Future<void> _choose(String? value) async {
    if (value == null || value == browser.path) return;
    final path = value == _other ? await pickBrowser() : value;
    if (path != null) await daemon.setBrowser(path);
  }

  @override
  Widget build(BuildContext context) {
    final listed = browser.isSystemDefault || installed.any((b) => b.path == browser.path);
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          // INFO: Merged, so a screen reader names the menu by its label.
          MergeSemantics(
            child: Wrap(
              spacing: 16,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                const Text('Open projects in'),
                DropdownButton<String>(
                  value: browser.path,
                  items: [
                    const DropdownMenuItem(value: _default, child: Text('Default browser')),
                    for (final b in installed) DropdownMenuItem(value: b.path, child: Text(b.name)),
                    if (!listed) DropdownMenuItem(value: browser.path, child: Text(browser.name)),
                    const DropdownMenuItem(value: _other, child: Text('Other…')),
                  ],
                  onChanged: _choose,
                ),
              ],
            ),
          ),
          // INFO: Said in words, not only by a colour (dev/design-principles.md §4).
          if (!browser.isSystemDefault && !browser.found) ...[
            const SizedBox(height: 4),
            Text(
              '${browser.name} was not found. Projects open in your default browser until you pick another one.',
              style: TextStyle(color: WharfColors.of(context).failed, fontSize: 12.5),
            ),
            SelectableText(browser.path, style: Theme.of(context).textTheme.bodySmall),
          ],
        ],
      ),
    );
  }
}

/// Where every setting lives, for someone who would rather edit the file.
class _ConfigSection extends StatelessWidget {
  const _ConfigSection({required this.daemon, required this.config});

  final Daemon daemon;
  final String config;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 24),
          child: Text(
            'Every setting is stored in wharf.json, which can be edited by hand too.',
            style: Theme.of(context).textTheme.bodySmall,
          ),
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: config.isEmpty ? null : () => daemon.open(openFolder, config),
              icon: const Icon(Icons.folder_open, size: 16),
              label: const Text('Open config folder'),
            ),
          ),
        ),
      ],
    );
  }
}

/// The running version and where it runs: the version, selectable for a
/// bug report, the check for updates (features/settings.feature, "General
/// shows the version and a check for updates") and the Wharf folder in use
/// ("General names the Wharf folder in use").
class _AboutSection extends StatelessWidget {
  const _AboutSection({required this.daemon, required this.state});

  final Daemon daemon;
  final WharfState state;

  @override
  Widget build(BuildContext context) {
    final small = Theme.of(context).textTheme.bodySmall;
    final unusual = state.root.isNotEmpty && state.root != usualWharfFolder();
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SelectableText(state.version.isEmpty ? 'Version unknown' : 'Wharf ${state.version}'),
          const SizedBox(height: 4),
          Text('Wharf only looks for updates when you ask.', style: small),
          const SizedBox(height: 12),
          _UpdateCheck(daemon: daemon, update: state.update),
          const SizedBox(height: 20),
          Text('Wharf folder', style: Theme.of(context).textTheme.titleSmall),
          const SizedBox(height: 4),
          SelectableText(state.root.isEmpty ? 'Unknown' : state.root),
          if (unusual) ...[
            const SizedBox(height: 4),
            Text('Not the usual ${usualWharfFolder()}: WHARF_ROOT points here.', style: small),
          ],
          const SizedBox(height: 8),
          OutlinedButton.icon(
            onPressed: state.root.isEmpty ? null : () => daemon.open(openFolder, state.root),
            icon: const Icon(Icons.folder_open, size: 16),
            label: const Text('Open Wharf folder'),
          ),
        ],
      ),
    );
  }
}

/// "Check for updates" and what it found: a newer release with "Download…",
/// or its page when it has no file that can be checked, or that Wharf is up
/// to date (features/settings.feature).
class _UpdateCheck extends StatelessWidget {
  const _UpdateCheck({required this.daemon, required this.update});

  final Daemon daemon;
  final WharfUpdate update;

  @override
  Widget build(BuildContext context) {
    final busy = update.checking || update.downloading;
    final found = update.checked
        ? (update.newer ? 'Wharf ${update.latest} is available.' : 'Wharf is up to date.')
        : null;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (found != null) ...[
          // INFO: A live region, so a screen reader hears the answer to the press.
          Semantics(liveRegion: true, child: Text(found)),
          const SizedBox(height: 8),
        ],
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            OutlinedButton(
              onPressed: busy ? null : daemon.checkForUpdates,
              child: Text(update.checking ? 'Checking…' : 'Check for updates'),
            ),
            if (update.newer && update.file.isNotEmpty)
              FilledButton.icon(
                onPressed: busy ? null : () => _download(context),
                icon: update.downloading
                    ? const SizedBox.square(
                        dimension: 14,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.download, size: 16),
                label: Text(
                  !update.downloading
                      ? 'Download…'
                      : update.progress > 0
                      ? 'Downloading… ${update.progress} %'
                      : 'Downloading…',
                ),
              )
            else if (update.newer && update.page.isNotEmpty)
              OutlinedButton.icon(
                onPressed: () => openLink(update.page),
                icon: const Icon(Icons.open_in_new, size: 16),
                label: const Text('Open release page'),
              ),
          ],
        ),
      ],
    );
  }

  Future<void> _download(BuildContext context) async {
    // INFO: The navigator outlives this page: the user may hide the window and
    // move on, and still hears that the download is done.
    final navigator = Navigator.of(context, rootNavigator: true);
    final path = await pickSaveLocation(update.saveAs);
    if (path == null || !navigator.mounted) return;
    var showing = true;
    unawaited(
      showDialog<void>(
        context: navigator.context,
        barrierDismissible: false,
        builder: (context) => _UpdateDownloading(daemon: daemon, update: update),
      ).whenComplete(() => showing = false),
    );
    final saved = await daemon.downloadUpdate(path);
    if (!navigator.mounted) return;
    if (showing) navigator.pop();
    if (!saved) return;
    await showDialog<void>(
      context: navigator.context,
      builder: (context) => _UpdateDownloaded(version: update.latest, path: path, daemon: daemon),
    );
  }
}

/// The download under way: which version, and how much of it has arrived
/// (features/settings.feature, "Downloading an update").
class _UpdateDownloading extends StatelessWidget {
  const _UpdateDownloading({required this.daemon, required this.update});

  final Daemon daemon;
  final WharfUpdate update;

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text('Downloading Wharf ${update.latest}'),
      content: SizedBox(
        width: 360,
        child: ListenableBuilder(
          listenable: daemon,
          builder: (context, _) {
            final percent = daemon.state.update.progress;
            return Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(update.saveAs),
                const SizedBox(height: 12),
                LinearProgressIndicator(
                  value: percent > 0 ? percent / 100 : null,
                  semanticsLabel: 'Downloading Wharf ${update.latest}',
                ),
                const SizedBox(height: 8),
                Text(percent > 0 ? '$percent %' : 'Downloading…'),
              ],
            );
          },
        ),
      ),
      actions: [TextButton(onPressed: () => Navigator.pop(context), child: const Text('Hide'))],
    );
  }
}

/// What to do with the file Wharf downloaded and checked. Wharf never runs it
/// (features/settings.feature, "Downloading an update").
class _UpdateDownloaded extends StatelessWidget {
  const _UpdateDownloaded({required this.version, required this.path, required this.daemon});

  final String version;
  final String path;
  final Daemon daemon;

  @override
  Widget build(BuildContext context) {
    // WARNING: The "quit first" sentence stays outside the per-system step:
    // finanzgecko lost it on Linux once when each system had its own text.
    final step = Platform.isMacOS
        ? 'Then open the file and drag Wharf into Applications, over the old one.'
        : Platform.isWindows
        ? 'Then run the installer; it replaces the old version.'
        : 'Then make the file executable and start it instead of the old one.';
    return AlertDialog(
      title: Text('Wharf $version downloaded and checked'),
      content: Text(
        'The file matches the checksum published with the release.\n\n'
        'Quit Wharf before installing it — replacing a running Wharf can fail. $step\n\n'
        'Your projects and settings in the Wharf folder stay as they are.',
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Close')),
        FilledButton.icon(
          onPressed: () {
            Navigator.pop(context);
            daemon.open(openFolder, File(path).parent.path);
          },
          icon: const Icon(Icons.folder_open, size: 16),
          label: const Text('Show in folder'),
        ),
      ],
    );
  }
}

/// Where to go when something is wrong: the repository, where issues are
/// reported, and the debug information a report needs
/// (features/settings.feature, "Help links to the repository", "Copying debug
/// information").
class _HelpSection extends StatelessWidget {
  const _HelpSection({required this.state});

  final WharfState state;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Report a problem on GitHub. The debug information tells what Wharf runs with; '
            'Wharf sends it nowhere, you paste it where you like.',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              OutlinedButton.icon(
                onPressed: () => openLink(repositoryUrl),
                icon: const Icon(Icons.open_in_new, size: 16),
                label: const Text('Wharf on GitHub'),
              ),
              OutlinedButton.icon(
                onPressed: () => _copy(context),
                icon: const Icon(Icons.copy, size: 16),
                label: const Text('Copy debug information'),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Future<void> _copy(BuildContext context) async {
    await Clipboard.setData(ClipboardData(text: debugInformation(state)));
    if (!context.mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(const SnackBar(content: Text('Debug information copied.')));
  }
}

/// Wharf's repository, where issues are reported.
const repositoryUrl = 'https://github.com/kreativ-anders/wharf-dev';

/// How web links are opened. A variable so widget tests can see what would
/// have been opened without a browser appearing.
Future<void> Function(String url) openLink = launchUrlString;

/// ~/Wharf, as this machine spells it. A variable so widget tests do not
/// depend on the home folder of whoever runs them.
String Function() usualWharfFolder = usualRoot;

/// What "Copy debug information" puts on the clipboard: plain text for a bug
/// report, sent nowhere by Wharf (features/settings.feature, "Copying debug
/// information").
String debugInformation(WharfState state, {String? system, String? architecture}) {
  final php = state.services.php;
  final phpFull = php.installs
      .where((i) => i.version == php.version && i.fullVersion.isNotEmpty)
      .map((i) => i.fullVersion)
      .firstOrNull;
  final web = state.services.webserver;
  final server = web.servers.where((s) => s.name == web.active).firstOrNull;
  final webVersion = server == null || !server.installed
      ? ' (not installed)'
      : server.version.isEmpty
      ? ''
      : ' ${server.version}';
  final ssl = !state.ssl.installed
      ? 'mkcert not installed'
      : state.ssl.trusted
      ? 'trusted'
      : 'not trusted';
  return [
    'Wharf ${state.version.isEmpty ? 'unknown' : state.version}',
    'System: ${system ?? '${Platform.operatingSystem} ${Platform.operatingSystemVersion}'}',
    'Architecture: ${architecture ?? Abi.current()}',
    'Wharf folder: ${state.root.isEmpty ? 'unknown' : state.root}',
    'Webserver: ${web.active.isEmpty ? 'none' : '${web.active}$webVersion'}',
    'PHP: ${php.version.isEmpty ? 'none' : phpFull ?? '${php.version} (not installed)'}',
    'SSL: $ssl',
  ].join('\n');
}

/// The default webserver. "Stopped" on its own reads as broken when it only
/// means no project is running, so each server says when it runs
/// (features/settings.feature, "Webserver status while nothing is running").
/// Which projects it serves is in its tooltip, not the list: it is detail,
/// and it changes with every override. One that is missing offers to install
/// itself, or says how to get it (features/webserver-install.feature).
class _WebserverSection extends StatelessWidget {
  const _WebserverSection({required this.webserver, required this.daemon});

  final Webserver webserver;
  final Daemon daemon;

  @override
  Widget build(BuildContext context) {
    final muted = Theme.of(context).textTheme.bodySmall;
    final servers = webserver.servers.isNotEmpty
        ? webserver.servers
        : [
            for (final n in webserver.available)
              Server(name: n, installed: true, binary: '', projects: const []),
          ];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(24, 0, 24, 4),
          child: Text(
            'The default for every project. A project can choose the other one in its settings.',
            style: muted,
          ),
        ),
        RadioGroup<String>(
          groupValue: webserver.active,
          onChanged: (v) {
            if (v != null && !webserver.switching) daemon.setWebserver(v);
          },
          child: Column(
            children: [
              for (final server in servers)
                Tooltip(
                  message: server.projects.isEmpty
                      ? 'Serves no project'
                      : 'Serves ${server.projects.join(', ')}',
                  child: RadioListTile<String>(
                    value: server.name,
                    // INFO: Enabled even when missing: its explanation must stay
                    // readable, and it may be chosen before it is installed.
                    enabled: !webserver.switching,
                    title: Text(_title(server)),
                    subtitle: Text(_describe(server)),
                    isThreeLine:
                        !server.installed && !server.installable && server.installHint.isNotEmpty,
                    secondary: server.installed
                        ? null
                        : InstallWebserverAction(daemon: daemon, server: server),
                  ),
                ),
            ],
          ),
        ),
        if (webserver.error.isNotEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 8),
            child: Text(
              webserver.error,
              style: TextStyle(color: WharfColors.of(context).failed, fontSize: 12.5),
            ),
          ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: TextButton(onPressed: daemon.rescanWebservers, child: const Text('Re-scan')),
        ),
      ],
    );
  }

  /// Name and version. Where the copy came from is left out: the answer
  /// differs per platform and changes nothing the user does.
  String _title(Server server) => !server.installed || server.version.isEmpty
      ? server.name
      : '${server.name} ${server.version}';

  String _describe(Server server) {
    if (server.installing) return 'Installing…';
    if (!server.installed) {
      final expected = 'Not installed — expected at ${server.binary}';
      if (server.installable || server.installHint.isEmpty) return expected;
      return '$expected\n${server.installHint}';
    }
    if (server.name != webserver.active) {
      return server.projects.isEmpty
          ? 'Not used by any project'
          : 'Used by projects that choose it';
    }
    if (webserver.switching) return 'switching webserver…';
    if (webserver.isRunning) return 'Running';
    return 'Starts with the first project';
  }
}

/// The config templates: Wharf's own for common CMS and frameworks, then the
/// user's. Each opens in Wharf's editor; a changed built-in one can be
/// restored, the user's own deleted (features/config-templates.feature).
class _ConfigTemplatesSection extends StatelessWidget {
  const _ConfigTemplatesSection({required this.daemon, required this.templates});

  final Daemon daemon;
  final List<ConfigTemplate> templates;

  @override
  Widget build(BuildContext context) {
    final muted = Theme.of(context).textTheme.bodySmall;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(24, 0, 24, 4),
          child: Text(
            'The nginx and Apache rules a kind of project needs. A project picks one in its '
            'settings; without one, the webserver\'s own defaults apply.',
            style: muted,
          ),
        ),
        for (final template in templates)
          ListTile(
            title: Text(template.name),
            subtitle: Text(_describe(template)),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (template.changed && template.builtin)
                  Tooltip(
                    message: 'Restore Wharf\'s rules for ${template.name}',
                    child: TextButton(
                      onPressed: () => _confirm(
                        context,
                        title: 'Restore ${template.name}?',
                        body: 'Your changes are deleted and Wharf\'s own rules apply again.',
                        action: 'Restore',
                        then: () => daemon.deleteConfigTemplate(template.id),
                      ),
                      child: const Text('Restore'),
                    ),
                  ),
                if (!template.builtin)
                  Tooltip(
                    message: 'Delete ${template.name}',
                    child: TextButton(
                      onPressed: () => _confirm(
                        context,
                        title: 'Delete ${template.name}?',
                        body: 'Its nginx and Apache rules are deleted.',
                        action: 'Delete',
                        then: () => daemon.deleteConfigTemplate(template.id),
                      ),
                      child: const Text('Delete'),
                    ),
                  ),
                Tooltip(
                  message: 'Edit ${template.name}',
                  child: TextButton(
                    onPressed: () => showConfigTemplateEditor(context, daemon, template),
                    child: const Text('Edit'),
                  ),
                ),
              ],
            ),
          ),
        Padding(
          padding: const EdgeInsets.fromLTRB(24, 8, 24, 0),
          child: OutlinedButton.icon(
            onPressed: () => showNewConfigTemplate(context, daemon),
            icon: const Icon(Icons.add, size: 18),
            label: const Text('New template…'),
          ),
        ),
      ],
    );
  }

  /// Where it comes from and who uses it, in words: "changed" is never told
  /// by colour alone.
  String _describe(ConfigTemplate template) {
    final origin = !template.builtin
        ? 'Yours'
        : template.changed
        ? 'Built in · changed'
        : 'Built in';
    return template.projects.isEmpty ? origin : '$origin · used by ${template.projects.join(', ')}';
  }

  Future<void> _confirm(
    BuildContext context, {
    required String title,
    required String body,
    required String action,
    required Future<void> Function() then,
  }) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(title),
        content: Text(body),
        actions: [
          TextButton(
            onPressed: () {
              FocusManager.instance.primaryFocus?.unfocus();
              Navigator.pop(context, false);
            },
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () {
              FocusManager.instance.primaryFocus?.unfocus();
              Navigator.pop(context, true);
            },
            child: Text(action),
          ),
        ],
      ),
    );
    if (confirmed == true) await then();
  }
}

/// What a missing webserver offers: installing it, a progress mark while it
/// installs, or — where Wharf cannot install it — the folder it belongs in.
/// Settings shows it, and so does everything that leads to adding a project.
class InstallWebserverAction extends StatelessWidget {
  const InstallWebserverAction({super.key, required this.daemon, required this.server});

  final Daemon daemon;
  final Server server;

  @override
  Widget build(BuildContext context) {
    if (server.installing) {
      return Semantics(
        label: 'Installing ${server.name}',
        child: const SizedBox(
          width: 18,
          height: 18,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      );
    }
    if (server.installable) {
      return Tooltip(
        message: server.installHint,
        child: FilledButton(
          onPressed: daemon.state.busy ? null : () => daemon.installWebserver(server.name),
          child: Text('Install ${server.name}'),
        ),
      );
    }
    return IconButton(
      tooltip: 'Open the folder ${server.name} belongs in',
      icon: const Icon(Icons.folder_open, size: 18),
      onPressed: () => daemon.open(openFolder, _parent(server.binary)),
    );
  }
}

String _parent(String path) {
  final i = path.lastIndexOf(RegExp(r'[/\\]'));
  return i <= 0 ? path : path.substring(0, i);
}

/// The PHP version picker: every installation found on this machine, with its
/// support status, and every supported version that can be downloaded
/// (features/php-runtime.feature).
class _PhpSection extends StatelessWidget {
  const _PhpSection({required this.daemon, required this.php});

  final Daemon daemon;
  final Php php;

  @override
  Widget build(BuildContext context) {
    final muted = Theme.of(context).textTheme.bodySmall;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (php.installs.isEmpty)
          Padding(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 8),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'No PHP installation found on this machine.',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 8),
                Text(
                  'Download one below, into ${php.dir}, or install PHP yourself and re-scan.',
                  style: muted,
                ),
              ],
            ),
          )
        // INFO: The selected version can be one that is not here: a first run with
        // nothing installed selects the newest supported release. Saying so
        // beats a list where no radio is filled in and nothing explains why.
        else if (!php.selectedIsInstalled)
          Padding(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 12),
            child: Text(
              'PHP ${php.version} is selected but is not installed. '
              'Pick one below, or download it.',
              style: muted,
            ),
          ),
        if (php.installs.isNotEmpty)
          RadioGroup<String>(
            groupValue: php.version,
            onChanged: (v) {
              if (v != null) daemon.setPhpVersion(v);
            },
            child: Column(
              children: [
                for (final install in php.installs)
                  RadioListTile<String>(
                    value: install.version,
                    enabled: install.servable,
                    // INFO: A Wrap, so a narrow window moves the badge under the
                    // version instead of cutting it off.
                    title: Wrap(
                      spacing: 10,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Text(
                          'PHP ${install.fullVersion.isEmpty ? install.version : install.fullVersion}',
                        ),
                        _SupportBadge(install.status),
                      ],
                    ),
                    subtitle: Text(
                      [
                        install.source == 'vendored' ? 'in Wharf' : 'found on this machine',
                        if (!install.servable) 'command line only — cannot serve requests',
                        install.dir,
                      ].join(' · '),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    secondary: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        IconButton(
                          tooltip: 'Open ${install.dir}',
                          icon: const Icon(Icons.folder_open, size: 18),
                          onPressed: () => daemon.open(openFolder, install.dir),
                        ),
                        _RemovePhpButton(daemon: daemon, install: install),
                      ],
                    ),
                  ),
              ],
            ),
          ),
        if (php.hidden.isNotEmpty) ...[
          const SizedBox(height: 8),
          Padding(
            padding: const EdgeInsets.fromLTRB(24, 8, 24, 0),
            child: Text('Hidden', style: Theme.of(context).textTheme.titleSmall),
          ),
          for (final dir in php.hidden)
            ListTile(
              title: Text(dir, maxLines: 1, overflow: TextOverflow.ellipsis),
              trailing: Tooltip(
                message: 'Show $dir in the picker again',
                child: TextButton(
                  onPressed: () => daemon.unhidePhp(dir),
                  child: const Text('Show'),
                ),
              ),
            ),
        ],
        if (php.downloadable.isNotEmpty) ...[
          const SizedBox(height: 8),
          Padding(
            padding: const EdgeInsets.fromLTRB(24, 8, 24, 0),
            child: Text('Download', style: Theme.of(context).textTheme.titleSmall),
          ),
          for (final download in php.downloadable)
            ListTile(
              title: Wrap(
                spacing: 10,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(
                    'PHP ${download.fullVersion.isEmpty ? download.version : download.fullVersion}',
                  ),
                  _SupportBadge(download.status),
                ],
              ),
              trailing: php.downloading.contains(download.version)
                  ? const Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        ),
                        SizedBox(width: 10),
                        Text('Downloading…'),
                      ],
                    )
                  : Tooltip(
                      message: 'Download PHP ${download.version}',
                      child: TextButton(
                        onPressed: () => daemon.installPhp(download.version),
                        child: const Text('Download'),
                      ),
                    ),
            ),
        ],
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 8, 12, 0),
          child: Row(
            children: [
              TextButton(onPressed: daemon.rescanPhp, child: const Text('Re-scan')),
              IconButton(
                tooltip: 'Open ${php.dir}',
                icon: const Icon(Icons.folder_open, size: 18),
                onPressed: php.dir.isEmpty ? null : () => daemon.open(openFolder, php.dir),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

/// Removes a PHP version Wharf downloaded, once the user has confirmed, or
/// hides one found on the machine — Wharf never deletes a PHP it did not put
/// there (features/php-runtime.feature).
class _RemovePhpButton extends StatelessWidget {
  const _RemovePhpButton({required this.daemon, required this.install});

  final Daemon daemon;
  final PhpInstall install;

  @override
  Widget build(BuildContext context) {
    final name = 'PHP ${install.fullVersion.isEmpty ? install.version : install.fullVersion}';
    // INFO: Disabled with the daemon's reason as its tooltip, so the user learns
    // what to change before clicking (php-runtime.feature, "The picker says
    // why a PHP version in use cannot be removed").
    final inUse = daemon.state.services.php.inUse[install.version];
    if (inUse != null) {
      return IconButton(
        tooltip: inUse,
        icon: Icon(
          install.source == 'vendored' ? Icons.delete_outline : Icons.visibility_off_outlined,
          size: 18,
        ),
        onPressed: null,
      );
    }
    if (install.source != 'vendored') {
      return IconButton(
        tooltip: 'Hide $name from Wharf',
        icon: const Icon(Icons.visibility_off_outlined, size: 18),
        onPressed: () => daemon.removePhp(install.version),
      );
    }
    return IconButton(
      tooltip: 'Remove $name',
      icon: const Icon(Icons.delete_outline, size: 18),
      onPressed: () async {
        final confirmed = await showDialog<bool>(
          context: context,
          builder: (context) {
            final scheme = Theme.of(context).colorScheme;
            return AlertDialog(
              title: Text('Remove $name?'),
              content: Text('Deletes ${install.dir}. You can download it again at any time.'),
              actions: [
                TextButton(
                  onPressed: () => Navigator.pop(context, false),
                  child: const Text('Cancel'),
                ),
                FilledButton(
                  style: FilledButton.styleFrom(
                    backgroundColor: scheme.error,
                    foregroundColor: scheme.onError,
                  ),
                  onPressed: () => Navigator.pop(context, true),
                  child: const Text('Remove'),
                ),
              ],
            );
          },
        );
        if (confirmed == true) await daemon.removePhp(install.version);
      },
    );
  }
}

/// Patch releases of the PHP versions Wharf downloaded: one switch, and what
/// waits for the next start (features/php-runtime.feature).
class _PhpUpdatesSection extends StatelessWidget {
  const _PhpUpdatesSection({required this.daemon, required this.php});

  final Daemon daemon;
  final Php php;

  @override
  Widget build(BuildContext context) {
    final muted = Theme.of(context).textTheme.bodySmall;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SwitchListTile(
          contentPadding: const EdgeInsets.symmetric(horizontal: 24),
          title: const Text('Update PHP automatically'),
          subtitle: const Text(
            'When Wharf starts, it installs new patch releases of the PHP versions it downloaded, '
            'such as 8.5.2 after 8.5.1. PHP found on this machine is left alone.',
          ),
          value: php.updates,
          onChanged: daemon.state.busy ? null : daemon.setPhpUpdates,
        ),
        for (final ready in php.updatesReady.values)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 24),
            child: Text(
              'PHP $ready is ready and will be used the next time Wharf starts.',
              style: muted,
            ),
          ),
      ],
    );
  }
}

/// PHP's own settings, as a php.ini of Wharf's that every version reads after
/// its own — a file an editor highlights, like custom webserver configs
/// (features/php-settings.feature).
class _PhpSettingsSection extends StatelessWidget {
  const _PhpSettingsSection({required this.daemon, required this.php});

  final Daemon daemon;
  final Php php;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Values here win over each PHP version\'s own php.ini. Saving restarts PHP.',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          const SizedBox(height: 12),
          OutlinedButton.icon(
            onPressed: () => daemon.editPhpSettings(editFile),
            icon: const Icon(Icons.edit_note, size: 18),
            label: const Text('Edit php.ini'),
          ),
        ],
      ),
    );
  }
}

/// The global default PHP for terminals and editors: one switch, and what it
/// changed outside the Wharf folder named where it can be undone by hand
/// (features/php-terminal.feature).
class _PhpTerminalSection extends StatelessWidget {
  const _PhpTerminalSection({required this.daemon, required this.php});

  final Daemon daemon;
  final Php php;

  @override
  Widget build(BuildContext context) {
    final terminal = php.terminal;
    final muted = Theme.of(context).textTheme.bodySmall;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SwitchListTile(
          contentPadding: const EdgeInsets.symmetric(horizontal: 24),
          title: const Text('Use in terminal'),
          subtitle: Text(
            'Terminals and editors run PHP ${php.version} as php, from ${terminal.dir}.',
          ),
          value: terminal.on,
          onChanged: daemon.state.busy ? null : daemon.setPhpTerminal,
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 24),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (terminal.php.isEmpty)
                Text(
                  'PHP ${php.version} is not installed, so the terminal finds no PHP from Wharf '
                  'until it is.',
                  style: muted,
                ),
              if (terminal.on && terminal.places.isNotEmpty) ...[
                const SizedBox(height: 4),
                Text('Added to:', style: muted),
                for (final place in terminal.places) SelectableText(place, style: muted),
                const SizedBox(height: 8),
                Text('A new terminal picks it up.', style: muted),
              ],
            ],
          ),
        ),
      ],
    );
  }
}

/// mkcert and its certificate authority. Nothing here is needed before the
/// first project turns SSL on — the switch sets up what is missing — but a
/// declined trust prompt needs somewhere to be asked again
/// (features/local-ssl.feature, "Trust is declined").
class _SslSection extends StatelessWidget {
  const _SslSection({required this.daemon, required this.ssl});

  final Daemon daemon;
  final SslStatus ssl;

  @override
  Widget build(BuildContext context) {
    final busy = daemon.state.busy;
    return Column(
      children: [
        _StatusTile(
          ok: ssl.installed,
          title: 'mkcert',
          subtitle: ssl.installed
              ? 'Installed — makes each project\'s certificate'
              : 'Installed the first time a project turns SSL on',
        ),
        _StatusTile(
          ok: ssl.trusted,
          title: 'Certificate authority',
          subtitle: ssl.trusted
              ? 'Trusted — browsers accept Wharf\'s certificates'
              : 'Not trusted — browsers warn until it is',
          // INFO: Trusting installs mkcert first if it is missing, so this is the
          // one action the page needs.
          action: ssl.trusted
              ? (ssl.caRoot.isEmpty
                    ? null
                    : IconButton(
                        tooltip: 'Open certificate authority folder',
                        icon: const Icon(Icons.folder_open, size: 18),
                        onPressed: () => daemon.open(openFolder, ssl.caRoot),
                      ))
              : FilledButton(
                  onPressed: busy ? null : daemon.setupSsl,
                  child: const Text('Trust certificates'),
                ),
        ),
      ],
    );
  }
}

/// One thing that is set up or not. The words say which; the mark beside
/// them only repeats it.
class _StatusTile extends StatelessWidget {
  const _StatusTile({required this.ok, required this.title, required this.subtitle, this.action});

  final bool ok;
  final String title;
  final String subtitle;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final c = WharfColors.of(context);
    return ListTile(
      leading: Icon(
        ok ? Icons.check_circle : Icons.radio_button_unchecked,
        size: 20,
        color: ok ? c.running : c.idle,
      ),
      title: Text(title),
      subtitle: Text(subtitle),
      trailing: action,
    );
  }
}

/// How well supported a version still is — the reason to pick one over
/// another. A coloured mark beside plain text: the words carry the meaning,
/// the colour only reinforces it, and small coloured text would fail contrast.
class _SupportBadge extends StatelessWidget {
  const _SupportBadge(this.status);
  final String status;

  @override
  Widget build(BuildContext context) {
    final c = WharfColors.of(context);
    final (label, color) = switch (status) {
      'active' => ('active support', c.running),
      'security' => ('security fixes only', c.busy),
      'eol' => ('end of life', c.failed),
      'unreleased' => ('not released yet', c.idle),
      _ => ('unrecognised version', c.idle),
    };
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          width: 7,
          height: 7,
          decoration: BoxDecoration(color: color, shape: BoxShape.circle),
        ),
        const SizedBox(width: 6),
        Flexible(child: Text(label, style: Theme.of(context).textTheme.bodySmall)),
      ],
    );
  }
}

class _SectionHeader extends StatelessWidget {
  const _SectionHeader(this.title);
  final String title;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(24, 16, 24, 8),
    child: Semantics(
      header: true,
      child: Text(title, style: Theme.of(context).textTheme.titleMedium),
    ),
  );
}

/// Starting over, behind a warning that says in plain words what goes and
/// what stays (features/settings.feature, "Reset asks first").
class _ResetSection extends StatelessWidget {
  const _ResetSection({required this.daemon});
  final Daemon daemon;

  @override
  Widget build(BuildContext context) {
    final muted = Theme.of(context).textTheme.bodySmall;
    final error = Theme.of(context).colorScheme.error;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Deletes all settings and forgets every project. Project folders, '
            'downloaded PHP versions and webservers are kept.',
            style: muted,
          ),
          const SizedBox(height: 12),
          OutlinedButton(
            style: OutlinedButton.styleFrom(
              foregroundColor: error,
              side: BorderSide(color: error),
            ),
            onPressed: () => _confirmReset(context, daemon),
            child: const Text('Reset Wharf…'),
          ),
        ],
      ),
    );
  }
}

/// Resets once the user has read what goes and what stays. The folders in
/// www/ are the user's own work: they go only when the box is ticked, and
/// then every one of them is named first.
Future<void> _confirmReset(BuildContext context, Daemon daemon) async {
  final state = daemon.state;
  final inWww = [
    for (final p in state.projects)
      if (!p.linked) p.name,
    ...state.unregistered,
  ];
  final elsewhere = [
    for (final p in state.projects)
      if (p.linked) p,
  ];
  var deleteProjects = false;
  final confirmed = await showDialog<bool>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, setState) {
        final theme = Theme.of(context);
        final muted = theme.textTheme.bodySmall;
        final heading = theme.textTheme.titleSmall;
        return AlertDialog(
          title: const Text('Reset Wharf?'),
          content: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 480),
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('Everything stops, and Wharf starts over as on its first start.'),
                  const SizedBox(height: 16),
                  Text('Deleted', style: heading),
                  const SizedBox(height: 4),
                  const Text('•  Your settings, custom webserver configs and php.ini'),
                  const Text('•  Certificates, generated files and logs'),
                  Text('In ${state.config}', style: muted),
                  const SizedBox(height: 16),
                  Text('Kept', style: heading),
                  const SizedBox(height: 4),
                  const Text('•  Downloaded PHP versions and webservers'),
                  if (!deleteProjects && inWww.isNotEmpty)
                    Text(
                      '•  Your project folders in ${state.www} — Wharf forgets them, the files stay',
                    ),
                  for (final p in elsewhere)
                    Text('•  ${p.name}  (${p.dir}) — Wharf forgets it, the files stay'),
                  if (inWww.isNotEmpty) ...[
                    const SizedBox(height: 12),
                    CheckboxListTile(
                      contentPadding: EdgeInsets.zero,
                      controlAffinity: ListTileControlAffinity.leading,
                      value: deleteProjects,
                      onChanged: (v) => setState(() => deleteProjects = v ?? false),
                      title: const Text('Also delete the projects in www/'),
                    ),
                    if (deleteProjects) ...[
                      Text(
                        'These folders in ${state.www} are deleted, with everything in them:',
                        style: heading?.copyWith(color: theme.colorScheme.error),
                      ),
                      const SizedBox(height: 4),
                      for (final name in inWww) Text('•  $name'),
                    ],
                  ],
                  const SizedBox(height: 16),
                  Text('No password is needed.', style: muted),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('Cancel')),
            FilledButton(
              style: FilledButton.styleFrom(
                backgroundColor: theme.colorScheme.error,
                foregroundColor: theme.colorScheme.onError,
              ),
              onPressed: () => Navigator.pop(context, true),
              child: Text(
                deleteProjects
                    ? 'Delete ${inWww.length} ${inWww.length == 1 ? 'folder' : 'folders'} and reset'
                    : 'Reset',
              ),
            ),
          ],
        );
      },
    ),
  );
  if (confirmed == true) await daemon.reset(deleteProjects: deleteProjects);
}
