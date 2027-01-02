package php

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func tarGz(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte(body))
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// staticIndex lists builds the way the download source does, each with its
// checksum beside it.
func staticIndex(names ...string) []byte {
	var index []map[string]string
	for _, n := range names {
		index = append(index, map[string]string{"name": n}, map[string]string{"name": n + ".sha256"})
	}
	b, _ := json.Marshal(index)
	return b
}

// publish adds a build and its checksum to what the server holds.
func (f *files) publish(name string, body []byte) {
	sum := sha256.Sum256(body)
	f.body["/"+name] = body
	f.body["/"+name+".sha256"] = []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")
}

// files serves a fixed set of paths and records which were asked for.
type files struct {
	body map[string][]byte
	hits []string
}

func (f *files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Path
	if r.URL.RawQuery != "" {
		key += "?" + r.URL.RawQuery
	}
	f.hits = append(f.hits, key)
	b, ok := f.body[key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(b)
}

func TestTheStaticBuildIsTheNewestPatchForThisPlatform(t *testing.T) {
	srv := &files{body: map[string][]byte{"/?format=json": staticIndex(
		"php-8.4.9-fpm-macos-aarch64.tar.gz", "php-8.4.9-cli-macos-aarch64.tar.gz",
		"php-8.4.12-fpm-macos-aarch64.tar.gz", "php-8.4.12-cli-macos-aarch64.tar.gz",
		"php-8.4.12-1-fpm-macos-aarch64.tar.gz", "php-8.4.12-1-cli-macos-aarch64.tar.gz", // INFO: its rebuild
		"php-8.4.30-fpm-linux-x86_64.tar.gz", "php-8.4.30-cli-linux-x86_64.tar.gz", // INFO: another platform
		"php-8.5.1-fpm-macos-aarch64.tar.gz", "php-8.5.1-cli-macos-aarch64.tar.gz", // INFO: another version
	)}}
	srv.publish("php-8.4.12-1-fpm-macos-aarch64.tar.gz", tarGz(t, "php-fpm", "fpm"))
	srv.publish("php-8.4.12-1-cli-macos-aarch64.tar.gz", tarGz(t, "./php", "cli"))
	ts := httptest.NewServer(srv)
	defer ts.Close()

	d := &Downloader{StaticBase: ts.URL, GOOS: "darwin", GOARCH: "arm64"}
	dest := t.TempDir()
	full, err := d.Install(context.Background(), "8.4", dest)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if full != "8.4.12" {
		t.Fatalf("installed %s, want the newest patch 8.4.12", full)
	}
	for _, name := range []string{"php-fpm", "php"} {
		info, err := os.Stat(filepath.Join(dest, name))
		if err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
		// INFO: Windows keeps no executable bit to check.
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
			t.Fatalf("%s is not executable", name)
		}
	}
}

func TestLatestNamesTheNewestReleaseOfEachVersion(t *testing.T) {
	index := staticIndex(
		"php-8.4.9-fpm-macos-aarch64.tar.gz", "php-8.4.9-cli-macos-aarch64.tar.gz",
		"php-8.4.12-fpm-macos-aarch64.tar.gz", "php-8.4.12-cli-macos-aarch64.tar.gz",
		"php-8.4.30-fpm-linux-x86_64.tar.gz", "php-8.4.30-cli-linux-x86_64.tar.gz", // INFO: another platform
		"php-8.5.1-fpm-macos-aarch64.tar.gz", "php-8.5.1-cli-macos-aarch64.tar.gz",
		"php-8.5.2-cli-macos-aarch64.tar.gz", // INFO: no FPM: cannot serve
		"php-8.5.3-fpm-macos-aarch64.tar.gz", // INFO: no CLI: still being published
	)
	releases, _ := json.Marshal(map[string]any{
		"8.4": map[string]any{"version": "8.4.25"},
		"8.5": map[string]any{"version": "8.5.3"},
	})
	ts := httptest.NewServer(&files{body: map[string][]byte{
		"/?format=json":  index,
		"/releases.json": releases,
	}})
	defer ts.Close()

	for _, c := range []struct {
		goos, goarch string
		want         map[string]string
	}{
		{"darwin", "arm64", map[string]string{"8.4": "8.4.12", "8.5": "8.5.1"}},
		{"windows", "amd64", map[string]string{"8.4": "8.4.25", "8.5": "8.5.3"}},
	} {
		d := &Downloader{StaticBase: ts.URL, WindowsBase: ts.URL, GOOS: c.goos, GOARCH: c.goarch}
		got, err := d.Latest(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", c.goos, err)
		}
		if len(got) != len(c.want) || got["8.4"] != c.want["8.4"] || got["8.5"] != c.want["8.5"] {
			t.Fatalf("%s: latest = %v, want %v", c.goos, got, c.want)
		}
	}
}

