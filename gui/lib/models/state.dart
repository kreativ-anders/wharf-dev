/// The snapshot the daemon publishes. The tray menu and the main window render
/// the same object, so they cannot disagree about what is running
/// (features/tray-actions.feature, "Opening the main window").
class WharfState {
  const WharfState({
    required this.root,
    required this.www,
    required this.config,
    required this.domain,
    required this.services,
    required this.projects,
    required this.unregistered,
    required this.ssl,
    required this.busy,
    this.appearance = 'system',
    this.browser = Browser.systemDefault,
    this.browsers = const [],
    this.version = '',
    this.configTemplates = const [],
    this.network = Network.empty,
    this.update = WharfUpdate.empty,
  });

  final String root;

  /// The running Wharf's version, as wharfd was built; empty while no daemon
  /// has answered (features/settings.feature).
  final String version;

  /// 'system', 'light' or 'dark' — a setting in wharf.json like any other
  /// (features/settings.feature).
  final String appearance;

  /// The app every "Open" starts a project in (features/settings.feature).
  final Browser browser;

  /// The installed browsers General offers, as the OS lists them.
  final List<Browser> browsers;

  /// Where projects go by default, and the config folder — both of which the
  /// GUI offers to open (features/project-folders.feature).
  final String www;
  final String config;
  final String domain;
  final Services services;
  final List<Project> projects;

  /// Folders sitting in www/ that are not projects yet — "drop a folder in
  /// www/" made visible.
  final List<String> unregistered;

  /// Whether mkcert is installed and its authority trusted
  /// (features/local-ssl.feature).
  final SslStatus ssl;
  final bool busy;

  /// Every config template, Wharf's own first (features/config-templates.feature).
  final List<ConfigTemplate> configTemplates;

  /// Sharing on the local network (features/sharing.feature).
  final Network network;

  /// What "Check for updates" last found (features/settings.feature).
  final WharfUpdate update;

  static const empty = WharfState(
    root: '',
    www: '',
    config: '',
    domain: 'localhost',
    services: Services.empty,
    projects: [],
    unregistered: [],
    ssl: SslStatus.empty,
    busy: false,
  );

  bool get anyRunning => projects.any((p) => p.isRunning) || services.webserver.isRunning;

  factory WharfState.fromJson(Map<String, dynamic> json) => WharfState(
    root: json['root'] as String? ?? '',
    version: json['version'] as String? ?? '',
    appearance: json['appearance'] as String? ?? 'system',
    browser: Browser.fromJson(json['browser'] as Map<String, dynamic>? ?? const {}),
    browsers: [
      for (final b in json['browsers'] as List<dynamic>? ?? const [])
        Browser.fromJson(b as Map<String, dynamic>),
    ],
    www: json['www'] as String? ?? '',
    config: json['config'] as String? ?? '',
    domain: json['domain'] as String? ?? 'localhost',
    services: Services.fromJson(json['services'] as Map<String, dynamic>? ?? const {}),
    projects: (json['projects'] as List<dynamic>? ?? const [])
        .map((e) => Project.fromJson(e as Map<String, dynamic>))
        .toList(),
    unregistered: (json['unregistered'] as List<dynamic>? ?? const [])
        .map((e) => e as String)
        .toList(),
    ssl: SslStatus.fromJson(json['ssl'] as Map<String, dynamic>? ?? const {}),
    busy: json['busy'] as bool? ?? false,
    configTemplates: (json['config_templates'] as List<dynamic>? ?? const [])
        .map((e) => ConfigTemplate.fromJson(e as Map<String, dynamic>))
        .toList(),
    network: Network.fromJson(json['network'] as Map<String, dynamic>? ?? const {}),
    update: WharfUpdate.fromJson(json['update'] as Map<String, dynamic>? ?? const {}),
  );
}

/// The browser chosen in General. An empty [path] is the system's
/// default browser; [found] is false once the chosen app is gone, and projects
/// then open in the default (features/settings.feature, "A chosen browser that
/// is gone falls back to the default").
class Browser {
  const Browser({this.name = '', this.path = '', this.found = false});

