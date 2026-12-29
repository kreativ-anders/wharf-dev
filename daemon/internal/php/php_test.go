package php

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func at(s string) time.Time { return date(s) }

func TestStatusAtTracksTheSupportTimeline(t *testing.T) {
	cases := []struct {
		version string
		when    string
		want    Status
	}{
		{"8.3", "2023-06-01", StatusUnreleased},
		{"8.3", "2024-06-01", StatusActive},
		{"8.3", "2026-06-01", StatusSecurity},
		{"8.3", "2028-06-01", StatusEndOfLife},
		{"8.1", "2026-06-01", StatusEndOfLife},
		{"7.4", "2026-06-01", StatusUnknown},
	}
	for _, c := range cases {
		if got := BuiltIn.StatusAt(c.version, at(c.when)); got != c.want {
			t.Errorf("StatusAt(%s, %s) = %s, want %s", c.version, c.when, got, c.want)
		}
	}
}

func TestRecommendedIsTheNewestActivelySupportedRelease(t *testing.T) {
	// INFO: Between 8.4's release and 8.5's, 8.4 is the newest in active support.
	if got := BuiltIn.Recommended(at("2025-06-01"), nil); got != "8.4" {
		t.Errorf("Recommended(2025-06-01) = %s, want 8.4", got)
	}
	// INFO: Once 8.5 is out, it takes over.
	if got := BuiltIn.Recommended(at("2026-03-01"), nil); got != "8.5" {
		t.Errorf("Recommended(2026-03-01) = %s, want 8.5", got)
	}
	// INFO: An unreleased version is never recommended, however new the table is.
	if got := BuiltIn.Recommended(at("2024-01-01"), nil); got != "8.3" {
		t.Errorf("Recommended(2024-01-01) = %s, want 8.3", got)
	}
}

func TestPreferredChoosesFromWhatIsInstalled(t *testing.T) {
	now := at("2026-03-01") // INFO: 8.4 and 8.5 active; 8.2 and 8.3 security; 8.1 EOL

	if got := BuiltIn.Preferred([]string{"8.1", "8.3", "8.4"}, now); got != "8.4" {
		t.Errorf("Preferred = %s, want the actively supported 8.4", got)
	}
	// INFO: With nothing active installed, the newest still getting security fixes.
	if got := BuiltIn.Preferred([]string{"8.1", "8.2", "8.3"}, now); got != "8.3" {
		t.Errorf("Preferred = %s, want 8.3", got)
	}
	// INFO: Only end-of-life builds: still better than nothing, and the GUI says so.
	if got := BuiltIn.Preferred([]string{"8.1"}, now); got != "8.1" {
		t.Errorf("Preferred = %s, want 8.1", got)
	}
	if got := BuiltIn.Preferred(nil, now); got != "" {
		t.Errorf("Preferred(nothing) = %q, want empty so the caller falls back", got)
	}
}

func TestVersionsSortNumerically(t *testing.T) {
	got := []string{"8.9", "8.10", "8.2"}
	Sort(got)
	want := []string{"8.2", "8.9", "8.10"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Sort = %v, want %v", got, want)
		}
	}
}

func TestMinor(t *testing.T) {
	for in, want := range map[string]string{"8.3.14": "8.3", "8.3": "8.3", "8": "8", " 8.4.1 ": "8.4"} {
		if got := Minor(in); got != want {
			t.Errorf("Minor(%q) = %q, want %q", in, got, want)
		}
	}
}

// The release table is the one thing here that ages; a self-inconsistent entry
// would silently distort every recommendation.
func TestReleaseTableIsConsistent(t *testing.T) {
	for i, r := range BuiltIn {
		if !r.Released.Before(r.ActiveUntil) || !r.ActiveUntil.Before(r.SecurityUntil) {
			t.Errorf("%s: dates out of order: released %s, active until %s, security until %s",
				r.Version, r.Released, r.ActiveUntil, r.SecurityUntil)
		}
		if i > 0 && !Less(BuiltIn[i-1].Version, r.Version) {
			t.Errorf("BuiltIn is not ordered oldest first at %s", r.Version)
		}
	}
	if _, ok := BuiltIn.Known(MinimumForKirby); !ok {
		t.Errorf("MinimumForKirby %s is not in the release table", MinimumForKirby)
	}
}