func TestAnIndexWithoutBuildsIsAnError(t *testing.T) {
	ts := httptest.NewServer(&files{body: map[string][]byte{
		"/?format=json":  []byte(`[{"name":"php-8.5.1-fpm-linux-x86_64.tar.gz"}]`),
		"/releases.json": []byte(`{}`),
	}})
	defer ts.Close()
	for _, goos := range []string{"darwin", "windows"} {
		d := &Downloader{StaticBase: ts.URL, WindowsBase: ts.URL, GOOS: goos, GOARCH: "arm64"}
		if got, err := d.Latest(context.Background()); !errors.Is(err, ErrDownload) {
			t.Errorf("%s: latest = %v, err = %v, want ErrDownload", goos, got, err)
		}
	}
}

// The body is php.net's own answer of 2026-12-29, shortened.
func TestTheTimelineIsReadFromPHPNet(t *testing.T) {
	ts := httptest.NewServer(&files{body: map[string][]byte{
		"/branches": []byte(`[
{"branch":"8.6","latest":"8.6.1","state":"stable","initial_release":"2026-11-19T00:00:00+00:00","active_support_end":"2028-12-31T00:00:00+00:00","security_support_end":"2030-12-31T00:00:00+00:00"},
{"branch":"8.5","latest":"8.5.14","state":"stable","initial_release":"2025-11-20T00:00:00+00:00","active_support_end":"2027-12-31T00:00:00+00:00","security_support_end":"2029-12-31T00:00:00+00:00"},
{"branch":"7.4","latest":"7.4.33","state":"eol","initial_release":"2019-11-28T00:00:00+00:00","active_support_end":"2021-11-28T00:00:00+00:00","security_support_end":"2022-11-28T00:00:00+00:00"},
{"branch":"3.0","latest":"3.0.x (latest)","state":null,"initial_release":null,"active_support_end":null,"security_support_end":"2000-10-20T00:00:00+00:00"}]`),
		"/empty":   []byte(`[]`),
		"/renamed": []byte(`[{"version":"8.6"}]`),
		"/html":    []byte(`<!doctype html>`),
	}})
	defer ts.Close()

	got, err := (&Downloader{BranchesURL: ts.URL + "/branches"}).Timeline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Version != "8.5" || got[1].Version != "8.6" {
		t.Fatalf("timeline = %+v, want 8.5 and 8.6", got)
	}
	if s := got.StatusAt("8.6", at("2029-06-01")); s != StatusSecurity {
		t.Fatalf("8.6 is %s in 2029-06, want security", s)
	}
	for _, path := range []string{"/empty", "/renamed", "/html", "/missing"} {
		if got, err := (&Downloader{BranchesURL: ts.URL + path}).Timeline(context.Background()); !errors.Is(err, ErrDownload) {
			t.Errorf("%s: timeline = %v, err = %v, want ErrDownload", path, got, err)
		}
	}
}

func TestAnOfflineDownloadIsReportedAsSuch(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusServiceUnavailable)
	}))
	defer ts.Close()

	d := &Downloader{StaticBase: ts.URL, WindowsBase: ts.URL, GOOS: "linux", GOARCH: "amd64"}
	if _, err := d.Install(context.Background(), "8.4", t.TempDir()); !errors.Is(err, ErrDownload) {
		t.Fatalf("err = %v, want ErrDownload", err)
	}
}

func TestAPlatformWithoutABuildSaysSo(t *testing.T) {
	d := &Downloader{GOOS: "freebsd", GOARCH: "amd64"}
	_, err := d.Install(context.Background(), "8.4", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "freebsd") {
		t.Fatalf("err = %v, want it to name the platform", err)
	}
}

func windowsZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"php.exe", "php-cgi.exe", "ext/php_mbstring.dll"} {
		w, _ := zw.Create(name)
		w.Write([]byte(name))
	}
	zw.Close()
	return buf.Bytes()
}

