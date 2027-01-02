# Architecture

## 1. Goal

A native, GUI-first local development environment manager for Windows,
macOS and Linux. No Docker, no VM layer, no container runtime dependency.
Single tray-resident application; one-click service and project control.

## 2. Non-goals (v1)

- No team-shared/reproducible environment guarantee (that is DDEV's domain,
  not this tool's — see trade-off discussion in project history).
- No Explorer/Finder/Nautilus context-menu integration (three independent,
  non-abstractable platform APIs — deferred, tray menu covers the same use
  case for v1).
- No multi-runtime support beyond PHP (Node/Go/Python are `@roadmap`).
- No DNS resolver of its own (dnsmasq, `/etc/resolver`). Projects are
  `<name>.localhost`, which the OS and every browser resolve to loopback
  themselves (RFC 6761) — a wildcard with nothing to install. *Changed from
  the first plan*, which wrote one hosts-file line per project under a
  made-up `.wharf` TLD: on macOS 26 the system resolver (mDNSResponder)
  answers made-up TLDs with a cached "No Such Record" and lost track of the
  hosts file after Wharf wrote to it, so Safari could not find projects that
  curl reached. `.test` fails the same way; `.localhost` does not depend on
  the hosts file at all, and adding a project no longer asks for a password.
  No released build ever wrote a `.wharf` line, so Wharf has no code that
  cleans them up and never touches the hosts file at all.
- Chained webservers only as a front door, never for load. *Changed from the
  first plan*, which ruled chaining out and gave a project on the other
  webserver its own port — so its URL carried one (`legacy-app.wharf:8081`),
  unlike every other project's. Now the active webserver owns ports 80 and
  443 and forwards such a project, by name, to its own instance on a loopback
  port (§4c). The production reasons for chaining still do not apply; the
  reason here is one URL shape for every project.

## 3. Components

| Component | Responsibility | Technology |
|---|---|---|
| GUI | Tray icon, project list, settings, one-click actions | Flutter (desktop target) |
| Core daemon | Process orchestration, config state, elevation adapter | Go, single cross-compiled binary |
| IPC | GUI ↔ daemon transport | Unix domain socket on macOS/Linux; loopback TCP + token on Windows (see §4a) |
| Service registry | Which services exist, which is active, per-project overrides | Single config file (JSON/TOML) read by daemon, watched for changes |
| Elevation adapter | One of the three platform-branching code paths; process trees and the terminal PATH are the others (§4) | 3 thin implementations behind one interface (see §4) |
| Runtime binaries | PHP (v1); Nginx/Apache; mkcert; roadmap: Node, Go, Python, MySQL, PostgreSQL, Mailpit | Per-OS portable builds under `bin/` — see §4b |

## 4. Cross-OS strategy: one code path, minimal branching

Every design decision favours identical behaviour across OS over the most
"elegant" per-platform solution:

- **Pretty URLs** — `<name>.localhost` everywhere, resolved to loopback by
  the OS or the browser itself; nothing is written anywhere, and the hosts
  file is never read or written.
- **Elevation** — one interface with three functions, and the only password
  prompts Wharf has. `TrustAuthority(mkcert, caRoot)` trusts mkcert's local
  certificate authority (`features/local-ssl.feature`: without it every
  browser warns). On Windows and Linux mkcert does it with administrator
  rights and writes to the system trust store. On macOS the daemon runs
  `security add-trusted-cert` as the user, into the user's trust settings,
  and macOS asks for the password itself: an `osascript with administrator
  privileges` run cannot show the confirmation macOS demands for a trust
  change, so the change was refused after the password had been typed
  (issue #19). The trust then belongs to the macOS account, like the
  authority itself. `RequestElevatedRun(program, args, env)` installs
  Apache with a Linux package manager (§4b). `AllowLowPorts()` lets the
  front door take ports 80 and 443 (§4c); it prompts on Linux only, and
  only while the limit is still 1024. Three small adapters behind them (UAC /
  `security` and `osascript with administrator privileges` / `pkexec`) are
  one of the platform-specific surfaces of the codebase; process trees and
  the terminal PATH are the others (below).
  What gets those rights is never looked up on the PATH, where anything running
  as the user can put a program of the same name: `pkexec`, `cmd.exe` and
  PowerShell are started from the system's own folders, and `mkcert` is always
  the pinned download, checked again right before. A `mkcert` the user
  installed still makes certificates; if the authority needs trusting, Wharf
  downloads its own for that.
- **Files only the user may read** — `internal/ownerfile` writes the IPC token
  (§4a) and the network certificate authority's keys (§4d), and narrows the
  key mkcert writes for a project. Windows ignores a mode such as 0600, so
  there it sets an access list for the owner and SYSTEM. `data/log/` is 0700
  on macOS and Linux.
- **IPC** — see §4a. One protocol and one client API across all three OS; the
  socket type differs on Windows only because the GUI's language cannot open a
  unix socket there.
- **Process management** — `os/exec` starts every service the same way on all
  three OS. Stopping one is where they differ: nginx, Apache and php-fpm are a
  master with workers that all hold the listening socket, so the whole tree
  must go. `internal/proctree` is the second platform-specific surface — a
  process group on macOS/Linux, a job object on Windows, which has no process
  groups and does not take children down with their parent. Before it, a stop
  on Windows killed the nginx master and left a worker holding port 80
  (`features/service-management.feature`, "Stopping a webserver stops its
  worker processes too"). It also answers whether a process is alive, which
  the daemon's parent watchdog asks: on Windows an exited process stays
  openable while anything holds a handle to it — the flutter tool, a
  debugger — so "can it be opened" kept the daemon waiting for an app that
  was gone; it must be asked whether the process has exited.
- **PHP in the terminal** — `bin/path` holds a `php` that runs the global
  default version, and "Use in terminal" puts that folder first on PATH
  (`features/php-terminal.feature`). `internal/shellpath` is the third
  platform-specific surface: a symbolic link and a marked block in the shell
  startup files (`.zshrc`, bash's, `.profile`, fish's `conf.d`) on macOS and
  Linux; a `php.cmd` and the `Path` of the user environment on Windows, where
  a symbolic link needs Developer Mode and no shell reads a startup file every
  editor also reads. *Added later*: before it, a terminal or an editor could
  not find the PHP Wharf serves with, because nothing Wharf installs is on
  PATH. It is off until the user turns it on, since it writes outside the
  Wharf folder; it needs no password, because those files and the user
  environment are the user's. Wharf changes them only when the switch changes
  or is on at start. PATH runs the first `php` it finds, so only one Wharf
  folder can be the terminal's: the one switched on (or started with it on)
  last. Turning it on replaces another folder's block; turning it off removes
  only the folder's own, so a second Wharf folder cannot take away the first
  one's. A start line without its end line is refused with the file named,
  never removed up to the end of the file — that deleted the user's own lines.
  Quitting leaves it in place; Reset takes it away. `bin/path` itself is never
  adopted as a PHP install. On Windows `php.cmd` passes its arguments through
  cmd, which re-reads `&` and `|` in an argument a program did not quote for
  it, and Ctrl+C asks "Terminate batch job"; a `php.exe` shim of Wharf's own
  would remove both, once packaging can ship one. Editors started from the Dock on macOS see it only if they ask
  a login shell for PATH, as VS Code does.
- **SSL** — `mkcert`, already cross-platform, used unmodified. A project
  shared on the network is served over HTTPS with a certificate from
  Wharf's own network certificate authority instead (§4d), made with Go's
  `crypto/x509`: nothing to install, the same on every OS.
- **Distribution shell** — a portable root folder (`bin/`, `www/`, `config/`)
  is the shared internal model; only the outer package format differs
  (installer / DMG / AppImage), never the content or config format.

**Deliberately not unified** (documented, not solved): elevation-prompt UX
per OS, outer package format, Linux system-tray availability (GNOME
requires an extension; KDE/Xfce work natively), and what outlives a daemon that
is killed outright. On Windows its services die with it, because the job
holding each one closes with the daemon's handle; macOS and Linux have no
equivalent, so a force-killed daemon can leave a webserver behind.

## 4c. The front door

One webserver process serves every project on ports 80 and 443 — the active
one. A project pinned to the *other* webserver gets its own instance, which
listens on `127.0.0.1:<port>` only; the front door forwards its name there:

```
browser ──► nginx :80/:443 (active) ──► my-kirby-site   served directly
                                   └──► legacy-app      proxied to apache on 127.0.0.1:8081
```

- The front door listens on IPv4 and IPv6: macOS resolves `*.localhost` to
  `::1` first, and Safari uses it.
- TLS ends at the front door, with the project's certificate. The instance
  behind it speaks plain HTTP on loopback.
- The instance behind trusts the scheme and port the front door forwards —
  it is reachable from nowhere else — and hands them to PHP as `HTTPS` and
  `SERVER_PORT`. Kirby reads those, not forwarded headers, so without this
  every link it builds would carry `:8081`.
- The instance behind answers only the names the front door forwards: the
  project's name, or an address while it is shared. A web page that points a
  name of its own at 127.0.0.1 (DNS rebinding) reaches the port as well, and
  is refused there: nginx by a block for any name with a letter, Apache by an
  `<If>` on the Host.
- Pinning a project to the active webserver is not an override in effect: it
  is served by the front door like any other, with no second process.
- A name no project has is refused by a default server, never answered by
  whichever project comes first.
- It answers this machine only. It has to listen on every address — macOS
  lets an unprivileged process bind a port below 1024 on the wildcard
  address alone — so nginx allows loopback and denies the rest, and Apache
  denies every client that is not loopback. Without that, anyone on the same
  network could reach a project by sending its name, and a project behind
  the front door would see the front door's own `127.0.0.1` as the client,
  which is what Kirby checks before it lets the Panel be installed
  (`features/service-management.feature`, "The front door answers this
  machine only"). The one way past it is a project the user shares (§4d),
  on a port of its own.
- On Linux, only administrators may listen below port 1024 until
  `net.ipv4.ip_unprivileged_port_start` is lowered. Before the front door
  starts, Wharf lowers it to 80 behind one password prompt — now, and in
  `/etc/sysctl.d/60-wharf.conf` for every boot after — so the question comes
  once per machine. It holds for every program and user of that machine, which
  `docs/privacy.html` says, with how to undo it. A sysctl rather than `setcap` on the binary: it holds
  for nginx and Apache alike, a distribution's Apache included, and
  survives every update of either. Declining leaves the project stopped,
  saying how to allow the ports (`features/service-management.feature`).
  macOS and Windows let any process listen there, so they never ask.
- It serves the *started* projects only. Starting one project adds it and
  restarts the front door; stopping one removes it and leaves every other
  started project running; the front door stops once none is left. Which
  projects are started is daemon state, not config: everything stops when
  Wharf quits, so there is nothing to remember across runs.

## 4d. Sharing on the network

A phone cannot open `<name>.localhost`: on the phone, that name is the phone.
So a running project the user *shares* gets a port of its own, and the front
door serves it at this machine's address on the local network —
`http://192.168.1.23:8800` — to every device (`features/sharing.feature`).
The GUI shows the URL as a QR code.

- **Address** — the one the default route leaves from: dialling UDP to a
  TEST-NET address sends nothing and names it, on every OS alike, with no
  guessing among the interfaces a VPN, Docker or WSL add. Only a private
  address (RFC 1918, IPv6 ULA) is used; a public one would put the project
  on the internet. While anything is shared, the config watcher's tick
  looks again; a new address is served at once.
- **Port** — the first from 8800 up that no project records and nothing
  holds, recorded as `projects[].lan_port` so a phone's bookmark works the
  next time. Which projects are shared is daemon state, like which are
  started: sharing ends with the project, and nothing is shared at a start.
- **The rule it lifts** — the shared block is the project's own config
  template filled in once more, on its port, named after the address. nginx
  lifts the front door's `deny all` inside that block alone (`allow all`);
  Apache's rule lets a request through that carries `WHARF_SHARED`, which
  `SetEnvIf` sets inside the shared virtual host. A virtual host is chosen
  by the port a request arrived on, and a client sets headers, not
  environment variables, so no request on ports 80 or 443 can claim it.
  `%{SERVER_PORT}` could: Apache takes it from the Host header. A shared
  block whose `<VirtualHost>` opening Wharf cannot find stays closed.
- **What PHP is told** — the Host header as the phone sent it, port
  included, and the port through `$wharf_port`; a project on the other
  webserver is forwarded with `$http_host`, since `$host` drops the port.
  Kirby builds every link from those.
- **HTTPS** — a project with SSL is shared over HTTPS. mkcert's authority
  is trusted by this machine for every name, so its key must never be
  needed on a phone. Wharf's network certificate authority
  (`internal/lan`, `data/network-ca/`) is installed there instead, once:
  - it may sign only for private addresses, and for no name at all — its
    name constraints permit the reserved `invalid` alone — so its key,
    were it ever copied, could vouch for no real website;
  - it lasts a year and signs nothing but server certificates, with no
    authority below it;
  - the certificate for this machine's address lasts a month, and a new
    address or a month's end only issues another from the same authority:
    nothing new on the phone;
  - "Replace network certificate", and Reset, delete it with its key;
    every copy on a phone is then left without a key that could sign for
    it again.
  While a project is shared over HTTPS, the front door's default server
  offers the authority's certificate at `http://<address>/wharf-network-ca.crt`
  (DER, which iOS and Android install from a download) — from a folder
  that holds nothing else. The GUI shows its SHA-256 fingerprint, the
  one the phone shows before installing: that download is plain HTTP.
- **Firewall** — not touched. Windows and macOS allow a program rather
  than a port, and the front door already listens on every address (§4c),
  so they asked about it when it first started. A Linux firewall that
  blocks by port — firewalld, on by default in Fedora — needs the port
  opened by hand, and a guest network that keeps devices apart is beyond
  Wharf; the Share dialog says both.

## 4a. IPC transport: the one place the plan did not survive contact

The original plan was `AF_UNIX` everywhere: `net.Listen("unix", path)` in Go
runs unmodified on Windows 10 1803+, so one code path looked sufficient.

It is not, and the reason is the *other* side. Dart's `dart:io` supports unix
domain sockets on **Linux, macOS and Android only** — the Windows kernel offers
them, the Flutter GUI's language does not expose them. A GUI that cannot
connect is not a working tool, so:

| OS | Transport | Authorisation |
|---|---|---|
| macOS, Linux | unix domain socket, mode `0600` | filesystem permissions |
| Windows | loopback TCP on an OS-assigned port | a random token |

Loopback is not authorisation on its own — any local process can connect — so
the TCP transport requires a token as its first call. A client has ten
seconds to present it, and a wrong one ends the connection, so no local
process can hold connections open or try one token after another. The token lives in
`data/wharf.endpoint`, readable by its owner alone (mode `0600`; on Windows
an explicit, non-inherited ACL for the owner and SYSTEM, since a Wharf folder
outside the profile may let every user read), which is also how *every* client on
*every* OS finds the daemon: read the endpoint file, connect to whatever it
names. No client hard-codes a socket path or a port, and nothing above the
transport differs — same protocol, same methods, same events, same errors,
verified by the same tests running against both transports.

The cost is honest: one extra concept (the endpoint file) and one extra
handshake on one OS, in exchange for a GUI that runs on all three.

A connection's requests are answered in the order they arrive, so starting a
service and then reading the state cannot race. The exceptions are the
actions that take minutes — downloading PHP, installing a webserver, setting
up SSL, looking up PHP releases. They run beside the other requests and are
answered whenever they finish, because the GUI sends every click on one
connection and would otherwise wait out a download before it could stop a
project. Each one guards itself against running twice.

## 4b. Binaries Wharf installs

Nothing is downloaded at first launch (`features/php-runtime.feature`): a PHP
already on the machine is adopted where it is. Downloads happen only when the
user asks — "Download" in the PHP picker, or turning SSL on without mkcert —
with one exception: patch releases of a PHP Wharf downloaded, see below.

| Binary | Source | Trust |
|---|---|---|
| PHP, macOS/Linux | StaticPHP's "bulk" builds (`dl.static-php.dev/v3/php-bin/bulk`): single static `php-fpm` and `php` with StaticPHP's widest extension set, see below. Not "common": it lacks intl and imagick, and a static build cannot add one later, see below | SHA-256 published beside each build; a build without one is passed over |
| PHP, Windows | the official builds (`windows.php.net`), NTS x64 | SHA-256 from `releases.json` |
| mkcert | a pinned GitHub release | SHA-256 pinned in `internal/certs` |
| nginx, Linux/Windows | static builds from jirutka/nginx-binaries, newest version | SHA-1 from the index — the only checksum published |
| nginx, macOS | Homebrew (`brew install nginx`) | Homebrew's own |
| Apache, Windows | Apache Lounge, newest 2.4 Win64 build | SHA-256 published beside each zip |
| Apache, macOS | nothing to install — macOS ships `/usr/sbin/httpd` | — |
| Apache, Linux | the distribution's package (apt, dnf, zypper or pacman), behind one password prompt | the distribution's own |

Which PHP versions are offered is looked up as well, so a new one needs no
Wharf release. Opening Settings → PHP reads two lists, at most every ten
minutes: the download source's index says which versions have a build for this
OS and CPU, and `https://www.php.net/releases/branches.php` says how long each is
supported. A version is offered when it is in both and still gets security
fixes. The Windows index alone would not do: it still carries 7.4 and 8.0.

- The result is kept in `data/php-releases.json` for a start without a
  connection. The exact release is left out of it, because a newer one may have
  replaced it.
- Before the first lookup, the table in `internal/php/support.go` stands in.
  Nothing is looked up at a first start.
- If php.net cannot be reached, the support dates known so far hold, and a
  version without any is not offered.
- A lookup never changes the default version. It only adds to what can be
  downloaded, and "recommended" never names a version without a build.

**Patch releases of a downloaded PHP** are installed without a question
(`features/php-runtime.feature`, `internal/core/phpupdate.go`). 8.5.1 to 8.5.2
fixes bugs and security holes and adds nothing, so there is nothing to decide.
8.5 to 8.6 is never done for the user.

- **Once, when Wharf starts.** Patch releases come about once a month, so a
  timer would add nothing but a second moment to explain. Only the download
  source is asked, and only if there is a PHP that Wharf downloaded.
- **Never under a running backend.** The build is downloaded to
  `bin/php/.download-*`, both binaries are run with `-v`, and it waits in
  `.update-X.Y`. It is moved into place at once if that version is not running,
  otherwise at the next start, before any project can start.
- **The build before stays** in `.previous-X.Y` until the new one has started
  once. If it does not start, the old one comes back and the release is noted
  in `data/php-rejected.json`, so it is not fetched again. If the old one does
  not start either, the cause lies elsewhere and nothing is noted.
- **Only Wharf's own builds.** On macOS and Linux that is a folder holding
  nothing but `php`, `php-fpm` and `php.ini`; on Windows one whose `php.ini`
  begins with Wharf's line. `php.ini` is carried over, and on Windows every
  file the new build does not bring, such as an extension's DLL.
- **A failure is only logged.** Nobody asked for the update, so being offline
  is not worth a notice.
- **It can be switched off** in Settings → PHP (`services.php.updates`, §6).

The cost: a build from a hijacked download server would arrive without a
click. The checksum lies on that same server, so it shows a damaged file, not
a forged one. PHP versions with known security holes that nobody updates were
judged the larger risk.

**The source moved** in January 2027 from `/static-php-cli/bulk` to
`/v3/php-bin/bulk` on the same server. The old folder stopped at 8.5.8 in July
2026 and never had checksums. A build can be published again as
`php-8.5.12-1-…`; the highest number of the newest patch release is taken, and
only once `fpm`, `cli` and both checksums are there.

**Why "bulk", and what it leaves out.** Wharf is a development tool for PHP
projects in general. It does not implement one framework's requirements.
The PHP it downloads should therefore run a typical project without setup.
A static build cannot add an extension later (issue #5). On Linux, the musl
builds are fully static and cannot load any `.so`. On macOS a `.so` loads
only if it was built for exactly that PHP, and StaticPHP publishes no
such files. So Wharf takes the widest set StaticPHP publishes rather
than the smallest that works. "bulk" is that set. StaticPHP lists what it
carries in `README.txt` beside the builds: image handling (gd, imagick),
internationalisation (intl, iconv, mbstring), cryptography (openssl,
sodium), XML (dom, SimpleXML, xsl), caches (apcu, redis, opcache), MySQL,
PostgreSQL and SQLite clients, and the rest of PHP's usual extensions.

These are missing and come up in everyday PHP work:

- `pdo_sqlite` and `pdo_pgsql` as extensions. "common" had both. In "bulk",
  Swoole registers PDO drivers named `sqlite` and `pgsql` instead, in the CLI
  and in php-fpm. Tested on 2026-12-28 with Swoole 6.2.0, in the builds from
  before the source moved; in the new ones only `sqlite:` was tested again, on
  macOS arm64 with 8.4 and 8.5:
  - `sqlite:` works on macOS arm64 (8.2 to 8.5) and Linux x64 (8.4, 8.5). A
    new Laravel project migrates and passes its tests.
  - `pgsql:` works on Linux x64 (8.4, 8.5) and on macOS arm64 with 8.5. On
    macOS arm64 with 8.2, 8.3 and 8.4 the connection hangs until PHP's time
    limit; `pg_connect()` works there. The cause is not known.
  - `extension_loaded('pdo_sqlite')` is false, so Composer refuses a package
    that requires `ext-pdo_sqlite`, and the class `Pdo\Sqlite` is missing.
- `xdebug`, for step debugging and coverage.
- `memcached`.
- `ldap` and `gettext`.
- ImageMagick's command-line tools (`convert`, `magick`). ImageMagick is
  linked into imagick and is not available as a program.

Wharf does not build or host its own PHP to close these gaps: that would
mean a build pipeline and a download source to maintain for every version,
OS and CPU. A project that needs one of them adopts a PHP that has it, such
as Homebrew's or the distribution's. Wharf uses an adopted PHP the same way
as a downloaded one.

"bulk" also carries more than a project wants. Swoole is one: with its
default `swoole.use_shortname = On` it defines `go()` and `defer()` as
global functions, and Kirby's `go()` helper then fails with "Cannot redeclare
function go()" (issue #23). A static build cannot drop an extension, so
Wharf writes a `php.ini` beside every build it downloads, `bin/php/X.Y/php.ini`,
with what has to be different from PHP's defaults. Today that is the
Swoole setting alone. The `php` CLI reads it from beside its binary on its
own, including through the link in `bin/path`. php-fpm does not look there,
so the daemon passes it with `-c`. `config/php.ini` is still read after it,
so the user's value wins. A build an earlier Wharf downloaded without one
gets the file when the daemon starts, but only if its folder holds just `php`
and `php-fpm`. A folder holding anything else was put there by someone
else, and a `php.ini` beside a build that reads its own from elsewhere would
hide that one. The Windows build has no Swoole. It already has a `php.ini`
of Wharf's beside it, for its extensions.

Each download is staged beside its destination and renamed into place only
when complete, so a failure leaves no half-installed folder. The newest patch
of a PHP minor version is found from each source's index, not hard-coded.

Settings → General shows the version `wharfd` was built as
(`-X main.version`, from `gui/pubspec.yaml` through `tool/version.sh` — see
`dev/releasing.md`) — the daemon publishes it, so the window and the tray
cannot name different ones — and "Check for updates"
(`features/settings.feature`, `internal/update`). The rule above holds for
it too:

- **It looks only when the user asks**, never at start or in the
  background. The daemon asks GitHub's public releases API for the newest
  release and compares versions itself; what follows the version (`+3b2c1ff`,
  `.dirty`) is ignored, and an unstamped `dev` build refuses to compare. The
  answer goes into the snapshot (`update`), so it is the daemon's state like
  any other, and is gone after a restart.
- **A failed lookup is one sentence**: try again later. Offline, rate
  limited and GitHub down are not told apart; the cause goes to the log.
- **The file is the release workflow's**, picked by its suffix
  (`dev/releasing.md` §3). A release without one for this system, without a
  `SHA256SUMS`, or naming an address that is not an HTTPS address of
  GitHub's offers its page instead: nothing is guessed, and a host that is
  not GitHub's is never contacted.
- **The version is visible throughout.** Released files carry none
  (`dev/releasing.md` §5), so the daemon proposes a name that does
  (`save_as`). It also publishes the percent downloaded (`progress`); the
  window showing both can be hidden, and the download goes on.
- **Saved only once it matches.** The GUI asks where to save it; the daemon
  downloads it beside that place, hidden, checks it against the release's
  `SHA256SUMS` and only then renames it into place. A mismatch leaves
  nothing behind. `SHA256SUMS` is unsigned, so this proves the file is
  intact, not who made it (`dev/releasing.md` §3).
- **Wharf never runs what it downloaded.** The window says to quit Wharf
  and install it by hand; on Windows, running it would mean launching an
  unsigned executable fresh from the network.

This is finanzgecko's update check, moved into the daemon: there the app
fetched, here the daemon does, because it owns the state and already has
the download and checksum code for PHP and mkcert.

Neither nginx.org nor apache.org publishes portable builds, so webservers
come from the best source each platform has, and a copy already on the
machine is always adopted first — a Mac's own Apache means the first project
starts with no install at all (`features/webserver-install.feature`). The
exceptions are honest, not hidden: every macOS nginx build in the index
links Homebrew's libpcre2 and cannot start without Homebrew, so macOS nginx
*is* Homebrew's; and a Linux distribution's Apache package is the only sane
Apache on Linux, so "Install" runs the package manager behind a password
prompt. Debian's package starts and enables the system's own Apache on port
80, so the same prompt switches that service off again
(`systemctl disable --now`); Wharf runs the binary with its own config, as
it does every other install. A distribution with none of the four package
managers gets the command to run instead of an install that would fail.

One copy of each webserver serves every project. Each project's server
block is generated into its own file (`data/gen/<webserver>/<project>.conf`)
and the main config includes those files. Wharf also writes its own
`mime.types` and `fastcgi_params`, and finds Apache's modules wherever the
install keeps them, so the generated config works with any install.

## 5. Directory layout (the tool's own runtime folder, not the source repo)

```
wharf/
├── bin/
│   ├── php/            # versioned, one folder per version (downloaded or vendored)
│   ├── path/           # php → the global default's php (php.cmd on Windows);
│   │                   #   on PATH when "Use in terminal" is on
│   ├── nginx/          # nginx, when Wharf installed it
│   ├── apache/         # bin/httpd + modules/, when Wharf installed it
│   └── mkcert/         # downloaded when SSL is first turned on
├── www/                # user projects live here (Kirby-style: folder = project)
├── config/
│   ├── wharf.json      # single flat config file — see §6
│   ├── php.ini         # the user's own PHP settings, read by every PHP
│   │                   #   version after its own php.ini
│   ├── vhosts/         # per-project custom configs, used instead of the
│   │                   #   config template, e.g. my-site.nginx.conf
│   └── templates/      # config templates: the user's own, and changed
│                       #   built-in ones, e.g. laravel.nginx.conf
└── data/
    ├── wharf.endpoint  # where the daemon is listening — see §4a
    ├── log/wharfd.log  # the daemon's own log (per-service logs sit beside it)
    ├── wharf.sock      # unix transport only
    ├── php-releases.json  # the PHP versions the last lookup found (§4b)
    ├── php-rejected.json  # PHP patch releases that did not work here (§4b)
    ├── gen/            # generated configs (overwritten on start): nginx.conf and
    │                   #   apache.conf include nginx/<project>.conf and
    │                   #   apache/<project>.conf; run/ holds pid files
    ├── log/            # per-service logs; projects/<name>/ holds one project's
    │                   #   access.log and error.log, PHP's errors included.
    │                   #   A log past 10 MB is moved to <name>.1 when its
    │                   #   service next starts, so none grows without end
    ├── certs/          # mkcert output, one pair per SSL project
    ├── network-ca/     # the network certificate authority, its key 0600, and
    │                   #   the certificate for this machine's address; public/
    │                   #   holds the authority's certificate alone (§4d)
    └── mailpit/        # roadmap
```

Nothing in `data/` is user-authored: it can be deleted whole and the daemon
regenerates it. `config/` and `www/` are the parts worth backing up.

## 6. Config file shape (draft)

```json
{
  "services": {
    "webserver": { "active": "nginx", "available": ["apache", "nginx"] },
    "php": { "version": "8.3", "available": ["8.1", "8.2", "8.3"] }
  },
  "projects": [
    { "name": "my-kirby-site", "ssl": true, "port": 8080 }
  ]
}
```

Keys are omitted rather than written as `null`: clearing a project's
`webserver_override` removes the key, so a person reading the file sees only
what actually deviates from the defaults.

Two keys were added during implementation, both because behaviour depends on
them surviving a restart:

- `projects[].port` — the loopback port of the project's own instance, used
  only while it is pinned to the webserver that is not active. The front
  door forwards to it, so it does not change between runs (§4c). It is the
  first port from 8080 up that no other project records and no other program
  listens on; if another program has taken it by the time the instance
  starts, the project moves to the next free port and the file records it.
- `projects[].lan_port` — the port the project was last shared on in the
  local network, so a phone's bookmark still works the next time (§4d).
  Absent until the project is first shared.
- `projects[].hosts_entry` — *removed.* It recorded a hosts line from the
  `<name>.wharf` days; an old file loses the key on its next write.
- `appearance` — `"light"` or `"dark"`; absent means follow the system.
- `browser` — the browser every "Open" starts a project in: a macOS `.app`,
  opened with `open -a`; a Linux `.desktop` file, started with `gio launch`;
  or any other app file, which is run with the address. Absent means the
  system's default browser (`features/settings.feature`). The GUI starts it,
  as it opens folders; the daemon records it and says in the snapshot whether
  it is still there.

  `internal/browsers`, the fourth platform-specific surface, asks the OS which
  browsers are installed: Launch Services through `osascript` on macOS (apps
  that open both `https` addresses and HTML files), the registry's
  `StartMenuInternet` on Windows, desktop entries of the category `WebBrowser`
  on Linux. Wharf keeps no list of browser names, neither to add nor to leave
  out, so a new browser needs no Wharf update. The price is that a tool which
  registers as a browser is offered as one (Hammerspoon on macOS). *Changed*:
  the first version had only a file picker for that reason, which offered
  every app on the machine; the picker is now "Other…".
- `projects[].path` — appears only for a project whose folder is not in
  `www/`: the folder is added where it is (`features/project-folders.feature`).
- `services.php.paths` — appears only when the tool adopted a PHP already
  installed on the machine, mapping version to its folder
  (`features/php-runtime.feature`). A self-contained install writes no paths.
- `services.php.hidden` — appears only once the user hides a PHP found on the
  machine: its folder, which detection then passes over. Wharf never deletes
  a PHP it did not download; removing one it did deletes `bin/php/<version>`
  instead, so neither needs elevation on any OS
  (`features/php-runtime.feature`).
- `services.php.terminal` — `true` while "Use in terminal" puts `bin/path`
  on the user's PATH. A first start writes it, so it is on unless the user
  turns it off; `wharfd --terminal=false`, which `make run` and `make gui`
  pass, leaves it off and the PATH alone for a Wharf folder made only for
  tests, which must not take the PATH from the real one
  (`features/php-terminal.feature`).
- `services.php.updates` — `false` once the user switches "Update PHP
  automatically" off; absent means on (`features/php-runtime.feature`).
- `projects[].template` — the config template whose rules the project's
  server block carries; absent means none, and nginx serves the folder as it
  serves any folder while Apache reads the project's `.htaccess`
  (`features/config-templates.feature`).

A project's `name` becomes a folder in `www/`, files in `config/vhosts/` and
`data/certs/`, and a `server_name` line, so a hand-edited one must be usable
as all of them: letters, digits, dots, hyphens and underscores, starting
with a letter or digit. A `path` must not hold a quote or a line break, which
no webserver config can name. A file that breaks either rule is refused on
load the way a file that does not parse is — a reload keeps the config in
use — and the message names the project and the fix.

A project's custom config is deliberately *not* a key in this file: it is
nginx or Apache syntax, which belongs in a file of its own that an editor
highlights, not in a JSON string. It lives in `config/vhosts/`, one file per
webserver, and is picked up on save (`features/app-configuration.feature`).

Config templates follow the same rule. Wharf's own are compiled into the
daemon; saving one writes `config/templates/<id>.<webserver>.conf`, which
replaces it until deleted ("Restore"), and a file there with a new id is a
template of the user's. A template is a whole nginx `server { }` block or
Apache `<VirtualHost>`, PHP handler included, so a recipe from a CMS's docs
reads the same in Wharf. Wharf fills in placeholders for what only it knows:
`{{listen}}`, `{{ssl}}`, `{{server_name}}`, `{{root}}`, `{{log_dir}}`,
`{{php}}` and `{{fastcgi}}`. A template without `{{listen}}`,
`{{ssl}}` or `{{server_name}}` is refused on save: those decide where a
project is reachable. A project's generated file holds its template once
per place it is reachable — on the front door once for nginx, listening on
port 80 and on 443, and once per port for Apache, whose virtual host has one
address; behind the front door once on its loopback port. What differs
between those places or requests and is not a placeholder lives outside the
template: nginx's `$wharf_port` and `$wharf_https`, which
Wharf's `fastcgi.conf` hands to PHP, and Apache's `ProxyFCGISetEnvIf` lines,
set once for the whole instance. A project without a template gets a plain
block: its folder, its logs and PHP. An earlier version inserted only a
template's rules into a block Wharf wrote itself; a recipe from the docs
could not be pasted as it was, and its PHP location could not be changed.

A custom config is a config template for one project: it starts as a copy of
the project's template for the webserver serving it, placeholders included,
and is used *instead of* the template while that webserver serves the
project. It is checked like a template — on save, and again on start, since
it can be edited anywhere — and a project whose file fails the check fails
alone rather than taking the front door down. Settings only ever offer the
serving webserver's file: an Apache file for a project nginx serves would do
nothing. An earlier version included a file of directives into the
template's block through a `{{custom}}` placeholder, with both webservers'
files offered side by side; users could not tell which one applied, and the
file could not change the template's own rules — only add to them.

PHP's own settings follow the same rule: `config/php.ini` is a php.ini, not a
JSON object. Every PHP process is started with `PHP_INI_SCAN_DIR` naming
`config/` after an empty entry, which keeps the scan directory PHP was built
with — so the file is read *after* PHP's own php.ini and its values win,
while an adopted Homebrew PHP still loads the extensions its own `conf.d`
enables (`features/php-settings.feature`).

Extensions are not in that file: one a version already loads makes PHP
warn on every start. A PHP found without a php.ini of its own is started
with `-d extension=…` for the list a downloaded build loads
(`features/php-runtime.feature`).

Reset deletes `config/` whole, not file by file: whatever the user put
there, the next start begins from nothing. The folders in `www/` are the
user's own work, so Reset keeps them unless the user ticks "Also delete the
projects in www/"; a folder added from elsewhere is never deleted. Nothing a
reset does needs administrator rights (`features/settings.feature`).

Roadmap keys (`database`, `mail`, `runtimes.node/go/python`) are specified
in `features/roadmap-services.feature` but intentionally absent from this
v1 shape.

## 7. How a roadmap service is added later

A database, Mailpit or another runtime must be an addition, never a change
to what v1 files and clients already rely on. The seams are there now:

| Layer | What a new service adds | Why nothing breaks |
|---|---|---|
| `wharf.json` | one key under `services` (`"database": {…}`), and an optional per-project key (`"database": "postgres"`) | both `omitempty`; a v1 file has neither, and `normalise()` fills defaults in |
| `internal/<service>` | detection and installing, like `internal/php` and `internal/webserver` | a package of its own |
| `internal/runtime` | one `…Spec` builder: binary, args, port, log path | the supervisor runs any spec; it knows no service by name |
| `core` | the user actions, one method each, and a field in the `Services` snapshot | the GUI parses every key with a default, so an older GUI ignores it |
| GUI | one `SettingsSection` entry and its page; a row in the project sheet | the navigation lists what the enum holds |

A project that *uses* a service — "this app needs PostgreSQL" — is a
per-project key like `php_version`, started by `StartProject` beside the
PHP backend. Nothing in the front door changes: a database is not served
by name.

## 8. Design-principle cross-reference

See `dev/design-principles.md` for how the Kirby "just files and folders"
philosophy constrains the above (flat config over database, folder-as-project,
no settings surfaced that aren't needed for v1).
