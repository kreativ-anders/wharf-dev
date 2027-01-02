package php

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kreativ-anders/wharf-dev/daemon/internal/download"
)

// ErrDownload reports that a build could not be fetched. The GUI shows it as
// is (php-runtime.feature, "A PHP download fails").
var ErrDownload = errors.New("the PHP build could not be fetched — check your internet connection")

// Installer puts a runnable PHP build for a minor version into an empty
// directory and returns the full version it installed. It is an interface so
// the daemon can be tested without network access.
type Installer interface {
	Install(ctx context.Context, version, destDir string) (string, error)
}

// Downloader installs prebuilt PHP binaries. PHP publishes official builds
// for Windows only, so the other two platforms use StaticPHP's "bulk"
// builds: single static binaries with no library dependencies, carrying
// every extension Kirby needs and the ones projects commonly add (intl,
// imagick, mysqli, opcache, sodium). Both
// sources publish a machine-readable index, so the newest patch release of a
// minor version is found rather than hard-coded.
type Downloader struct {
	Client *http.Client
	// StaticBase lists StaticPHP builds for macOS and Linux.
	StaticBase string
	// WindowsBase lists the official Windows builds.
	WindowsBase string
	// BranchesURL is php.net's list of versions and how long each is supported.
	BranchesURL string
	// GOOS and GOARCH pick the build; they default to the running platform
	// and exist so both code paths are testable on any machine.
	GOOS, GOARCH string
}

// NewDownloader returns a Downloader pointed at the public build servers.
func NewDownloader() *Downloader {
	return &Downloader{
		// WARNING: not "common": it lacks intl and imagick, and a static
		// build cannot load an extension added later in php.ini (issue #5,
		// php-runtime.feature, "A downloaded build already carries intl and
		// imagick").
		StaticBase:  "https://dl.static-php.dev/v3/php-bin/bulk",
		WindowsBase: "https://windows.php.net/downloads/releases",
		BranchesURL: "https://www.php.net/releases/branches.php",
	}
}