func TestTheWindowsBuildIsVerifiedAndGetsAPHPIni(t *testing.T) {
	archive := windowsZip(t)
	sum := sha256.Sum256(archive)
	releases := map[string]any{
		"8.4": map[string]any{
			"version": "8.4.25",
			"ts-vs17-x64": map[string]any{
				"zip": map[string]string{"path": "php-8.4.25-Win32-vs17-x64.zip", "sha256": "ignored"},
			},
			"nts-vs17-x64": map[string]any{
				"zip": map[string]string{"path": "php-8.4.25-nts-Win32-vs17-x64.zip", "sha256": hex.EncodeToString(sum[:])},
			},
		},
	}
	index, _ := json.Marshal(releases)
	srv := &files{body: map[string][]byte{
		"/releases.json":                     index,
		"/php-8.4.25-nts-Win32-vs17-x64.zip": archive,
	}}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// INFO: Windows on ARM runs the x64 build: there is no other.
	d := &Downloader{WindowsBase: ts.URL, GOOS: "windows", GOARCH: "arm64"}
	dest := t.TempDir()
	full, err := d.Install(context.Background(), "8.4", dest)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if full != "8.4.25" {
		t.Fatalf("installed %s, want 8.4.25", full)
	}
	for _, name := range []string{"php-cgi.exe", "ext/php_mbstring.dll", "php.ini"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	ini, _ := os.ReadFile(filepath.Join(dest, "php.ini"))
	if !strings.Contains(string(ini), "extension=mbstring") {
		t.Fatalf("php.ini does not load Kirby's extensions:\n%s", ini)
	}

	// INFO: A tampered archive is refused.
	srv.body["/php-8.4.25-nts-Win32-vs17-x64.zip"] = append(archive, 0)
	if _, err := d.Install(context.Background(), "8.4", t.TempDir()); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v, want a checksum mismatch", err)
	}
}

func TestDownloadableLeavesOutEndOfLifeReleases(t *testing.T) {
	got := BuiltIn.Downloadable(at("2026-03-01"), nil)
	want := []string{"8.5", "8.4", "8.3", "8.2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Downloadable = %v, want %v", got, want)
	}
}

// features/php-runtime.feature — "A PHP found without a php.ini loads the
// common extensions"
func TestAPHPFoundWithoutAPHPIniLoadsTheCommonExtensions(t *testing.T) {
	t.Setenv("PHPRC", "")
	dir := t.TempDir()
	ext := filepath.Join(dir, "ext")
	if err := os.MkdirAll(ext, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"curl", "mbstring", "openssl", "xdebug"} {
		os.WriteFile(filepath.Join(ext, "php_"+name+".dll"), nil, 0o644)
	}
	userINI := filepath.Join(t.TempDir(), "php.ini")
	os.WriteFile(userINI, []byte("; extension=openssl\nextension = \"C:\\php\\ext\\php_mbstring.dll\" ; mine\n"), 0o644)

	// INFO: Then it loads the extensions a downloaded build loads — those it
	// holds; mbstring is already in config/php.ini.
	got := ExtensionArgs(dir, userINI)
	want := []string{"-d", "extension=curl", "-d", "extension=openssl"}
	if !slices.Equal(got, want) {
		t.Fatalf("args = %q, want %q", got, want)
	}

	// INFO: And nothing in that folder is changed.
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("the PHP folder holds %d entries, want only ext", len(entries))
	}

	os.WriteFile(filepath.Join(dir, "php.ini"), []byte("extension=curl\n"), 0o644)
	if got := ExtensionArgs(dir, userINI); got != nil {
		t.Fatalf("a build with a php.ini got %q", got)
	}
	os.Remove(filepath.Join(dir, "php.ini"))
	t.Setenv("PHPRC", dir)
	if got := ExtensionArgs(dir, userINI); got != nil {
		t.Fatalf("a build under PHPRC got %q", got)
	}
}

// features/php-runtime.feature — "A downloaded build already carries intl and imagick"
func TestADownloadedBuildAlreadyCarriesIntlAndImagick(t *testing.T) {
	// WARNING: "common" lacks intl and imagick (issue #5). The set's README
	// lists its extensions; this pins the choice of set, since the
	// extensions are compiled into the binary and cannot be checked offline.
	base := NewDownloader().StaticBase
	if !strings.HasSuffix(base, "/php-bin/bulk") {
		t.Fatalf("PHP is downloaded from %s, want StaticPHP's bulk set", base)
	}
}

