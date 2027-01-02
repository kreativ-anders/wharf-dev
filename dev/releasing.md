# Versions and releases

How Wharf is versioned, how a release is cut, and why the pipeline is shaped
the way it is. The machinery is [`tool/version.sh`](../tool/version.sh) and
[`.github/workflows/release.yml`](../.github/workflows/release.yml); much of
its shape comes from finanzgecko's release pipeline, lessons included.

## 1. One version, one source

`gui/pubspec.yaml` holds it: `version: X.Y.Z+B`.

- **X.Y.Z** is the version people see. Flutter stamps the app bundle with it
  (`CFBundleShortVersionString`, the Windows file version).
- **B** is the build number. It goes up by one on every bump and never goes
  back, because macOS will not treat a bundle as newer when `CFBundleVersion`
  went down.

Nothing else holds a version number. `wharfd` is stamped at build time
(`-ldflags "-X main.version=…"`) with what `tool/version.sh describe` prints:

| Build | Stamped as | Settings shows |
|---|---|---|
| On its release tag `vX.Y.Z`, no local changes | `1.2.0` | Wharf 1.2.0 |
| Any other commit | `1.2.0+3b2c1ff` | Wharf 1.2.0+3b2c1ff |
| With uncommitted changes | `1.2.0+3b2c1ff.dirty` | Wharf 1.2.0+3b2c1ff.dirty |