func (d *Downloader) platform() (string, string) {
	goos, goarch := d.GOOS, d.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

// Install downloads the newest build of version into destDir.
func (d *Downloader) Install(ctx context.Context, version, destDir string) (string, error) {
	goos, goarch := d.platform()
	tmp, err := os.MkdirTemp("", "wharf-php-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	var full string
	if goos == "windows" {
		full, err = d.installWindows(ctx, version, destDir, tmp)
	} else {
		full, err = d.installStatic(ctx, goos, goarch, version, destDir, tmp)
	}
	if errors.Is(err, download.ErrUnreachable) {
		return "", fmt.Errorf("%w (%v)", ErrDownload, err)
	}
	return full, err
}

// Lister reports the newest release of each minor version a build source
// publishes for this platform, keyed by minor version: "8.4" → "8.4.12". An
// offer to download can then name the release it would fetch
// (php-runtime.feature, "A download offer names the release it downloads").
type Lister interface {
	Latest(ctx context.Context) (map[string]string, error)
	// Timeline reports how long PHP supports each version (php-runtime.feature,
	// "A new PHP version is offered without updating Wharf").
	Timeline(ctx context.Context) (Timeline, error)
}

// Timeline reads php.net's list. It keeps only the entries Wharf can use, and
// a list without any is an error, so a changed format cannot empty the offers.
func (d *Downloader) Timeline(ctx context.Context) (Timeline, error) {
	var branches []struct {
		Branch        string    `json:"branch"`
		Released      time.Time `json:"initial_release"`
		ActiveUntil   time.Time `json:"active_support_end"`
		SecurityUntil time.Time `json:"security_support_end"`
	}
	if err := download.JSON(ctx, d.Client, d.BranchesURL, &branches); err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrDownload, err)
	}
	var out Timeline
	for _, b := range branches {
		if r := (Release{b.Branch, b.Released, b.ActiveUntil, b.SecurityUntil}); r.valid() {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w (%s lists no version Wharf can use)", ErrDownload, d.BranchesURL)
	}
	return Timeline{}.With(out), nil
}

// Latest reads the same index Install does; it fetches no build.
func (d *Downloader) Latest(ctx context.Context) (map[string]string, error) {
	goos, goarch := d.platform()
	out := map[string]string{}
	var err error
	if goos == "windows" {
		var index map[string]windowsRelease
		if err = download.JSON(ctx, d.Client, d.WindowsBase+"/releases.json", &index); err == nil {
			for minor, rel := range index {
				if full, _ := rel["version"].(string); full != "" {
					out[minor] = full
				}
			}
		}
	} else {
		osName, archName, perr := staticPlatform(goos, goarch)
		if perr != nil {
			return nil, perr
		}
		var builds map[string]staticRelease
		builds, err = d.staticBuilds(ctx, osName, archName)
		for minor, b := range builds {
			out[minor] = b.full(minor)
		}
	}
	if errors.Is(err, download.ErrUnreachable) {
		return nil, fmt.Errorf("%w (%v)", ErrDownload, err)
	}
	if err == nil && len(out) == 0 {
		return nil, fmt.Errorf("%w (the download source lists no build for %s/%s)", ErrDownload, goos, goarch)
	}
	return out, err
}

// staticPlatform names this platform the way StaticPHP's files do.
func staticPlatform(goos, goarch string) (string, string, error) {
	osName := map[string]string{"darwin": "macos", "linux": "linux"}[goos]
	archName := map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[goarch]
	if osName == "" || archName == "" {
		return "", "", fmt.Errorf("no prebuilt PHP is published for %s/%s — install PHP yourself, then re-scan", goos, goarch)
	}
	return osName, archName, nil
}

// staticRelease is one published build: a patch release, and which rebuild of
// it. A rebuild is named "php-8.5.12-1-fpm-…"; the first build has no number.
type staticRelease struct{ patch, rebuild int }

func (b staticRelease) full(minor string) string { return fmt.Sprintf("%s.%d", minor, b.patch) }

func (b staticRelease) file(minor, sapi, osName, archName string) string {
	name := b.full(minor)
	if b.rebuild > 0 {
		name += fmt.Sprintf("-%d", b.rebuild)
	}
	return fmt.Sprintf("php-%s-%s-%s-%s.tar.gz", name, sapi, osName, archName)
}

func (b staticRelease) newer(than staticRelease) bool {
	return b.patch > than.patch || b.patch == than.patch && b.rebuild > than.rebuild
}

var staticFPM = regexp.MustCompile(`^php-(\d+\.\d+)\.(\d+)(?:-(\d+))?-fpm-([a-z]+)-([a-z0-9_]+)\.tar\.gz$`)

// staticBuilds reads StaticPHP's index: the newest build of every minor version
// that is complete for one platform, FPM and CLI, each with its checksum.
func (d *Downloader) staticBuilds(ctx context.Context, osName, archName string) (map[string]staticRelease, error) {
	var index []struct {
		Name string `json:"name"`
	}
	if err := download.JSON(ctx, d.Client, d.StaticBase+"/?format=json", &index); err != nil {
		return nil, err
	}
	published := map[string]bool{}
	for _, e := range index {
		published[e.Name] = true
	}
	out := map[string]staticRelease{}
	for name := range published {
		m := staticFPM.FindStringSubmatch(name)
		if m == nil || m[4] != osName || m[5] != archName {
			continue
		}
		var b staticRelease
		b.patch, _ = strconv.Atoi(m[2])
		b.rebuild, _ = strconv.Atoi(m[3])
		cli := b.file(m[1], "cli", osName, archName)
		if !published[cli] || !published[name+".sha256"] || !published[cli+".sha256"] {
			continue
		}
		if have, ok := out[m[1]]; !ok || b.newer(have) {
			out[m[1]] = b
		}
	}
	return out, nil
}

var sha256Hex = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// staticSum reads the checksum published beside a build.
func (d *Downloader) staticSum(ctx context.Context, name string) (string, error) {
	body, err := download.Text(ctx, d.Client, d.StaticBase+"/"+name+".sha256", 1<<10)
	if err != nil {
		return "", err
	}
	if f := strings.Fields(body); len(f) > 0 && sha256Hex.MatchString(f[0]) {
		return f[0], nil
	}
	// WARNING: download.File skips the check for an empty checksum.
	return "", fmt.Errorf("%s.sha256 holds no SHA-256 checksum", name)
}

// installStatic fetches the php-fpm and php CLI tarballs for one platform.
func (d *Downloader) installStatic(ctx context.Context, goos, goarch, version, destDir, tmp string) (string, error) {
	osName, archName, err := staticPlatform(goos, goarch)
	if err != nil {
		return "", err
	}
	builds, err := d.staticBuilds(ctx, osName, archName)
	if err != nil {
		return "", err
	}
	build, ok := builds[version]
	if !ok {
		return "", fmt.Errorf("no PHP %s build is published for %s-%s", version, osName, archName)
	}

	for _, kind := range []struct{ sapi, binary string }{{"fpm", "php-fpm"}, {"cli", "php"}} {
		name := build.file(version, kind.sapi, osName, archName)
		sum, err := d.staticSum(ctx, name)
		if err != nil {
			return "", err
		}
		archive := filepath.Join(tmp, name)
		if _, err := download.File(ctx, d.Client, d.StaticBase+"/"+name, archive, sum); err != nil {
			return "", err
		}
		if err := download.UntarGz(archive, destDir, kind.binary); err != nil {
			return "", err
		}
		bin := filepath.Join(destDir, kind.binary)
		if _, err := os.Stat(bin); err != nil {
			return "", fmt.Errorf("%s did not contain %s", name, kind.binary)
		}
		if err := os.Chmod(bin, 0o755); err != nil {
			return "", err
		}
	}
	return build.full(version), writeStaticINI(destDir)
}

// staticBuild is what installStatic leaves in a version's folder.
var staticBuild = []string{"php", "php-fpm"}

// staticINI is the php.ini written beside a StaticPHP build.
func staticINI() string {
	return "; Settings for this PHP version only. config/php.ini applies to every version and overrides them.\nswoole.use_shortname = Off\n"
}

func writeStaticINI(dir string) error {
	return os.WriteFile(filepath.Join(dir, "php.ini"), []byte(staticINI()), 0o644)
}

// Downloaded reports whether dir holds a build Wharf downloaded and nothing a
// user added that an update would have to guess about.
func Downloaded(dir string) bool {
	if runtime.GOOS == "windows" {
		// INFO: The official zip holds dozens of files; Wharf's php.ini tells its
		// own copy from one the user unpacked there.
		ini, err := os.ReadFile(filepath.Join(dir, "php.ini"))
		return err == nil && strings.HasPrefix(string(ini), windowsINIHeader)
	}
	names, err := visibleNames(dir)
	if err != nil {
		return false
	}
	names = slices.DeleteFunc(names, func(n string) bool { return n == "php.ini" })
	return slices.Equal(names, staticBuild)
}

// visibleNames lists a folder, sorted, without dot files: Finder's .DS_Store.
func visibleNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// EnsureStaticINI writes staticINI into a folder holding only a downloaded
// build; any other folder is left alone, as its own php.ini could be hidden.
func EnsureStaticINI(dir string) (bool, error) {
	names, err := visibleNames(dir)
	if err != nil {
		return false, err
	}
	if !slices.Equal(names, staticBuild) {
		return false, nil
	}
	return true, writeStaticINI(dir)
}

// windowsRelease is one minor version in windows.php.net's releases.json.
// Build variants are keyed like "nts-vs17-x64", each with a zip and its
// SHA-256.
type windowsRelease map[string]any

// installWindows fetches the official non-thread-safe x64 build. NTS is the
// build meant for FastCGI; x64 also runs on Windows on ARM, which has no
// build of its own.
func (d *Downloader) installWindows(ctx context.Context, version, destDir, tmp string) (string, error) {
	var index map[string]windowsRelease
	if err := download.JSON(ctx, d.Client, d.WindowsBase+"/releases.json", &index); err != nil {
		return "", err
	}
	rel, ok := index[version]
	if !ok {
		return "", fmt.Errorf("no PHP %s build is published for Windows", version)
	}
	full, _ := rel["version"].(string)

	// INFO: Keys in order, the newest compiler last, so the build is the same on
	// every run when an index lists more than one.
	keys := slices.Sorted(maps.Keys(rel))
	var zipPath, sum string
	for _, key := range keys {
		if !strings.HasPrefix(key, "nts-") || !strings.HasSuffix(key, "-x64") {
			continue
		}
		variant, _ := rel[key].(map[string]any)
		z, _ := variant["zip"].(map[string]any)
		zipPath, _ = z["path"].(string)
		sum, _ = z["sha256"].(string)
	}
	if zipPath == "" {
		return "", fmt.Errorf("no PHP %s build is published for Windows x64", version)
	}

	archive := filepath.Join(tmp, filepath.Base(zipPath))
	if _, err := download.File(ctx, d.Client, d.WindowsBase+"/"+zipPath, archive, sum); err != nil {
		return "", err
	}
	if err := download.Unzip(archive, destDir); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(destDir, "php-cgi.exe")); err != nil {
		return "", fmt.Errorf("%s did not contain php-cgi.exe", filepath.Base(zipPath))
	}
	// WARNING: The Windows build loads its extensions from DLLs, and without a
	// php.ini it loads none — Kirby would not boot. PHP looks for php.ini
	// beside the binary, so one is written there. extension_dir is not in
	// it: the folder is renamed after this returns, so the daemon passes the
	// real location when it starts php-cgi.
	return full, os.WriteFile(filepath.Join(destDir, "php.ini"), []byte(windowsINI()), 0o644)
}