func TestDetectFindsVendoredBuilds(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "php")
	stub(t, filepath.Join(vendor, "8.3", FastCGIName()))
	stub(t, filepath.Join(vendor, "8.3", CLIName()))
	stub(t, filepath.Join(vendor, "8.1", FastCGIName()))
	// INFO: A folder with nothing usable in it is not an installation.
	if err := os.MkdirAll(filepath.Join(vendor, "8.0"), 0o755); err != nil {
		t.Fatal(err)
	}

	d := &Detector{
		VendorDir:  vendor,
		Candidates: []string{},
		Probe:      func(context.Context, string) (string, error) { return "8.3.14", nil },
	}
	got := d.Detect(context.Background())

	if len(got) != 2 {
		t.Fatalf("detected %+v, want 8.3 and 8.1", got)
	}
	// INFO: Newest first, so the picker's default sits at the top.
	if got[0].Version != "8.3" || got[1].Version != "8.1" {
		t.Fatalf("order = %s, %s; want newest first", got[0].Version, got[1].Version)
	}
	if got[0].FullVersion != "8.3.14" {
		t.Errorf("full version = %q, want the probed 8.3.14", got[0].FullVersion)
	}
	if got[0].Source != "vendored" || !got[0].Servable() {
		t.Errorf("install = %+v, want a servable vendored build", got[0])
	}
}

func TestDetectAdoptsSystemInstalls(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	cli := filepath.Join(bin, CLIName())
	stub(t, cli)
	stub(t, filepath.Join(bin, FastCGIName()))

	d := &Detector{
		VendorDir:  filepath.Join(dir, "none"),
		Candidates: []string{cli},
		Probe:      func(context.Context, string) (string, error) { return "8.4.3", nil },
	}
	got := d.Detect(context.Background())
	if len(got) != 1 {
		t.Fatalf("detected %+v, want one system install", got)
	}
	if got[0].Source != "system" || got[0].Version != "8.4" || !got[0].Servable() {
		t.Fatalf("install = %+v", got[0])
	}
}

// features/php-terminal.feature — "Wharf's own folder is not adopted as another PHP"
func TestDetectPassesOverWharfsPathFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bin/path holds php.cmd on Windows, which is never a php.exe candidate")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "machine", "bin")
	cli := filepath.Join(bin, CLIName())
	stub(t, cli)
	stub(t, filepath.Join(bin, FastCGIName()))
	pathDir := filepath.Join(dir, "Wharf", "bin", "path")
	if err := os.MkdirAll(pathDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(pathDir, CLIName())
	if err := os.Symlink(cli, link); err != nil {
		t.Fatal(err)
	}

	d := &Detector{
		VendorDir: filepath.Join(dir, "none"),
		// INFO: The link first, as PATH would name it before the real folder.
		Candidates: []string{link, cli},
		PathDir:    pathDir,
		Probe:      func(context.Context, string) (string, error) { return "8.4.3", nil },
	}
	got := d.Detect(context.Background())
	if len(got) != 1 || got[0].Dir != bin {
		t.Fatalf("detected %+v, want only the install in %s", got, bin)
	}
}

// features/php-terminal.feature — "Wharf's own folder is not adopted as another PHP"
//
// The folder on PATH is the one another Wharf switched "Use in terminal" on
// in, holding a link into its own bin/php. Adopted, it was listed as PHP
// found on the machine and could not be selected, having no php-fpm.
func TestDetectPassesOverAnotherWharfsPathFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bin/path holds php.cmd on Windows, which is never a php.exe candidate")
	}
	dir := t.TempDir()
	vendor := filepath.Join(dir, "Wharf", "bin", "php")
	stub(t, filepath.Join(vendor, "8.5", CLIName()))
	stub(t, filepath.Join(vendor, "8.5", FastCGIName()))

	other := filepath.Join(dir, "elsewhere", "root", "bin")
	stub(t, filepath.Join(other, "php", "8.4", CLIName()))
	if err := os.MkdirAll(filepath.Join(other, "path"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(other, "path", CLIName())
	if err := os.Symlink(filepath.Join(other, "php", "8.4", CLIName()), link); err != nil {
		t.Fatal(err)
	}

	d := &Detector{
		VendorDir:  vendor,
		Candidates: []string{link},
		PathDir:    filepath.Join(dir, "Wharf", "bin", "path"),
		Probe: func(_ context.Context, bin string) (string, error) {
			if strings.Contains(bin, "8.5") {
				return "8.5.8", nil
			}
			return "8.4.23", nil
		},
	}
	got := d.Detect(context.Background())
	if len(got) != 1 || got[0].Version != "8.5" {
		t.Fatalf("detected %+v, want only the vendored 8.5", got)
	}
}

// A vendored build and a system build of the same version are one entry, and
// the tool's own copy wins.
func TestVendoredBuildsBeatSystemOnes(t *testing.T) {
	dir := t.TempDir()
	vendor := filepath.Join(dir, "vendor", "php")
	stub(t, filepath.Join(vendor, "8.4", FastCGIName()))

	sysBin := filepath.Join(dir, "usr", "bin")
	sysCLI := filepath.Join(sysBin, CLIName())
	stub(t, sysCLI)
	stub(t, filepath.Join(sysBin, FastCGIName()))

	d := &Detector{
		VendorDir:  vendor,
		Candidates: []string{sysCLI},
		Probe:      func(context.Context, string) (string, error) { return "8.4.3", nil },
	}
	got := d.Detect(context.Background())
	if len(got) != 1 {
		t.Fatalf("detected %+v, want one entry for 8.4", got)
	}
	if got[0].Source != "vendored" {
		t.Fatalf("source = %s, want the vendored build to win", got[0].Source)
	}
}

// A CLI-only install is reported but cannot serve: nginx needs FastCGI.
func TestCLIOnlyInstallIsNotServable(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "bin", CLIName())
	stub(t, cli)

	d := &Detector{
		VendorDir:  filepath.Join(dir, "none"),
		Candidates: []string{cli},
		Probe:      func(context.Context, string) (string, error) { return "8.4.3", nil },
	}
	got := d.Detect(context.Background())
	if len(got) != 1 || got[0].Servable() {
		t.Fatalf("install = %+v, want a listed but unservable entry", got)
	}
}