The suffix is semver *build metadata*, which is ignored when versions are
compared: a development build between 1.2.0 and 1.3.0 is still 1.2.0, and says
which commit it came from. Every build path stamps the daemon: the Makefile,
the Xcode "Embed wharfd" phase (through `make build`), and the Windows CMake
target (from `VERSION`, else pubspec's X.Y.Z). `internal/docsync` fails if a
new way of building wharfd forgets to.

## 2. Cutting a release

Releases are cut from `main`, with the tree clean and `make check` green.
There are two equivalent ways to do it.

**A — by hand**

```sh
make release BUMP=minor           # or patch, major, or an exact 2.0.0
git push --atomic origin HEAD:main v1.3.0
```

`make release` edits gui/pubspec.yaml, commits `🔖 Version 1.3.0+9` and
creates the annotated tag `v1.3.0`. It pushes nothing. The tag push starts the
workflow. `make bump BUMP=…` only edits the file; `make version` prints what
this checkout builds as.

**B — by button**

Actions → *Release* → *Run workflow*, with *bump* set to patch, minor or major
(or an exact *version*). The workflow runs the same `tool/version.sh release`,
pushes the commit and the tag, then builds and releases in the same run.
It has to be the same run: a push made with `GITHUB_TOKEN` never starts
another workflow.

*Run workflow* with *bump* set to `none` is a **test build**. All three
platforms are built and attached to the run as artifacts, and nothing is
tagged or released.

## 3. What the workflow does

```
gate ──► bump (button only) ──► build: macOS · Linux · Windows ──► release
```

| Job | Does | Why it is shaped like this |
|---|---|---|
| `gate` | Calls [`tests.yml`](../.github/workflows/tests.yml), the workflow every pull request runs. On a tag push, checks the tag equals `v` + pubspec's version; then `gofmt`, `make check cross` | Nothing is bumped or built on a red tree. A tag that disagrees with the pubspec would ship files named after one version and an app that reports another |
| `bump` | `tool/version.sh release`, then `git push --atomic` | Atomic, so a tag never lands without its version commit. The version input goes through `env`, never pasted into the script |
| `build` | One leg per OS: on Windows first the tests of `internal/ipc`, `internal/ownerfile`, `internal/elevate` and `internal/browsers`, which the Linux gate cannot run as Windows does; then `flutter build` (which embeds a stamped wharfd), checks that the embedded daemon reports the right version and, on macOS, is universal; then packages it | A platform is only built on its own OS. The check exists because a wrong daemon inside a right app is invisible until someone runs it |
| `release` | Prepends the section to `CHANGELOG.md` and pushes it to `main`; writes `SHA256SUMS`; publishes the GitHub release with the changelog section and the checksums as its notes | One job after all builds, so there is never a release missing a platform |

Rules the pipeline keeps, each learned the hard way in finanzgecko:

- **Every job after `bump` starts its `if:` with `!cancelled() &&`.** `bump`
  is skipped on a tag push and on a test build, and GitHub skips every job
  that `needs` a skipped one unless the condition contains a status-check
  function. Without it, only the button path ever builds, and the run still
  shows green.
- **Flutter is pinned** (`FLUTTER_VERSION` in `tests.yml`, which hands it to
  the release builds), and Go is pinned
  by `daemon/go.mod`. A floating toolchain changes what a tag builds without a
  commit. Raise the pin on purpose, after `make check` passes locally.
- **One file per platform**, released without the version in its name (§5)
  and with no second, versioned copy beside it. The file-name suffixes (`-mac.dmg`, `-linux-x64.AppImage`,
  `-windows-x64-setup.exe`) are what the update check looks for
  (`update.Suffix` in `daemon/internal/update`), so they are renamed
  together or not at all.
- **The VC++ runtime DLLs ship next to the Windows exe.** Flutter's template
  links them dynamically. finanzgecko's winget validation VM, which lacked
  them, failed at start with `STATUS_DLL_NOT_FOUND`.
- **Every action is pinned to a commit SHA**, the tag it came from in a
  comment. A tag can be moved to other code without a commit here.
- **Dependabot proposes updates, weekly** (`.github/dependabot.yml`): Go
  modules, pub packages and the pinned actions. It is not a workflow;
  its pull requests run `tests.yml` like any other.
  Flutter's own pin it does not see.
- **Every pull request runs the gate's tests**, on Linux only: `gofmt` and
  `make check cross`. Until December 2026 there was no PR CI and `make check`
  was left to whoever merged. The macOS and Windows app builds and the
  Windows-only daemon tests still run only in the release workflow; a
  test build (§2) covers them before a merge that touches platform code.
- **Read-only by default.** Only `bump` and `release` get `contents: write`;
  the build legs, which run third-party actions, cannot push or publish.
- **`SHA256SUMS` proves integrity, not authenticity.** It is unsigned, and
  the release notes say only what it proves.
- **The changelog is dated by the tagged commit**, not by the day the job
  ran.

## 4. CHANGELOG.md

Written by the `release` job and never by hand. Each section is every commit
subject since the previous tag, merges and the release bookkeeping itself
(`🔖 Version …`, `📝 Changelog …`) left out. The commit subjects *are* the
release notes, which is why CONTRIBUTING.md asks for gitmoji + an imperative
sentence written for a reader.

## 5. Packaging

One script per platform in `packaging/`, run the same way locally and on
the release leg, so the file someone tested by hand is the one CI ships.

| Platform | Script | Ships as |
|---|---|---|
| macOS | `packaging/macos/build_dmg.sh` (`make dmg`) | `Wharf-<version>-mac.dmg`, signed and notarised (below) |
| Linux | `packaging/linux/build_appimage.sh` | `Wharf-<version>-linux-x64.AppImage`: the bundle with `wharfd` next to `wharf_gui`, one file, no install. `appimagetool` is pinned and checksum-verified |
| Windows | `packaging/windows/wharf.iss` (Inno Setup) | `Wharf-<version>-windows-x64-setup.exe`: Program Files, a Start menu entry, an uninstaller. Not code-signed, by decision: a Windows code-signing certificate is a yearly cost a free tool does not carry. SmartScreen warns once ("More info" → "Run anyway"); `SHA256SUMS` still proves the download is intact |

The version is in the name of a local or test build only. The `release` job
takes it out, so `releases/latest/download/Wharf-mac.dmg` always leads to the
newest file; the tag, the app and the installer still carry the version. The
endings must stay as they are: the app's update check finds its file by them.

None of them puts anything the user keeps next to the app: the root is
`~/Wharf` (`dev/architecture.md` §5), so a read-only mount or Program Files
works, and an uninstall leaves projects and PHP builds alone. The installer's
`AppId` is fixed for good; a new one would install beside the old version
instead of over it.

### The macOS DMG

`packaging/macos/build_dmg.sh` turns a built `Wharf.app` into
`Wharf-<version>-mac.dmg`. The same script runs locally (`make dmg`) and on the
macOS release leg, so the build someone tested by hand and the one CI ships
cannot differ. It signs inside out (frameworks, then the embedded `wharfd`,
then the bundle, with the sandbox-off entitlements), notarises and staples
both the app and the DMG, and checks that `wharfd` has the same architectures
as the app. Without an identity or credentials — a fork, a test build — it
builds an unsigned DMG instead of failing. A real release from
`kreativ-anders/wharf-dev` sets `REQUIRE_NOTARIZED=1` instead, and fails. An
unsigned DMG on a release page would be an app Gatekeeper refuses on every
other Mac.

Repository secrets for a signed, notarised DMG (without them, the unsigned
fallback applies):

| Secret | What |
|---|---|
| `MACOS_CERT_P12_BASE64` | The *Developer ID Application* certificate and key, `.p12`, base64 |
| `MACOS_CERT_PASSWORD` | Its password |
| `APPLE_API_KEY_P8_BASE64` | App Store Connect API key (`.p8`), base64 — for notarisation |
| `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID` | That key's ids |

The certificate goes into a temporary keychain that is deleted at the end of
the job, including after a failure.

## 6. Before the first release

- **Workflow permissions:** Settings → Actions → General → *Read and write*.
  The workflow pushes the version commit, the tag and `CHANGELOG.md` to
  `main`. If `main` is protected, allow `github-actions[bot]` to push to it.
- **The first release is the pubspec's own version.** gui/pubspec.yaml
  starts at `1.0.0+1`, and `tool/version.sh` only ever moves forward, so a
  bump would skip 1.0.0. Tag the commit that carries it instead:
  `git tag -a v1.0.0 -m "Wharf 1.0.0" && git push origin v1.0.0`. The gate
  accepts it because tag and pubspec agree. Every later release uses A or B.
  (For a first release below 1.0, set `version: 0.1.0+1` by hand once.)
- **The signing secrets (§5) must be set before a real release.** A tag or a
  bump sets `REQUIRE_NOTARIZED=1`, and without them the macOS leg fails
  rather than publish an unsigned DMG.
- **The repository must be public** for anyone but its members to download
  a release, and for the update check to see one.