  final String name;
  final String path;
  final bool found;

  static const systemDefault = Browser();

  bool get isSystemDefault => path.isEmpty;

  factory Browser.fromJson(Map<String, dynamic> json) => Browser(
    name: json['name'] as String? ?? '',
    path: json['path'] as String? ?? '',
    found: json['found'] as bool? ?? false,
  );
}

/// What "Check for updates" last found; nothing until the user asks
/// (features/settings.feature, "Checking for updates on request").
class WharfUpdate {
  const WharfUpdate({
    this.checked = false,
    this.latest = '',
    this.newer = false,
    this.file = '',
    this.page = '',
    this.saveAs = '',
    this.checking = false,
    this.downloading = false,
    this.progress = 0,
  });

  /// True once a lookup has answered since the daemon started.
  final bool checked;

  /// The newest release's version, and whether it is newer than this one —
  /// the daemon compares, so the window and the daemon cannot disagree.
  final String latest;
  final bool newer;

  /// The release's file for this system, checked against its SHA256SUMS;
  /// empty when there is none, and [page] is offered instead.
  final String file;
  final String page;

  /// The name [file] is proposed to be saved under, its version included.
  final String saveAs;

  final bool checking;
  final bool downloading;

  /// The percent downloaded; 0 while the size is unknown.
  final int progress;

  static const empty = WharfUpdate();

  factory WharfUpdate.fromJson(Map<String, dynamic> json) => WharfUpdate(
    checked: json['checked'] as bool? ?? false,
    latest: json['latest'] as String? ?? '',
    newer: json['newer'] as bool? ?? false,
    file: json['file'] as String? ?? '',
    page: json['page'] as String? ?? '',
    checking: json['checking'] as bool? ?? false,
    downloading: json['downloading'] as bool? ?? false,
    saveAs: json['save_as'] as String? ?? '',
    progress: json['progress'] as int? ?? 0,
  );
}

/// This machine on the local network, as sharing shows it
/// (features/sharing.feature).
class Network {
  const Network({this.address = '', this.certificate, this.certificateUrl = ''});

  /// This machine's address there; empty before anything was shared.
  final String address;

  /// Wharf's network certificate authority, while a project is shared over
  /// HTTPS; [certificateUrl] is where a phone downloads it.
  final NetworkCertificate? certificate;
  final String certificateUrl;

  static const empty = Network();

  factory Network.fromJson(Map<String, dynamic> json) {
    final cert = json['certificate'] as Map<String, dynamic>?;
    return Network(
      address: json['address'] as String? ?? '',
      certificate: cert == null ? null : NetworkCertificate.fromJson(cert),
      certificateUrl: json['certificate_url'] as String? ?? '',
    );
  }
}

/// The network certificate authority a phone installs.
class NetworkCertificate {
  const NetworkCertificate({required this.fingerprint, required this.expires, required this.file});

  /// SHA-256, as pairs of hex digits — what the phone shows before
  /// installing it.
  final String fingerprint;
  final DateTime? expires;

  /// The certificate on this machine, for sending it another way.
  final String file;

  factory NetworkCertificate.fromJson(Map<String, dynamic> json) => NetworkCertificate(
    fingerprint: json['fingerprint'] as String? ?? '',
    expires: DateTime.tryParse(json['expires'] as String? ?? ''),
    file: json['file'] as String? ?? '',
  );
}

/// The webserver rules one kind of project needs, for nginx and Apache
/// (features/config-templates.feature).
class ConfigTemplate {
  const ConfigTemplate({
    required this.id,
    required this.name,
    this.builtin = false,
    this.changed = false,
    this.projects = const [],
  });

  final String id;
  final String name;

  /// Wharf's own; [changed] once the user saved a change to one.
  final bool builtin;
  final bool changed;

  /// The projects that use it.
  final List<String> projects;