func stub(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	mode := os.FileMode(0o755)
	if runtime.GOOS == "windows" {
		mode = 0o644
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
}

func rel(v, released, active, security string) Release {
	return Release{v, date(released), date(active), date(security)}
}

func TestATimelineIsBroughtUpToDateByANewerOne(t *testing.T) {
	got := BuiltIn.With(Timeline{
		rel("8.10", "2030-11-20", "2032-12-31", "2034-12-31"),
		rel("8.6", "2026-11-19", "2028-12-31", "2030-12-31"),
		rel("8.3", "2023-11-23", "2025-12-31", "2028-06-30"), // INFO: extended
		rel("7.4", "2019-11-28", "2021-11-28", "2022-11-28"), // INFO: older than Kirby runs on
		rel("../x", "2026-11-19", "2028-12-31", "2030-12-31"),
		rel("8.7", "2028-12-31", "2026-11-19", "2030-12-31"), // INFO: dates out of order
		{Version: "8.8"},
	})
	var versions []string
	for _, r := range got {
		versions = append(versions, r.Version)
	}
	if want := []string{"8.1", "8.2", "8.3", "8.4", "8.5", "8.6", "8.10"}; !slices.Equal(versions, want) {
		t.Fatalf("versions = %v, want %v", versions, want)
	}
	if s := got.StatusAt("8.3", at("2028-03-01")); s != StatusSecurity {
		t.Fatalf("8.3 is %s in 2028-03, want the newer date to count", s)
	}
	if s := BuiltIn.StatusAt("8.3", at("2028-03-01")); s != StatusEndOfLife {
		t.Fatalf("With changed the built-in timeline: 8.3 is %s", s)
	}
}

func TestOnlyVersionsWithABuildAreDownloadable(t *testing.T) {
	timeline := BuiltIn.With(Timeline{rel("8.6", "2026-11-19", "2028-12-31", "2030-12-31")})
	now := at("2026-12-29")
	for _, c := range []struct {
		name        string
		builds      []string
		want        []string
		recommended string
	}{
		{"nobody looked yet", nil, []string{"8.5", "8.4", "8.3", "8.2"}, "8.5"},
		{"8.6 has a build", []string{"8.1", "8.3", "8.4", "8.5", "8.6"}, []string{"8.6", "8.5", "8.4", "8.3"}, "8.6"},
		{"8.6 has none", []string{"8.4", "8.5"}, []string{"8.5", "8.4"}, "8.5"},
		{"only a security release has one", []string{"8.3"}, []string{"8.3"}, "8.3"},
		{"a build php.net does not know", []string{"8.5", "9.9"}, []string{"8.5"}, "8.5"},
	} {
		if got := timeline.Downloadable(now, c.builds); !slices.Equal(got, c.want) {
			t.Errorf("%s: Downloadable = %v, want %v", c.name, got, c.want)
		}
		if got := timeline.Recommended(now, c.builds); got != c.recommended {
			t.Errorf("%s: Recommended = %s, want %s", c.name, got, c.recommended)
		}
	}
	// INFO: A release announced for the future is not offered before its day.
	if got := timeline.Downloadable(at("2026-11-01"), []string{"8.5", "8.6"}); slices.Contains(got, "8.6") {
		t.Errorf("8.6 is offered before its release: %v", got)
	}
}