// Extensions are loaded by a PHP whose extensions are separate files — the
// Windows build, or one adopted without a php.ini — so it serves what a
// static build has built in.
//
// WARNING: exif after mbstring, which it uses when loaded.
var Extensions = []string{
	"curl", "fileinfo", "gd", "intl", "mbstring", "exif", "mysqli",
	"openssl", "pdo_mysql", "pdo_sqlite", "sqlite3", "zip",
}

const windowsINIHeader = "; Written by Wharf when it downloaded this build."

func windowsINI() string {
	var sb strings.Builder
	sb.WriteString(windowsINIHeader + " Edit freely.\n")
	for _, ext := range Extensions {
		fmt.Fprintf(&sb, "extension=%s\n", ext)
	}
	return sb.String()
}

// ExtensionArgs loads Extensions into a PHP found without a php.ini of its
// own (php-runtime.feature, "A PHP found without a php.ini loads the common
// extensions"). Arguments, not a file: the folder is not Wharf's to change.
func ExtensionArgs(binDir, userINI string) []string {
	if _, err := os.Stat(filepath.Join(binDir, "php.ini")); err == nil || os.Getenv("PHPRC") != "" {
		return nil
	}
	// WARNING: An extension loaded twice makes PHP warn on every start.
	loaded := iniExtensions(userINI)
	var args []string
	for _, ext := range Extensions {
		if loaded[ext] {
			continue
		}
		if _, err := os.Stat(filepath.Join(binDir, "ext", "php_"+ext+".dll")); err != nil {
			continue
		}
		args = append(args, "-d", "extension="+ext)
	}
	return args
}

// iniExtensions names the extensions a php.ini loads: "curl",
// "php_curl.dll" and a full path are one extension.
func iniExtensions(path string) map[string]bool {
	out := map[string]bool{}
	body, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(body), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "extension" {
			continue
		}
		value, _, _ = strings.Cut(value, ";")
		name := strings.Trim(strings.TrimSpace(value), `"'`)
		name = name[strings.LastIndexAny(name, `/\`)+1:]
		name = strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(name), ".dll"), ".so")
		out[strings.TrimPrefix(name, "php_")] = true
	}
	return out
}