  factory ConfigTemplate.fromJson(Map<String, dynamic> json) => ConfigTemplate(
    id: json['id'] as String? ?? '',
    name: json['name'] as String? ?? '',
    builtin: json['builtin'] as bool? ?? false,
    changed: json['changed'] as bool? ?? false,
    projects: (json['projects'] as List<dynamic>? ?? const []).map((e) => e as String).toList(),
  );
}

/// SSL as a whole: neither part is needed to turn SSL on, because the switch
/// sets up whatever is missing.
class SslStatus {
  const SslStatus({required this.installed, required this.trusted, required this.caRoot});

  final bool installed;

  /// Browsers accept Wharf's certificates without a warning.
  final bool trusted;
  final String caRoot;

  static const empty = SslStatus(installed: false, trusted: false, caRoot: '');

  factory SslStatus.fromJson(Map<String, dynamic> json) => SslStatus(
    installed: json['installed'] as bool? ?? false,
    trusted: json['trusted'] as bool? ?? false,
    caRoot: json['ca_root'] as String? ?? '',
  );
}

/// Only Webserver and PHP exist in v1: database and mail are roadmap and are
/// not surfaced at all (features/settings.feature).
class Services {
  const Services({required this.webserver, required this.php});

  final Webserver webserver;
  final Php php;

  static const empty = Services(webserver: Webserver.empty, php: Php.empty);

  factory Services.fromJson(Map<String, dynamic> json) => Services(
    webserver: Webserver.fromJson(json['webserver'] as Map<String, dynamic>? ?? const {}),
    php: Php.fromJson(json['php'] as Map<String, dynamic>? ?? const {}),
  );
}

class Webserver {
  const Webserver({
    required this.active,
    required this.available,
    required this.state,
    required this.switching,
    required this.error,
    this.servers = const [],
  });

  final String active;
  final List<String> available;
  final String state;

  /// True while a swap is in flight, which the GUI shows as "switching…"
  /// (features/service-management.feature, "Port conflict on switch").
  final bool switching;
  final String error;

  /// Each available webserver: installed or not, and what it serves
  /// (features/settings.feature).
  final List<Server> servers;

  static const empty = Webserver(
    active: '',
    available: [],
    state: 'stopped',
    switching: false,
    error: '',
  );

  bool get isRunning => state == 'running';

  factory Webserver.fromJson(Map<String, dynamic> json) => Webserver(
    active: json['active'] as String? ?? '',
    available: (json['available'] as List<dynamic>? ?? const []).map((e) => e as String).toList(),
    state: json['state'] as String? ?? 'stopped',
    switching: json['switching'] as bool? ?? false,
    error: json['error'] as String? ?? '',
    servers: (json['servers'] as List<dynamic>? ?? const [])
        .map((e) => Server.fromJson(e as Map<String, dynamic>))
        .toList(),
  );
}

class Server {
  const Server({
    required this.name,
    required this.installed,
    required this.binary,
    required this.projects,
    this.version = '',
    this.source = '',
    this.installable = false,
    this.installHint = '',
    this.installing = false,
  });

  final String name;
  final bool installed;

  /// The copy in use, or where Wharf's own copy would go.
  final String binary;
  final List<String> projects;
  final String version;

  /// 'wharf', 'homebrew' or 'system'.
  final String source;

  /// Whether Wharf can install it here, and what it will do — or, when it
  /// cannot, what the user can do (features/webserver-install.feature).
  final bool installable;
  final String installHint;
  final bool installing;

  factory Server.fromJson(Map<String, dynamic> json) {
    final install = json['install'] as Map<String, dynamic>? ?? const {};
    return Server(
      name: json['name'] as String? ?? '',
      installed: json['installed'] as bool? ?? false,
      binary: json['binary'] as String? ?? '',
      projects: (json['projects'] as List<dynamic>? ?? const []).map((e) => e as String).toList(),
      version: json['version'] as String? ?? '',
      source: json['source'] as String? ?? '',
      installable: install['installable'] as bool? ?? false,
      installHint: install['hint'] as String? ?? '',
      installing: json['installing'] as bool? ?? false,
    );
  }
}

