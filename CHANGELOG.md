# Changelog

Written by the release workflow, never by hand: each release adds the commit
subjects since the one before it, newest first (dev/releasing.md).

## v1.4.2 - 2027-01-02

- 🔒 Give administrator rights to Wharf's own mkcert only, and protect keys and logs (#58) (6f06cea)
- ✨ Install PHP patch releases automatically when Wharf starts (#57) (d0f3670)

## v1.4.1 - 2026-12-31

- 🩹 Name the version while an update downloads, and show its progress (#56) (05ca6b2)
- 🩹 Keep test runs out of the terminal's PATH (#55) (135a54e)

## v1.4.0 - 2026-12-29

- ✨ Open projects in a browser of your choice (#12) (7c67d4e)
- 🔍 Compare Wharf with XAMPP, MAMP, Herd, Valet, Laragon and DDEV (#52) (68399aa)
- ✨ Offer new PHP versions without a Wharf update (#54) (890657f)
- 👷 Run the tests on every pull request (#51) (ace91dc)

## v1.3.0 - 2026-12-28

- 💄 Put the download first on the landing page (#48) (65846de)
- 📦 Name release files without the version (#49) (46a5fc2)
- ⬆️ Require macOS 13 (#50) (b7d46dd)
- 👷 Build with Flutter 3.50.4 (#47) (9a17237)
- 🔒 Build with Go 1.27.5 (#45) (7454fdf)
- Bump tray_manager from 0.5.3 to 0.9.2 in /gui (#37) (2ee5eb3)
- Bump window_manager from 0.5.2 to 0.7.2 in /gui (#38) (2c76e64)
- Bump softprops/action-gh-release from 3.1.0 to 3.1.1 (#44) (98090f0)
- Bump softprops/action-gh-release from 3.0.6 to 3.1.0 (#43) (fb0a108)
- 🩹 Fix rechtzeitig scan findings (#42) (5f87658)
- 👷 Add weekly rechtzeitig scan (#41) (689aced)
- Bump subosito/flutter-action from 2.23.0 to 2.24.0 (#40) (13c376b)
- Bump softprops/action-gh-release from 3.0.5 to 3.0.6 (#39) (4ae18bf)
- Bump softprops/action-gh-release from 3.0.4 to 3.0.5 (#36) (eb4ca7f)
- 🔒 Give the Windows endpoint file an owner-only ACL (#35) (a3585f8)
- 🔒 Refuse other names on a project's own instance (#34) (e5bb0a9)
- 🔒 Let the front door alone decide who reaches a project (#33) (7d620e7)
- 🔒 Open a shared project's port on the local network address only (#32) (acb7141)
- 💬 Say in a build's php.ini what it is for, next to config/php.ini (#28) (6369f1c)

## v1.2.3 - 2026-11-24

- 🐛 Keep wharfctl add's flags for a project named by its www/ folder (#27) (fd6f3ef)
- 🐛 Leave go() and defer() to Kirby with the PHP Wharf downloads (#26) (3bbdf09)

## v1.2.2 - 2026-11-23

- 🐛 Say why a PHP version in use cannot be removed, before the click (#25) (bf2b695)
- 📝 Document which PHP extensions the downloaded build lacks (#24) (6e7974c)
- ➖ Drop the unused Cupertino Icons package (#22) (654548f)
- Bump url_launcher from 6.3.2 to 6.3.3 in /gui (#17) (b271dd6)

## v1.2.1 - 2026-11-23

- 🐛 Trust the certificate authority on macOS without an error (#20) (6ea17bc)
- ⬆️ Bump actions/setup-go from 6.5.0 to 7.1.0 (#16) (fc32001)
- ⬆️ Bump actions/upload-artifact from 7.0.1 to 7.0.2 (#15) (f82d0dc)
- ⬆️ Bump actions/download-artifact from 8.0.1 to 8.0.2 (#14) (4da6555)
- ⬆️ Bump softprops/action-gh-release from 3.0.3 to 3.0.4 (#13) (aead4a5)

## v1.1.1 - 2026-10-03


## v1.1.0 - 2026-09-28

- 👷 Add manual Wharf update checks (5eea763)
- 🧑‍💻 Show project QR before SSL cert steps (8b92958)
- ✨ Simplify network sharing dialog (75e495d)
- ✨ Add LAN project sharing with network CA (f29be25)
- ⚡️Render nginx front door as one block (2c6525c)
- 🧑‍💻 Load common extensions for adopted PHP (85b93cb)
- Add early-development notice on landing page (593b6d0)
- 🔍️ Polish docs metadata and demo markup (948bc33)
- ✈️ Launch custom domain and support page (28c1acf)
- ⚡️ Harden daemon installs and shutdown flow (2b73319)
- Create CNAME (0b7f702)
- 📝 Point the landing page at the v1 downloads (4adefff)

## v1.0.0 - 2026-09-21

- 📌 Update Flutter lockfile deps (014407c)
- 📦 Ship an AppImage and a Windows installer (c87d8c5)
- 🐛 fix PHP version handling and daemon shutdown process (0123494)
- 🐛 fix PHP detection (f796407)
- 🐛 fix Linux elevator privileges (8f219dc)
- 🐛 fix linux build (8855b5b)
- 🔧 Clean Flutter's build files when the checkout moves to another OS (71eedd2)
- 🐛 fix Linux build (e8bf461)
- 💄 Tighten landing page copy (d69e391)
- 💄 Add privacy and imprint pages, and trim the landing page (83a9491)
- 📄 License Wharf under MIT (13f85c5)
- ✨ Add projects from any folder with detected config templates (25053bd)
- ✨ Add config templates and custom editors (8577ea7)
- 🧱 Add PHP terminal PATH management (9731810)
- 🧑‍💻 Refactor daemon core and harden IPC (918e47f)
- 🚀 Add release pipeline and version tooling (8509900)
- ✅ Share e2e daemon binary resolver in GUI tests (3b2c1ff)
- 🧪 Add AXTree tooltip click regression tests (38cebc9)
- ✨ Add PHP removal and cast off flows (af6c9b3)
- 🏗️ Avoid occupied ports for own webserver instances (05ccc1a)
- 🚨 Keep failed tray starts out of next launch (f97a6fe)
- 🧑‍💻 Rewrite project names consistently (92fae04)
- 🦖 Kill full webserver process trees (b9fc109)
- ⚗️ Gracefully stop daemon on Windows (4420df0)
- 🐛 Update module path and build outputs (dc33a1c)
- 🔍️ Refresh landing page and SEO metadata (1138e8a)
- ♻️ Adopt .localhost front door and new settings (0af80b7)
- 🚸 Add project restart actions and icon refresh (d65718f)
- 🚧 Add appearance settings and webserver installs (0c60d9f)
- 🎉 Bootstrap Wharf daemon and desktop app (09ec1f1)
- Initial commit (fc77c80)