// features/php-runtime.feature — "A downloaded build leaves go() and defer()
// to the project"
func TestADownloadedBuildLeavesGoAndDeferToTheProject(t *testing.T) {
	fpm, cli := "php-8.4.12-fpm-linux-x86_64.tar.gz", "php-8.4.12-cli-linux-x86_64.tar.gz"
	srv := &files{body: map[string][]byte{"/?format=json": staticIndex(fpm, cli)}}
	srv.publish(fpm, tarGz(t, "php-fpm", "fpm"))
	srv.publish(cli, tarGz(t, "php", "cli"))
	ts := httptest.NewServer(srv)
	defer ts.Close()

	d := &Downloader{StaticBase: ts.URL, GOOS: "linux", GOARCH: "amd64"}
	dest := t.TempDir()
	if _, err := d.Install(context.Background(), "8.4", dest); err != nil {
		t.Fatalf("install: %v", err)
	}

	// INFO: Then php.ini beside the binaries turns off swoole.use_shortname
	ini, err := os.ReadFile(filepath.Join(dest, "php.ini"))
	if err != nil {
		t.Fatalf("no php.ini beside the build: %v", err)
	}
	if !strings.Contains(string(ini), "swoole.use_shortname = Off") {
		t.Fatalf("php.ini does not turn off Swoole's short names:\n%s", ini)
	}
}

// features/php-runtime.feature — "A build downloaded by an earlier Wharf gets
// its php.ini on the next start"
func TestEnsureStaticINIWritesOnlyIntoADownloadedBuild(t *testing.T) {
	stage := func(names ...string) string {
		dir := t.TempDir()
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	// INFO: .DS_Store does not count.
	downloaded := stage("php", "php-fpm", ".DS_Store")
	if wrote, err := EnsureStaticINI(downloaded); err != nil || !wrote {
		t.Fatalf("a downloaded build got no php.ini (wrote %v, err %v)", wrote, err)
	}
	got, _ := os.ReadFile(filepath.Join(downloaded, "php.ini"))
	if string(got) != staticINI() {
		t.Fatalf("php.ini is not what a download writes:\n%s", got)
	}

	for _, names := range [][]string{
		{"php", "php-fpm", "php-cgi"},
		{"php", "php-fpm", "php.ini-development"},
		{"php-fpm"},
	} {
		dir := stage(names...)
		if wrote, err := EnsureStaticINI(dir); err != nil || wrote {
			t.Fatalf("%v: wrote %v, err %v — want it left as it is", names, wrote, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "php.ini")); err == nil {
			t.Fatalf("%v: a php.ini was written into a folder Wharf did not download", names)
		}
	}
}

// features/php-runtime.feature — "A downloaded build is checked against its
// published checksum"
func TestADownloadedBuildIsCheckedAgainstItsPublishedChecksum(t *testing.T) {
	fpm, cli := "php-8.4.12-fpm-linux-x86_64.tar.gz", "php-8.4.12-cli-linux-x86_64.tar.gz"
	var index []map[string]string
	json.Unmarshal(staticIndex(fpm, cli), &index)
	// INFO: A newer build without checksums is passed over.
	for _, n := range []string{"php-8.4.13-fpm-linux-x86_64.tar.gz", "php-8.4.13-cli-linux-x86_64.tar.gz"} {
		index = append(index, map[string]string{"name": n})
	}
	body, _ := json.Marshal(index)
	srv := &files{body: map[string][]byte{"/?format=json": body}}
	srv.publish(fpm, tarGz(t, "php-fpm", "fpm"))
	srv.publish(cli, tarGz(t, "php", "cli"))
	ts := httptest.NewServer(srv)
	defer ts.Close()

	d := &Downloader{StaticBase: ts.URL, GOOS: "linux", GOARCH: "amd64"}
	if full, err := d.Install(context.Background(), "8.4", t.TempDir()); err != nil || full != "8.4.12" {
		t.Fatalf("installed %s, err = %v, want 8.4.12", full, err)
	}
	for _, sum := range []string{strings.Repeat("0", 64), "", "<html>"} {
		srv.body["/"+cli+".sha256"] = []byte(sum)
		if _, err := d.Install(context.Background(), "8.4", t.TempDir()); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Fatalf("with checksum %q: err = %v, want it refused", sum, err)
		}
	}
}

func TestDownloadedKnowsWharfsOwnBuilds(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(CLIName(), "x")
	write(FastCGIName(), "x")
	ini := staticINI()
	if runtime.GOOS == "windows" {
		ini = windowsINI()
	}
	write("php.ini", ini+"memory_limit = 1G\n")
	if !Downloaded(dir) {
		t.Fatal("Wharf's own build is not recognised")
	}
	if runtime.GOOS == "windows" {
		write("php.ini", "memory_limit = 1G\n")
	} else {
		write("php-config", "x")
	}
	if Downloaded(dir) {
		t.Fatal("a build the user put there is taken for Wharf's own")
	}
}