class Php {
  const Php({
    required this.version,
    required this.available,
    required this.installs,
    required this.recommended,
    required this.status,
    this.dir = '',
    this.downloadable = const [],
    this.downloading = const [],
    this.hidden = const [],
    this.inUse = const {},
    this.settings = '',
    this.settingsExist = false,
    this.terminal = PhpTerminal.off,
    this.updates = true,
    this.updatesReady = const {},
  });

  final String version;
  final List<String> available;

  /// Every PHP found on this machine, for the version picker
  /// (features/php-runtime.feature).
  final List<PhpInstall> installs;

  /// The newest version in active support — what a first run selects when
  /// nothing is installed.
  final String recommended;

  /// Support status of the selected version.
  final String status;

  /// bin/php, where downloads go.
  final String dir;

  /// Supported versions not installed yet, and those being downloaded now
  /// (features/php-runtime.feature).
  final List<PhpDownload> downloadable;
  final List<String> downloading;

  /// Folders of PHP installs found on the machine that the user hid; each
  /// can be shown again (features/php-runtime.feature).
  final List<String> hidden;

  /// What uses each installed version that cannot be removed or hidden, in
  /// the words the daemon would refuse with (features/php-runtime.feature).
  final Map<String, String> inUse;

  /// config/php.ini, the user's own PHP settings, and whether it exists yet
  /// (features/php-settings.feature).
  final String settings;
  final bool settingsExist;

  /// "Use in terminal" (features/php-terminal.feature).
  final PhpTerminal terminal;

  /// "Update PHP automatically", and the patch release waiting for Wharf's
  /// next start, by version (features/php-runtime.feature).
  final bool updates;
  final Map<String, String> updatesReady;

  static const empty = Php(
    version: '',
    available: [],
    installs: [],
    recommended: '',
    status: 'unknown',
  );

  factory Php.fromJson(Map<String, dynamic> json) => Php(
    version: json['version'] as String? ?? '',
    available: (json['available'] as List<dynamic>? ?? const []).map((e) => e as String).toList(),
    installs: (json['installs'] as List<dynamic>? ?? const [])
        .map((e) => PhpInstall.fromJson(e as Map<String, dynamic>))
        .toList(),
    recommended: json['recommended'] as String? ?? '',
    status: json['status'] as String? ?? 'unknown',
    dir: json['dir'] as String? ?? '',
    downloadable: (json['downloadable'] as List<dynamic>? ?? const [])
        .map((e) => PhpDownload.fromJson(e as Map<String, dynamic>))
        .toList(),
    downloading: (json['downloading'] as List<dynamic>? ?? const [])
        .map((e) => e as String)
        .toList(),
    hidden: (json['hidden'] as List<dynamic>? ?? const []).map((e) => e as String).toList(),
    inUse: (json['in_use'] as Map<String, dynamic>? ?? const {}).map(
      (k, v) => MapEntry(k, v as String),
    ),
    settings: json['settings'] as String? ?? '',
    settingsExist: json['settings_exist'] as bool? ?? false,
    terminal: json['terminal'] is Map<String, dynamic>
        ? PhpTerminal.fromJson(json['terminal'] as Map<String, dynamic>)
        : PhpTerminal.off,
    updates: json['updates'] as bool? ?? true,
    updatesReady: (json['updates_ready'] as Map<String, dynamic>? ?? const {}).map(
      (k, v) => MapEntry(k, v as String),
    ),
  );

  /// Whether the selected version is actually present on the machine.
  bool get selectedIsInstalled => installs.any((i) => i.version == version && i.servable);
}

/// Whether bin/path — whose php runs the global default version — is on the
/// user's PATH, and where that was written (features/php-terminal.feature).
class PhpTerminal {
  const PhpTerminal({required this.on, this.dir = '', this.php = '', this.places = const []});

  final bool on;

  /// bin/path, and the binary its php runs; empty while the global default
  /// version is not installed.
  final String dir;
  final String php;

  /// Shell startup files, or the user environment on Windows.
  final List<String> places;

  static const off = PhpTerminal(on: false);

  factory PhpTerminal.fromJson(Map<String, dynamic> json) => PhpTerminal(
    on: json['on'] as bool? ?? false,
    dir: json['dir'] as String? ?? '',
    php: json['php'] as String? ?? '',
    places: (json['places'] as List<dynamic>? ?? const []).map((e) => e as String).toList(),
  );
}

/// A version the picker offers to download.
class PhpDownload {
  const PhpDownload({required this.version, required this.status, this.fullVersion = ''});
  final String version;
  final String status;

  /// The release a download would fetch, e.g. "8.5.1"; empty until the
  /// daemon has looked it up (features/php-runtime.feature).
  final String fullVersion;

  factory PhpDownload.fromJson(Map<String, dynamic> json) => PhpDownload(
    version: json['version'] as String? ?? '',
    status: json['status'] as String? ?? 'unknown',
    fullVersion: json['full_version'] as String? ?? '',
  );
}

/// One PHP installation found on this machine.
class PhpInstall {
  const PhpInstall({
    required this.version,
    required this.fullVersion,
    required this.dir,
    required this.fastcgi,
    required this.source,
    required this.status,
  });

  final String version;
  final String fullVersion;
  final String dir;
  final String fastcgi;

  /// 'vendored' for a build under bin/php/, 'system' for one the tool adopted.
  final String source;

  /// 'active', 'security', 'eol', 'unreleased' or 'unknown'.
  final String status;

  /// A CLI-only build cannot serve requests: nginx needs FastCGI.
  bool get servable => fastcgi.isNotEmpty;

  factory PhpInstall.fromJson(Map<String, dynamic> json) => PhpInstall(
    version: json['version'] as String? ?? '',
    fullVersion: json['full_version'] as String? ?? '',
    dir: json['dir'] as String? ?? '',
    fastcgi: json['fastcgi'] as String? ?? '',
    source: json['source'] as String? ?? '',
    status: json['status'] as String? ?? 'unknown',
  );
}

/// Something the user can do to a project from its row or the tray.
enum ProjectAction {
  start('Start'),
  stop('Stop'),
  restart('Restart');

  const ProjectAction(this.label);
  final String label;
}

/// One row in the project list: name, status, URL. Nothing else is shown by
/// default (dev/design-principles.md §2).
class Project {
  const Project({
    required this.name,
    required this.state,
    required this.url,
    required this.webserver,
    required this.webserverOverride,
    required this.phpVersion,
    required this.phpOverride,
    required this.ssl,
    required this.port,
    required this.error,
    this.dir = '',
    this.linked = false,
    this.logDir = '',
    this.customConfig = const CustomConfig(webserver: '', path: '', exists: false),
    this.template = '',
    this.webserverVersion = '',
    this.phpFullVersion = '',
    this.shared = false,
    this.shareUrl = '',
  });

  final String name;
  final String state;

  /// `<name>.localhost`, with no port whichever webserver serves the project
  /// (features/pretty-urls.feature).
  final String url;

  final String webserver;
  final String? webserverOverride;
  final String phpVersion;
  final String? phpOverride;

  /// What the serving binaries reported, e.g. "1.27.3" and "8.3.14"; empty
  /// when one did not say (features/app-configuration.feature, "A running
  /// project shows what serves it").
  final String webserverVersion;
  final String phpFullVersion;

  /// "nginx 1.27.3 · PHP 8.3.14", falling back to the configured version
  /// where a binary did not report its own.
  String get servedBy {
    final server = webserverVersion.isEmpty ? webserver : '$webserver $webserverVersion';
    final php = phpFullVersion.isEmpty ? phpVersion : phpFullVersion;
    return '$server · PHP $php';
  }

  final bool ssl;
  final int port;
  final String error;

  /// The project's folder; [linked] when it is not in www/.
  final String dir;
  final bool linked;

  /// The project's own log folder (features/project-logs.feature).
  final String logDir;

  /// The project's custom config for the webserver serving it; the other
  /// webserver's is never offered (features/app-configuration.feature).
  final CustomConfig customConfig;

  /// The id of the project's config template; empty for none
  /// (features/config-templates.feature).
  final String template;

  /// Shared on the local network, reached from a phone at [shareUrl]
  /// (features/sharing.feature).
  final bool shared;
  final String shareUrl;

  bool get isRunning => state == 'running';
  bool get isBusy => state == 'starting' || state == 'stopping';
  bool get hasFailed => state == 'failed';
  bool get hasOverrides => webserverOverride != null || phpOverride != null || ssl;

  /// What the project offers to do next. The row and the tray submenu both
  /// read this, so they offer the same actions (features/tray-actions.feature,
  /// "Every project offers the actions that fit its state"). A project on its
  /// way up or down offers nothing until it gets there.
  List<ProjectAction> get actions {
    if (isBusy) return const [];
    if (isRunning) return const [ProjectAction.stop, ProjectAction.restart];
    if (hasFailed) return const [ProjectAction.start, ProjectAction.restart];
    return const [ProjectAction.start];
  }

  factory Project.fromJson(Map<String, dynamic> json) => Project(
    name: json['name'] as String? ?? '',
    state: json['state'] as String? ?? 'stopped',
    url: json['url'] as String? ?? '',
    webserver: json['webserver'] as String? ?? '',
    webserverOverride: json['webserver_override'] as String?,
    phpVersion: json['php_version'] as String? ?? '',
    phpOverride: json['php_override'] as String?,
    webserverVersion: json['webserver_version'] as String? ?? '',
    phpFullVersion: json['php_full_version'] as String? ?? '',
    ssl: json['ssl'] as bool? ?? false,
    port: json['port'] as int? ?? 0,
    error: json['error'] as String? ?? '',
    dir: json['dir'] as String? ?? '',
    linked: json['linked'] as bool? ?? false,
    logDir: json['log_dir'] as String? ?? '',
    customConfig: CustomConfig.fromJson(json['custom_config'] as Map<String, dynamic>? ?? const {}),
    template: json['template'] as String? ?? '',
    shared: json['shared'] as bool? ?? false,
    shareUrl: json['share_url'] as String? ?? '',
  );
}

/// A project's own rules for one webserver, used instead of its config
/// template.
class CustomConfig {
  const CustomConfig({required this.webserver, required this.path, required this.exists});

  final String webserver;
  final String path;
  final bool exists;

  factory CustomConfig.fromJson(Map<String, dynamic> json) => CustomConfig(
    webserver: json['webserver'] as String? ?? '',
    path: json['path'] as String? ?? '',
    exists: json['exists'] as bool? ?? false,
  );
}

/// A project's custom config as the editor opens it: its rules, or — while
/// [exists] is false — its config template's to start from.
class CustomConfigRules {
  const CustomConfigRules({required this.webserver, required this.content, required this.exists});

  final String webserver;
  final String content;
  final bool exists;

  factory CustomConfigRules.fromJson(Map<String, dynamic> json) => CustomConfigRules(
    webserver: json['webserver'] as String? ?? '',
    content: json['content'] as String? ?? '',
    exists: json['exists'] as bool? ?? false,
  );
}

/// What "Add project…" proposes for a chosen folder, before anything is
/// registered (features/project-folders.feature) — a contract with
/// core.Proposal.
class FolderProposal {
  const FolderProposal({
    required this.path,
    required this.name,
    this.fixed = false,
    this.template = '',
    this.project = '',
  });

  final String path;

  /// The project name made from the folder's.
  final String name;

  /// True for a folder in www/: its name is the folder's and cannot change.
  final bool fixed;

  /// The config template detected in the folder; empty for none.
  final String template;

  /// The project this folder already is; empty while it is none.
  final String project;

  factory FolderProposal.fromJson(Map<String, dynamic> json) => FolderProposal(
    path: json['path'] as String? ?? '',
    name: json['name'] as String? ?? '',
    fixed: json['fixed'] as bool? ?? false,
    template: json['template'] as String? ?? '',
    project: json['project'] as String? ?? '',
  );
}
