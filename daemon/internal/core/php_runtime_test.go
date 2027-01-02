package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kreativ-anders/wharf-dev/daemon/internal/certs"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/config"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/elevate"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/ipc"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/layout"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/php"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/runtime"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/shellpath"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/supervisor"
)

// firstRun builds a daemon with no existing config, seeing exactly the PHP
// installations the test staged on a fake machine.
type firstRun struct {
	t      *testing.T
	d      *Daemon
	root   layout.Root
	sysCLI map[string]string // version → staged cli path
}

// newFirstRun stages the given versions as system installs (outside bin/php)
// and starts a daemon whose config file does not exist yet.
func newFirstRun(t *testing.T, now time.Time, systemVersions ...string) *firstRun {
	t.Helper()
	dir := t.TempDir()
	root := layout.Root{Dir: dir}
	if err := root.Ensure(); err != nil {
		t.Fatal(err)
	}
	stubWebservers(t, root)

	machine := filepath.Join(dir, "machine")
	versions := map[string]string{}
	full := map[string]string{}
	var candidates []string
	for _, v := range systemVersions {
		binDir := filepath.Join(machine, "php"+v, "bin")
		cli := filepath.Join(binDir, php.CLIName())
		stubBinary(t, cli)
		stubBinary(t, filepath.Join(binDir, php.FastCGIName()))
		candidates = append(candidates, cli)
		versions[v] = cli
		full[cli] = v + ".1"
	}

	store, err := config.Load(root.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if !store.Created {
		t.Fatal("the config file already existed; this is not a first run")
	}

	ports := supervisor.NewFakePorts()
	sup := supervisor.New(supervisor.NewFakeRunner(ports), ports)
	sup.StartTimeout, sup.StopTimeout, sup.Poll = 2*time.Second, 2*time.Second, time.Millisecond

	el := elevate.NewFake()

	d, err := New(Options{
		Root:         root,
		Store:        store,
		Supervisor:   sup,
		Elevator:     el,
		Certs:        certs.NewFake(),
		Now:          func() time.Time { return now },
		WebDetector:  testWebDetector(),
		WebInstaller: &fakeWebInstaller{},
		Detector: &php.Detector{
			VendorDir:  filepath.Join(root.Bin(), "php"),
			Candidates: candidates,
			Probe: func(_ context.Context, bin string) (string, error) {
				return full[bin], nil
			},
		},
		ShellPath: shellpath.NewFake(),
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &firstRun{t: t, d: d, root: root, sysCLI: versions}
}

func (f *firstRun) ctx() context.Context { return context.Background() }

// features/php-runtime.feature — "First start adopts the PHP versions already
// on the machine"
func TestFirstStartAdoptsInstalledPHPVersions(t *testing.T) {
	// INFO: March 2026: 8.4 is in active support, 8.1 is end of life.
	f := newFirstRun(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "8.1", "8.4")

	st := f.d.State().Services.PHP

	// INFO: Then both "8.1" and "8.4" are offered as runtime versions
	if !contains(st.Available, "8.1") || !contains(st.Available, "8.4") {
		t.Fatalf("available = %v, want both installed versions", st.Available)
	}

	// INFO: And "8.4" is selected as the global default, being the newest in active support
	if st.Version != "8.4" {
		t.Fatalf("default = %q, want 8.4", st.Version)
	}
	if st.Status != php.StatusActive {
		t.Fatalf("status of the default = %q, want active", st.Status)
	}

	// INFO: And the location of each adopted version is recorded in config/wharf.json
	raw, err := os.ReadFile(f.root.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	var onDisk config.Config
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"8.1", "8.4"} {
		path, ok := onDisk.PHPPath(v)
		if !ok {
			t.Fatalf("no recorded location for adopted PHP %s in:\n%s", v, raw)
		}
		if _, err := os.Stat(filepath.Join(path, php.FastCGIName())); err != nil {
			t.Fatalf("recorded location for %s is not usable: %v", v, err)
		}
	}

	// INFO: And no PHP binary is downloaded
	if _, err := os.Stat(f.root.PHPBin("8.4")); !os.IsNotExist(err) {
		t.Fatalf("something was written into bin/php/8.4: %v", err)
	}
}

// features/php-runtime.feature — "First start prefers a supported version over
// a newer unsupported one"
func TestFirstStartPrefersASupportedVersion(t *testing.T) {
	// INFO: March 2026: 8.1 is end of life, 8.3 still receives security fixes.
	f := newFirstRun(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "8.1", "8.3")

	st := f.d.State().Services.PHP
	if st.Version != "8.3" {
		t.Fatalf("default = %q, want the security-supported 8.3 over the EOL 8.1", st.Version)
	}
	if st.Status != php.StatusSecurity {
		t.Fatalf("status = %q, want security", st.Status)
	}

	// INFO: And the version's support status is shown alongside it in the picker
	byVersion := map[string]php.Install{}
	for _, in := range st.Installs {
		byVersion[in.Version] = in
	}
	if got := byVersion["8.1"].Status; got != php.StatusEndOfLife {
		t.Fatalf("8.1 shown as %q, want eol", got)
	}
	if got := byVersion["8.3"].Status; got != php.StatusSecurity {
		t.Fatalf("8.3 shown as %q, want security", got)
	}
}

// features/php-runtime.feature — "First start with no PHP installed"
func TestFirstStartWithNoPHPInstalled(t *testing.T) {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	f := newFirstRun(t, now)

	st := f.d.State().Services.PHP

	// INFO: Then the newest actively supported PHP version is selected as the default
	want := php.BuiltIn.Recommended(now, nil)
	if st.Version != want {
		t.Fatalf("default = %q, want the recommended %q", st.Version, want)
	}
	if st.Recommended != want {
		t.Fatalf("recommended = %q, want %q", st.Recommended, want)
	}

	// INFO: And no runtime versions are offered as installed
	if len(st.Installs) != 0 {
		t.Fatalf("installs = %+v, want none", st.Installs)
	}

	// INFO: And starting a project reports where the missing binary is expected
	if err := os.MkdirAll(f.root.ProjectDir("site"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.AddProject(f.ctx(), "site"); err != nil {
		t.Fatal(err)
	}
	err := f.d.StartProject(f.ctx(), "site")
	if err == nil {
		t.Fatal("starting a project with no PHP should fail")
	}
	if !strings.Contains(err.Error(), filepath.Join("bin", "php", want)) {
		t.Fatalf("error = %q, want it to name the expected folder", err)
	}
}

// features/php-runtime.feature — "Choosing a different PHP version globally"
func TestChoosingADifferentPHPVersionGlobally(t *testing.T) {
	f := newFirstRun(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "8.3", "8.4")
	if got := f.d.State().Services.PHP.Version; got != "8.4" {
		t.Fatalf("default = %q, want 8.4 to begin with", got)
	}

	for _, name := range []string{"plain", "pinned"} {
		if err := os.MkdirAll(f.root.ProjectDir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := f.d.AddProject(f.ctx(), name); err != nil {
			t.Fatal(err)
		}
	}
	pinned := "8.4"
	if _, err := f.d.UpdateSettings(f.ctx(), "pinned", Settings{PHP: &pinned}); err != nil {
		t.Fatal(err)
	}
	if err := f.d.StartProject(f.ctx(), "plain"); err != nil {
		t.Fatal(err)
	}

	if err := f.d.SetPHPVersion(f.ctx(), "8.3"); err != nil {
		t.Fatalf("select 8.3: %v", err)
	}

	// INFO: Then "8.3" is written to config/wharf.json as the global default
	reread, err := config.Load(f.root.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if got := reread.Get().Services.PHP.Version; got != "8.3" {
		t.Fatalf("persisted default = %q, want 8.3", got)
	}

	// INFO: And projects without their own PHP override are served by "8.3"
	state := f.d.State()
	byName := map[string]Project{}
	for _, p := range state.Projects {
		byName[p.Name] = p
	}
	if byName["plain"].PHPVersion != "8.3" {
		t.Fatalf("plain project on PHP %q, want 8.3", byName["plain"].PHPVersion)
	}

	// INFO: And projects with an override keep the version they had
	if byName["pinned"].PHPVersion != "8.4" {
		t.Fatalf("pinned project on PHP %q, want it to keep 8.4", byName["pinned"].PHPVersion)
	}

	// INFO: The running site must actually be routed to the new backend.
	conf, err := os.ReadFile(filepath.Join(f.root.Data(), "gen", "nginx", "plain.conf"))
	if err != nil {
		t.Fatal(err)
	}
	want := "fastcgi_pass 127.0.0.1:" + itoa(runtime.PHPPort("8.3")) + ";"
	if !strings.Contains(vhostBlock(t, string(conf), "plain.localhost"), want) {
		t.Fatalf("plain is not routed to the new backend:\n%s", conf)
	}
}

// features/php-runtime.feature — "Re-scanning after installing a PHP version"
func TestRescanningAfterInstallingAPHPVersion(t *testing.T) {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	f := newFirstRun(t, now, "8.3")
	if len(f.d.State().Services.PHP.Installs) != 1 {
		t.Fatalf("installs = %+v, want just 8.3", f.d.State().Services.PHP.Installs)
	}

	// INFO: The user installs 8.4 while the daemon is running.
	binDir := filepath.Join(f.root.Dir, "machine", "php8.4", "bin")
	stubBinary(t, filepath.Join(binDir, php.CLIName()))
	stubBinary(t, filepath.Join(binDir, php.FastCGIName()))
	f.d.php.Candidates = append(f.d.php.Candidates, filepath.Join(binDir, php.CLIName()))
	probe := f.d.php.Probe
	f.d.php.Probe = func(ctx context.Context, bin string) (string, error) {
		if strings.Contains(bin, "php8.4") {
			return "8.4.1", nil
		}
		return probe(ctx, bin)
	}

	f.d.RefreshPHP(f.ctx())

	// Then "8.4" appears in the picker without restarting the daemon
	var found bool
	for _, in := range f.d.State().Services.PHP.Installs {
		if in.Version == "8.4" && in.Servable() {
			found = true
		}
	}
	if !found {
		t.Fatalf("8.4 did not appear after a re-scan: %+v", f.d.State().Services.PHP.Installs)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// features/php-runtime.feature — "Downloading a PHP version that is not
// installed"
func TestDownloadingAPHPVersionThatIsNotInstalled(t *testing.T) {
	h := newHarness(t)
	if slices.Contains(h.d.Config().Services.PHP.Available, "8.4") {
		t.Fatal("8.4 offered before it was downloaded")
	}

	// INFO: The download is held open so the snapshot can be looked at mid-way.
	inside := make(chan []string)
	release := make(chan struct{})
	stub := h.php.fn
	h.php.fn = func(ctx context.Context, version, dest string) (string, error) {
		inside <- h.d.State().Services.PHP.Downloading
		<-release
		return (&fakeInstaller{fn: stub}).Install(ctx, version, dest)
	}

	done := make(chan error)
	go func() { done <- h.d.InstallPHP(h.ctx(), "8.4") }()

	// INFO: And the picker shows it as downloading until it is done
	if got := <-inside; !slices.Equal(got, []string{"8.4"}) {
		t.Fatalf("downloading = %v, want [8.4]", got)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("install: %v", err)
	}
	if got := h.d.State().Services.PHP.Downloading; len(got) != 0 {
		t.Fatalf("still downloading %v after it finished", got)
	}

	// INFO: Then the newest "8.4" build for this OS and CPU is downloaded into
	// "bin/php/8.4"
	if _, err := os.Stat(filepath.Join(h.root.PHPBin("8.4"), php.FastCGIName())); err != nil {
		t.Fatalf("no build in bin/php/8.4: %v", err)
	}
	// INFO: And it becomes selectable without any further setup
	if !slices.Contains(h.d.Config().Services.PHP.Available, "8.4") {
		t.Fatal("8.4 is not offered after the download")
	}
	if slices.Contains(downloadableVersions(h), "8.4") {
		t.Fatal("8.4 is still offered for download")
	}
	if err := h.d.SetPHPVersion(h.ctx(), "8.4"); err != nil {
		t.Fatalf("select the downloaded version: %v", err)
	}
}

// features/php-runtime.feature — "Adding a PHP version leaves a running
// backend on its port"
//
// The port used to be the version's position in the installed list, so adding
// a version that sorted before a running one moved its port onto the one the
// running backend held, and every start after that waited out the stop
// timeout on a port that would never come free.
func TestAddingAVersionLeavesARunningBackendOnItsPort(t *testing.T) {
	f := newFirstRun(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "8.5")

	running, err := f.d.res.PHPSpec(f.d.Config(), "8.5")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.d.sup.Start(f.ctx(), running); err != nil {
		t.Fatalf("start the 8.5 backend: %v", err)
	}

	// INFO: A downloaded build, as InstallPHP leaves one behind.
	stubBinary(t, filepath.Join(f.root.PHPBin("8.4"), php.FastCGIName()))
	if err := f.d.AddPHPVersion(f.ctx(), "8.4"); err != nil {
		t.Fatalf("add 8.4: %v", err)
	}

	// INFO: Then the backend of "8.5" keeps the port it is listening on
	after, err := f.d.res.PHPSpec(f.d.Config(), "8.5")
	if err != nil {
		t.Fatal(err)
	}
	if after.Port != running.Port {
		t.Fatalf("the running 8.5 backend was moved from port %d to %d", running.Port, after.Port)
	}

	// INFO: And "8.4" is given a port of its own — one it can actually take,
	// with 8.5 still on its own.
	added, err := f.d.res.PHPSpec(f.d.Config(), "8.4")
	if err != nil {
		t.Fatal(err)
	}
	if added.Port == running.Port {
		t.Fatalf("8.4 was given port %d, which the 8.5 backend holds", added.Port)
	}
	if err := f.d.sup.Start(f.ctx(), added); err != nil {
		t.Fatalf("start the 8.4 backend beside 8.5: %v", err)
	}
}

// features/php-runtime.feature — "A PHP download fails"
func TestAPHPDownloadFails(t *testing.T) {
	h := newHarness(t)
	h.php.fn = func(_ context.Context, _, dest string) (string, error) {
		// INFO: Half a download, then the network goes away.
		_ = os.WriteFile(filepath.Join(dest, "php-fpm"), []byte("partial"), 0o755)
		return "", php.ErrDownload
	}

	err := h.d.InstallPHP(h.ctx(), "8.4")

	// Then the GUI reports that the build could not be fetched
	var ipcErr *ipc.Error
	if !errors.Is(err, php.ErrDownload) || !asIPC(asIPCError(err), &ipcErr) || ipcErr.Code != ipc.CodeOffline {
		t.Fatalf("err = %v, want an offline error", err)
	}
	// INFO: And no partial "bin/php/8.4" folder is left behind
	if _, err := os.Stat(h.root.PHPBin("8.4")); !os.IsNotExist(err) {
		t.Fatal("bin/php/8.4 exists after a failed download")
	}
	entries, _ := os.ReadDir(filepath.Dir(h.root.PHPBin("8.4")))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".download") {
			t.Fatalf("staging folder %s left behind", e.Name())
		}
	}
	if slices.Contains(h.d.Config().Services.PHP.Available, "8.4") {
		t.Fatal("8.4 registered despite the failure")
	}
}

// features/php-runtime.feature — "Only supported versions are offered for
// download"
func TestOnlySupportedVersionsAreOfferedForDownload(t *testing.T) {
	h := newHarness(t) // INFO: 8.1, 8.2 and 8.3 installed; clock at 2026-03-01

	got := downloadableVersions(h)

	// INFO: Every version still receiving security fixes that is not installed…
	if !slices.Equal(got, []string{"8.5", "8.4"}) {
		t.Fatalf("downloadable = %v, want [8.5 8.4]", got)
	}
	// INFO: …and never an end-of-life one, installed or not.
	if slices.Contains(php.BuiltIn.Downloadable(testNow, nil), "8.1") {
		t.Fatal("end-of-life 8.1 is offered for download")
	}
}

// features/php-runtime.feature — "A download offer names the release it
// downloads"
func TestADownloadOfferNamesTheReleaseItDownloads(t *testing.T) {
	h := newHarness(t) // INFO: 8.4 and 8.5 are not installed

	fullVersions := func() map[string]string {
		out := map[string]string{}
		for _, d := range h.d.State().Services.PHP.Downloadable {
			out[d.Version] = d.FullVersion
		}
		return out
	}

	// INFO: And without a connection the offer names "8.5" alone
	h.php.latestErr = php.ErrDownload
	if err := h.d.CheckPHPReleases(h.ctx()); !errors.Is(err, php.ErrDownload) {
		t.Fatalf("err = %v, want ErrDownload", err)
	}
	if got := fullVersions(); got["8.5"] != "" {
		t.Fatalf("offline, 8.5 is offered as %q", got["8.5"])
	}

	// INFO: When the user opens the PHP page, Wharf looks up the newest releases
	h.php.latestErr = nil
	h.php.latest = map[string]string{"8.5": "8.5.1", "8.4": "8.4.12", "8.1": "8.1.34"}
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil {
		t.Fatal(err)
	}
	// INFO: Then "8.5" is offered as that release
	if got := fullVersions(); got["8.5"] != "8.5.1" || got["8.4"] != "8.4.12" {
		t.Fatalf("offers = %v, want 8.5.1 and 8.4.12", got)
	}
}

// lookupDay is after the release of PHP 8.6, which BuiltIn does not know.
var lookupDay = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

func php86() php.Timeline {
	return php.Timeline{{
		Version:       "8.6",
		Released:      time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC),
		ActiveUntil:   time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC),
		SecurityUntil: time.Date(2030, 12, 31, 0, 0, 0, 0, time.UTC),
	}}
}

func onLookupDay(o *Options) { o.Now = func() time.Time { return lookupDay } }

// features/php-runtime.feature — "A new PHP version is offered without
// updating Wharf"
func TestANewPHPVersionIsOfferedWithoutUpdatingWharf(t *testing.T) {
	// INFO: Given PHP "8.6" was released after this version of Wharf
	if _, ok := php.BuiltIn.Known("8.6"); ok {
		t.Fatal("8.6 is built in now; stage a newer version here")
	}
	h := newHarness(t, onLookupDay)
	before := h.d.State().Services.PHP.Version
	if slices.Contains(downloadableVersions(h), "8.6") {
		t.Fatal("8.6 is offered before any lookup")
	}
	if h.php.lookups != 0 {
		t.Fatalf("%d lookups before the user opened the PHP page", h.php.lookups)
	}

	h.php.latest = map[string]string{"8.4": "8.4.29", "8.5": "8.5.14", "8.6": "8.6.1"}
	h.php.timeline = php86()
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil {
		t.Fatal(err)
	}

	// INFO: Then "8.6" is offered with the support status php.net gives it
	st := h.d.State().Services.PHP
	want := Download{Version: "8.6", Status: php.StatusActive, FullVersion: "8.6.1"}
	if len(st.Downloadable) == 0 || st.Downloadable[0] != want {
		t.Fatalf("offers = %+v, want %+v first", st.Downloadable, want)
	}
	// INFO: And the global default stays the version it was
	if st.Version != before {
		t.Fatalf("the default moved from %s to %s", before, st.Version)
	}

	// INFO: It downloads and is judged like any other version.
	if err := h.d.InstallPHP(h.ctx(), "8.6"); err != nil {
		t.Fatalf("install 8.6: %v", err)
	}
	for _, in := range h.d.State().Services.PHP.Installs {
		if in.Version == "8.6" && in.Status != php.StatusActive {
			t.Fatalf("installed 8.6 is shown as %s", in.Status)
		}
	}
	if !installed(h.d.State().Services.PHP.Installs, "8.6") {
		t.Fatal("8.6 is not in the picker")
	}

	// INFO: Opening the page again soon asks nobody.
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil || h.php.lookups != 1 {
		t.Fatalf("err = %v, lookups = %d, want 1", err, h.php.lookups)
	}
}

// features/php-runtime.feature — "A PHP version without a build is not
// offered"
func TestAPHPVersionWithoutABuildIsNotOffered(t *testing.T) {
	h := newHarness(t, onLookupDay)
	h.php.latest = map[string]string{"8.4": "8.4.23", "8.5": "8.5.8"}
	h.php.timeline = php86()
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil {
		t.Fatal(err)
	}
	st := h.d.State().Services.PHP
	if got := downloadableVersions(h); !slices.Equal(got, []string{"8.5", "8.4"}) {
		t.Fatalf("downloadable = %v, want [8.5 8.4]", got)
	}
	if st.Recommended != "8.5" {
		t.Fatalf("recommended = %s, want 8.5", st.Recommended)
	}
}

// features/php-runtime.feature — "Without a connection the last known PHP
// versions are offered"
func TestWithoutAConnectionTheLastKnownPHPVersionsAreOffered(t *testing.T) {
	h := newHarness(t, onLookupDay)

	// INFO: And if there never was a lookup, the built-in versions are offered
	h.php.latestErr = php.ErrDownload
	h.php.timeline = php86()
	if err := h.d.CheckPHPReleases(h.ctx()); !errors.Is(err, php.ErrDownload) {
		t.Fatalf("err = %v, want ErrDownload", err)
	}
	if got := downloadableVersions(h); !slices.Equal(got, []string{"8.5", "8.4"}) {
		t.Fatalf("downloadable = %v, want the built-in [8.5 8.4]", got)
	}

	// INFO: Given Wharf looked up the PHP versions before and was restarted
	h.php.latestErr = nil
	h.php.latest = map[string]string{"8.5": "8.5.14", "8.6": "8.6.1"}
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil {
		t.Fatal(err)
	}
	restart := func() *Daemon {
		opts := h.opts
		opts.PHPInstaller = &fakeInstaller{latestErr: php.ErrDownload, timelineErr: php.ErrDownload}
		store, err := config.Load(h.root.ConfigFile())
		if err != nil {
			t.Fatal(err)
		}
		opts.Store = store
		d, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.CheckPHPReleases(h.ctx()); !errors.Is(err, php.ErrDownload) {
			t.Fatalf("err = %v, want ErrDownload", err)
		}
		return d
	}

	// INFO: Then the versions found by the last lookup are offered, without
	// naming a release that may have been replaced since
	want := []Download{{Version: "8.6", Status: php.StatusActive}, {Version: "8.5", Status: php.StatusActive}}
	if got := restart().State().Services.PHP.Downloadable; !slices.Equal(got, want) {
		t.Fatalf("offers = %+v, want %+v", got, want)
	}

	// INFO: A damaged file is as good as none.
	for _, body := range []string{"{", "null", `{"builds":[]}`} {
		if err := os.WriteFile(h.root.PHPReleases(), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := restart().State().Services.PHP.Downloadable; len(got) != 2 || got[0].Version != "8.5" {
			t.Fatalf("with %q in the file, offers = %+v, want the built-in ones", body, got)
		}
	}
}

func TestBuildsAreNamedWhilePHPNetIsUnreachable(t *testing.T) {
	h := newHarness(t, onLookupDay)
	h.php.latest = map[string]string{"8.5": "8.5.14", "8.6": "8.6.1"}
	h.php.timelineErr = php.ErrDownload
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil {
		t.Fatal(err)
	}
	// INFO: Nobody said yet how long 8.6 is supported, so it is not offered.
	got := h.d.State().Services.PHP.Downloadable
	if len(got) != 1 || got[0].FullVersion != "8.5.14" {
		t.Fatalf("offers = %+v, want 8.5.14 alone", got)
	}
	// INFO: The next visit asks again instead of waiting ten minutes.
	h.php.timelineErr, h.php.timeline = nil, php86()
	if err := h.d.CheckPHPReleases(h.ctx()); err != nil {
		t.Fatal(err)
	}
	if got := downloadableVersions(h); !slices.Equal(got, []string{"8.6", "8.5"}) {
		t.Fatalf("downloadable = %v, want [8.6 8.5]", got)
	}
}

func TestDownloadingAnUnknownVersionIsRefused(t *testing.T) {
	h := newHarness(t)
	var invalid *InvalidError
	if err := h.d.InstallPHP(h.ctx(), "7.0"); !errors.As(err, &invalid) {
		t.Fatalf("err = %v, want invalid", err)
	}
	if err := h.d.InstallPHP(h.ctx(), "8.3"); err == nil {
		t.Fatal("downloading over an existing bin/php/8.3 succeeded")
	}
}

func downloadableVersions(h *harness) []string {
	var out []string
	for _, d := range h.d.State().Services.PHP.Downloadable {
		out = append(out, d.Version)
	}
	return out
}

func installed(installs []php.Install, version string) bool {
	for _, in := range installs {
		if in.Version == version {
			return true
		}
	}
	return false
}

// features/php-runtime.feature — "Removing a downloaded PHP version"
func TestRemovingADownloadedPHPVersion(t *testing.T) {
	h := newHarness(t) // INFO: 8.1, 8.2 and 8.3 in bin/php; 8.3 is the default
	if got := h.d.Config().Services.PHP.Version; got == "8.2" {
		t.Fatal("8.2 is the default; the scenario needs it unused")
	}
	if err := h.d.ensurePHP(h.ctx(), h.d.Config(), "8.2"); err != nil {
		t.Fatal(err)
	}
	if !h.sup.Running(runtime.PHPServiceID("8.2")) {
		t.Fatal("the 8.2 backend did not start")
	}
	runs := len(h.el.Runs)

	if err := h.d.RemovePHP(h.ctx(), "8.2"); err != nil {
		t.Fatalf("remove 8.2: %v", err)
	}

	// INFO: Then its PHP backend is stopped and "bin/php/8.2" is deleted
	if h.sup.Running(runtime.PHPServiceID("8.2")) {
		t.Fatal("the 8.2 backend is still running")
	}
	if _, err := os.Stat(h.root.PHPBin("8.2")); !os.IsNotExist(err) {
		t.Fatalf("bin/php/8.2 is still there: %v", err)
	}
	// INFO: And "8.2" is no longer offered as a runtime version
	if slices.Contains(h.d.Config().Services.PHP.Available, "8.2") {
		t.Fatal("8.2 is still available")
	}
	if installed(h.d.State().Services.PHP.Installs, "8.2") {
		t.Fatal("8.2 is still in the picker")
	}
	// INFO: And "8.2" is offered for download again
	if !slices.Contains(downloadableVersions(h), "8.2") {
		t.Fatalf("downloadable = %v, want 8.2 among them", downloadableVersions(h))
	}
	// INFO: And no password is asked for
	if len(h.el.Runs) != runs {
		t.Fatal("removing a downloaded PHP asked for elevation")
	}
	// INFO: The other builds are untouched.
	for _, v := range []string{"8.1", "8.3"} {
		if _, err := os.Stat(h.root.PHPBin(v)); err != nil {
			t.Fatalf("bin/php/%s went too: %v", v, err)
		}
	}
}

// features/php-runtime.feature — "Hiding a PHP version found on the machine"
func TestHidingAPHPVersionFoundOnTheMachine(t *testing.T) {
	f := newFirstRun(t, testNow, "8.3", "8.4") // INFO: 8.4 is the default
	dir := filepath.Dir(f.sysCLI["8.3"])

	if err := f.d.RemovePHP(f.ctx(), "8.3"); err != nil {
		t.Fatalf("hide 8.3: %v", err)
	}

	// INFO: Then its folder is recorded as hidden in config/wharf.json
	reread, err := config.Load(f.root.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if got := reread.Get().Services.PHP.Hidden; !slices.Equal(got, []string{dir}) {
		t.Fatalf("hidden = %v, want [%s]", got, dir)
	}
	// INFO: And nothing in that folder is changed or deleted
	for _, name := range []string{php.CLIName(), php.FastCGIName()} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s is gone from the hidden folder: %v", name, err)
		}
	}
	// INFO: And "8.3" is no longer offered as a runtime version, even after a re-scan
	f.d.RefreshPHP(f.ctx())
	st := f.d.State().Services.PHP
	if contains(st.Available, "8.3") || installed(st.Installs, "8.3") {
		t.Fatalf("8.3 is still offered: available %v, installs %+v", st.Available, st.Installs)
	}
	if _, ok := f.d.Config().PHPPath("8.3"); ok {
		t.Fatal("the hidden folder is still recorded as 8.3's location")
	}
	if !slices.Equal(st.Hidden, []string{dir}) {
		t.Fatalf("snapshot hidden = %v, want [%s]", st.Hidden, dir)
	}
}

// features/php-runtime.feature — "Showing a hidden PHP version again"
func TestShowingAHiddenPHPVersionAgain(t *testing.T) {
	f := newFirstRun(t, testNow, "8.3", "8.4")
	dir := filepath.Dir(f.sysCLI["8.3"])
	if err := f.d.RemovePHP(f.ctx(), "8.3"); err != nil {
		t.Fatal(err)
	}

	if err := f.d.UnhidePHP(f.ctx(), dir); err != nil {
		t.Fatalf("show %s: %v", dir, err)
	}

	// INFO: Then the folder is no longer recorded as hidden
	if got := f.d.Config().Services.PHP.Hidden; len(got) != 0 {
		t.Fatalf("hidden = %v, want none", got)
	}
	// INFO: And "8.3" is offered as a runtime version again
	st := f.d.State().Services.PHP
	if !contains(st.Available, "8.3") || !installed(st.Installs, "8.3") {
		t.Fatalf("8.3 is not offered again: available %v, installs %+v", st.Available, st.Installs)
	}
	if path, ok := f.d.Config().PHPPath("8.3"); !ok || path != dir {
		t.Fatalf("8.3 recorded at %q, want %q", path, dir)
	}

	var notFound *NotFoundError
	if err := f.d.UnhidePHP(f.ctx(), dir); !errors.As(err, &notFound) {
		t.Fatalf("showing a folder that is not hidden: err = %v, want not found", err)
	}
}

// features/php-runtime.feature — "A PHP version in use is neither removed nor
// hidden"
func TestAPHPVersionInUseIsNeitherRemovedNorHidden(t *testing.T) {
	h := newHarness(t)
	var conflictErr *ConflictError

	// INFO: The global default…
	def := h.d.Config().Services.PHP.Version
	err := h.d.RemovePHP(h.ctx(), def)
	if !errors.As(err, &conflictErr) || !strings.Contains(err.Error(), "global default") {
		t.Fatalf("err = %v, want a conflict naming the global default", err)
	}
	if _, err := os.Stat(h.root.PHPBin(def)); err != nil {
		t.Fatalf("the default's build was deleted: %v", err)
	}

	// INFO: …and a project's override.
	h.mkProject("legacy")
	if _, err := h.d.AddProject(h.ctx(), "legacy"); err != nil {
		t.Fatal(err)
	}
	pinned := "8.1"
	if _, err := h.d.UpdateSettings(h.ctx(), "legacy", Settings{PHP: &pinned}); err != nil {
		t.Fatal(err)
	}
	err = h.d.RemovePHP(h.ctx(), "8.1")
	if !errors.As(err, &conflictErr) || !strings.Contains(err.Error(), "legacy") {
		t.Fatalf("err = %v, want a conflict naming legacy", err)
	}
	if _, err := os.Stat(h.root.PHPBin("8.1")); err != nil {
		t.Fatalf("an overridden version's build was deleted: %v", err)
	}
	if !slices.Contains(h.d.Config().Services.PHP.Available, "8.1") {
		t.Fatal("8.1 left the picker although legacy uses it")
	}

	// INFO: A version found on the machine is not hidden either.
	f := newFirstRun(t, testNow, "8.4")
	if err := f.d.RemovePHP(f.ctx(), "8.4"); !errors.As(err, &conflictErr) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if got := f.d.Config().Services.PHP.Hidden; len(got) != 0 {
		t.Fatalf("hidden = %v, want none", got)
	}
}

// features/php-runtime.feature — "The picker says why a PHP version in use
// cannot be removed"
func TestThePickerSaysWhyAPHPVersionInUseCannotBeRemoved(t *testing.T) {
	h := newHarness(t)
	def := h.d.Config().Services.PHP.Version
	h.mkProject("legacy")
	if _, err := h.d.AddProject(h.ctx(), "legacy"); err != nil {
		t.Fatal(err)
	}
	pinned := "8.1"
	if _, err := h.d.UpdateSettings(h.ctx(), "legacy", Settings{PHP: &pinned}); err != nil {
		t.Fatal(err)
	}

	inUse := h.d.State().Services.PHP.InUse
	if !strings.Contains(inUse[def], "global default") {
		t.Fatalf("in_use[%s] = %q, want it to name the global default", def, inUse[def])
	}
	if !strings.Contains(inUse["8.1"], "legacy") {
		t.Fatalf("in_use[8.1] = %q, want it to name legacy", inUse["8.1"])
	}
	// INFO: The picker says exactly what the refusal would say.
	if err := h.d.RemovePHP(h.ctx(), "8.1"); err == nil || err.Error() != inUse["8.1"] {
		t.Fatalf("RemovePHP = %v, want %q", err, inUse["8.1"])
	}
	for _, in := range h.d.PHPInstalls() {
		if in.Version != def && in.Version != "8.1" {
			if why, ok := inUse[in.Version]; ok {
				t.Fatalf("in_use[%s] = %q, want nothing for a version nobody uses", in.Version, why)
			}
		}
	}
}

// stageStaticBuild stages a downloaded build, with or without its php.ini.
func stageStaticBuild(t *testing.T, root layout.Root, version string, ini bool) string {
	t.Helper()
	dir := root.PHPBin(version)
	stubBinary(t, filepath.Join(dir, "php"))
	stubBinary(t, filepath.Join(dir, "php-fpm"))
	if ini {
		if err := os.WriteFile(filepath.Join(dir, "php.ini"), []byte("swoole.use_shortname = Off\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// features/php-runtime.feature — "A downloaded build leaves go() and defer()
// to the project"
func TestADownloadedBackendReadsThePHPIniBesideItsBuild(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Windows downloads the official build, which carries no Swoole")
	}
	h := newHarness(t)
	dir := stageStaticBuild(t, h.root, "8.4", true)
	if err := h.d.AddPHPVersion(h.ctx(), "8.4"); err != nil {
		t.Fatalf("add 8.4: %v", err)
	}

	spec, err := h.d.res.PHPSpec(h.d.Config(), "8.4")
	if err != nil {
		t.Fatal(err)
	}
	// INFO: And its FastCGI backend reads it
	ini := filepath.Join(dir, "php.ini")
	if i := slices.Index(spec.Args, "-c"); i < 0 || i+1 >= len(spec.Args) || spec.Args[i+1] != ini {
		t.Fatalf("php-fpm args %v do not name %s", spec.Args, ini)
	}
	// INFO: And "config/php.ini" is read after it
	if !slices.Contains(spec.Env, "PHP_INI_SCAN_DIR="+string(os.PathListSeparator)+h.root.Config()) {
		t.Fatalf("env %v no longer reads config/php.ini after the build's own", spec.Env)
	}

	// INFO: A build without one starts as before.
	plain, err := h.d.res.PHPSpec(h.d.Config(), "8.3")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(plain.Args, "-c") {
		t.Fatalf("a build without a php.ini beside it was given -c: %v", plain.Args)
	}
}

// features/php-runtime.feature — "A build downloaded by an earlier Wharf gets
// its php.ini on the next start"
func TestABuildFromAnEarlierWharfGetsItsPHPIniOnStart(t *testing.T) {
	var earlier, other string
	h := newHarness(t, func(o *Options) {
		// INFO: Given an 8.5 build without php.ini
		earlier = stageStaticBuild(t, o.Root, "8.5", false)
		other = stageStaticBuild(t, o.Root, "8.4", false)
		stubBinary(t, filepath.Join(other, "lib", "libphp.dylib"))
	})

	// INFO: Then its php.ini is written
	got, err := os.ReadFile(filepath.Join(earlier, "php.ini"))
	if err != nil {
		t.Fatalf("no php.ini beside the earlier download: %v", err)
	}
	if !strings.Contains(string(got), "swoole.use_shortname = Off") {
		t.Fatalf("php.ini does not turn off Swoole's short names:\n%s", got)
	}
	// INFO: And other folders are left as they are
	for _, dir := range []string{other, h.root.PHPBin("8.3")} {
		if _, err := os.Stat(filepath.Join(dir, "php.ini")); err == nil {
			t.Fatalf("a php.ini was written into %s", dir)
		}
	}
}

// patchHarness holds PHP 8.4.1 as Wharf downloaded it, 8.3 as the user put it
// there, and a source that publishes 8.4.3. A stub's version is its content.
func patchHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, func(o *Options) {
		stageBuild(t, filepath.Join(o.Root.Bin(), "php", "8.4"), "8.4.1")
		o.Detector.Probe = func(_ context.Context, bin string) (string, error) {
			b, err := os.ReadFile(bin)
			if err != nil || strings.HasPrefix(string(b), "#!") {
				return "", err
			}
			return string(b), nil
		}
	})
	h.php.latest = map[string]string{"8.3": "8.3.9", "8.4": "8.4.3", "8.5": "8.5.1"}
	h.php.fn = func(_ context.Context, version, dest string) (string, error) {
		stageBuild(t, dest, h.php.latest[version])
		return h.php.latest[version], nil
	}
	return h
}

func stageBuild(t *testing.T, dir, full string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ini := "swoole.use_shortname = Off\n"
	if goruntime.GOOS == "windows" {
		ini = "; Written by Wharf when it downloaded this build. Edit freely.\n"
	}
	for name, body := range map[string]string{php.CLIName(): full, php.FastCGIName(): full, "php.ini": ini} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// fullPHP is the release of a version the picker shows.
func fullPHP(h *harness, version string) string {
	for _, in := range h.d.State().Services.PHP.Installs {
		if in.Version == version {
			return in.FullVersion
		}
	}
	return ""
}

// wantNoLeftovers fails when an update left a folder of its own in bin/php.
func wantNoLeftovers(t *testing.T, h *harness) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(h.root.Bin(), "php"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("%s was left behind", e.Name())
		}
	}
}

// features/php-runtime.feature — "A downloaded PHP version gets new patch
// releases when Wharf starts"
func TestADownloadedPHPGetsPatchReleasesWhenWharfStarts(t *testing.T) {
	h := patchHarness(t)
	ini := filepath.Join(h.root.PHPBin("8.4"), "php.ini")
	mine, _ := os.ReadFile(ini)
	mine = append(mine, "memory_limit = 1G\n"...)
	os.WriteFile(ini, mine, 0o644)
	if goruntime.GOOS == "windows" {
		stubBinary(t, filepath.Join(h.root.PHPBin("8.4"), "ext", "php_xdebug.dll"))
	}
	before := h.d.Config().Services.PHP

	h.d.ApplyPHPUpdates(h.ctx())
	h.d.DownloadPHPUpdates(h.ctx())

	if got := fullPHP(h, "8.4"); got != "8.4.3" {
		t.Fatalf("8.4 is %s, want 8.4.3", got)
	}
	if got, _ := os.ReadFile(ini); string(got) != string(mine) {
		t.Fatalf("php.ini was not kept:\n%s", got)
	}
	if goruntime.GOOS == "windows" {
		if _, err := os.Stat(filepath.Join(h.root.PHPBin("8.4"), "ext", "php_xdebug.dll")); err != nil {
			t.Fatal("an extension the user added is gone")
		}
	}
	after := h.d.Config().Services.PHP
	if after.Version != before.Version || !slices.Equal(after.Available, before.Available) {
		t.Fatalf("the update changed the config from %+v to %+v", before, after)
	}

	// INFO: The build before goes once the new one has started.
	if err := h.d.ensurePHP(h.ctx(), h.d.Config(), "8.4"); err != nil {
		t.Fatal(err)
	}
	wantNoLeftovers(t, h)
}

// features/php-runtime.feature — "A patch release waits while its PHP version
// is running"
func TestAPatchReleaseWaitsWhileItsPHPIsRunning(t *testing.T) {
	h := patchHarness(t)
	if err := h.d.ensurePHP(h.ctx(), h.d.Config(), "8.4"); err != nil {
		t.Fatal(err)
	}
	h.d.DownloadPHPUpdates(h.ctx())
	if !h.sup.Running(runtime.PHPServiceID("8.4")) || len(h.runner.StartedIDs()) != 1 || fullPHP(h, "8.4") != "8.4.1" {
		t.Fatalf("the running backend was touched: started %v, 8.4 is %s", h.runner.StartedIDs(), fullPHP(h, "8.4"))
	}
	if got := h.d.State().Services.PHP.UpdatesReady["8.4"]; got != "8.4.3" {
		t.Fatalf("ready = %q, want 8.4.3", got)
	}
	// INFO: A re-scan meanwhile does not take the waiting build for a PHP.
	if got := len(h.d.RefreshPHP(h.ctx())); got != 4 {
		t.Fatalf("a re-scan finds %d versions, want 4", got)
	}

	if err := h.d.StopAll(h.ctx()); err != nil {
		t.Fatal(err)
	}
	d, err := New(h.opts)
	if err != nil {
		t.Fatal(err)
	}
	h.d = d
	d.ApplyPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.3" {
		t.Fatalf("after the next start 8.4 is %s, want 8.4.3", got)
	}
	if got := d.State().Services.PHP.UpdatesReady; len(got) != 0 {
		t.Fatalf("still ready: %v", got)
	}
}

// features/php-runtime.feature — "A patch release that does not work gives way
// to the one before"
func TestAPatchReleaseThatDoesNotWorkGivesWay(t *testing.T) {
	h := patchHarness(t)
	h.d.DownloadPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.3" {
		t.Fatalf("8.4 is %s, want 8.4.3", got)
	}
	h.runner.Fail = func(s supervisor.Spec) error {
		if b, _ := os.ReadFile(s.Path); string(b) == "8.4.3" {
			return errors.New("bad build")
		}
		return nil
	}
	if err := h.d.ensurePHP(h.ctx(), h.d.Config(), "8.4"); err != nil {
		t.Fatalf("the version before did not take over: %v", err)
	}
	if got := fullPHP(h, "8.4"); got != "8.4.1" || !h.sup.Running(runtime.PHPServiceID("8.4")) {
		t.Fatalf("8.4 is %s, want 8.4.1 running", got)
	}
	wantNoLeftovers(t, h)

	h.php.fn = func(context.Context, string, string) (string, error) {
		t.Error("the release that did not work was downloaded again")
		return "", errors.New("unexpected")
	}
	h.d.DownloadPHPUpdates(h.ctx())
}

func TestABuildThatDoesNotRunNeverReplacesAnything(t *testing.T) {
	h := patchHarness(t)
	downloads := 0
	h.php.fn = func(_ context.Context, _, dest string) (string, error) {
		downloads++
		stageBuild(t, dest, "8.4.2")
		return "8.4.3", nil
	}
	h.d.DownloadPHPUpdates(h.ctx())
	h.d.DownloadPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.1" || downloads != 1 {
		t.Fatalf("8.4 is %s after %d downloads, want 8.4.1 after one", got, downloads)
	}
	wantNoLeftovers(t, h)
}

func TestAnInterruptedUpdateIsPutRight(t *testing.T) {
	h := patchHarness(t)
	vendor := filepath.Join(h.root.Bin(), "php")
	if err := os.Rename(h.root.PHPBin("8.4"), filepath.Join(vendor, ".previous-8.4")); err != nil {
		t.Fatal(err)
	}
	stageBuild(t, filepath.Join(vendor, ".download-8.4-123"), "8.4.3")
	h.d.ApplyPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.1" {
		t.Fatalf("8.4 is %q, want 8.4.1 back in place", got)
	}
	wantNoLeftovers(t, h)
}

// features/php-runtime.feature — "Only PHP versions Wharf downloaded get patch
// releases"
func TestOnlyPHPVersionsWharfDownloadedGetPatchReleases(t *testing.T) {
	h := patchHarness(t)
	adopted := filepath.Join(t.TempDir(), "8.5")
	stageBuild(t, adopted, "8.5.0")
	h.opts.Detector.Candidates = []string{filepath.Join(adopted, php.CLIName())}
	// INFO: 8.3 becomes a PHP the user put into bin/php.
	stageBuild(t, h.root.PHPBin("8.3"), "8.3.1")
	if goruntime.GOOS == "windows" {
		os.Remove(filepath.Join(h.root.PHPBin("8.3"), "php.ini"))
	}
	h.d.RefreshPHP(h.ctx())
	h.d.DownloadPHPUpdates(h.ctx())
	for v, want := range map[string]string{"8.3": "8.3.1", "8.4": "8.4.3", "8.5": "8.5.0"} {
		if got := fullPHP(h, v); got != want {
			t.Errorf("%s is %s, want %s", v, got, want)
		}
	}

	if err := os.RemoveAll(h.root.PHPBin("8.4")); err != nil {
		t.Fatal(err)
	}
	h.d.RefreshPHP(h.ctx())
	asked := h.php.latestCalls
	h.d.DownloadPHPUpdates(h.ctx())
	if h.php.latestCalls != asked {
		t.Fatal("the download source was asked with nothing to update")
	}
}

// features/php-runtime.feature — "Patch releases cannot be looked up"
func TestPatchReleasesCannotBeLookedUp(t *testing.T) {
	h := patchHarness(t)
	h.php.latestErr = php.ErrDownload
	h.d.DownloadPHPUpdates(h.ctx())

	h.php.latestErr = nil
	h.php.fn = func(context.Context, string, string) (string, error) { return "", php.ErrDownload }
	h.d.DownloadPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.1" {
		t.Fatalf("8.4 is %s, want 8.4.1", got)
	}
	wantNoLeftovers(t, h)

	// INFO: Offline is no fault of the release: the next start tries again.
	h.php.fn = func(_ context.Context, _, dest string) (string, error) {
		stageBuild(t, dest, "8.4.3")
		return "8.4.3", nil
	}
	h.d.DownloadPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.3" {
		t.Fatalf("back online 8.4 is %s, want 8.4.3", got)
	}
}

// features/php-runtime.feature — "Switching patch releases off"
func TestSwitchingPatchReleasesOff(t *testing.T) {
	h := patchHarness(t)
	if !h.d.State().Services.PHP.Updates {
		t.Fatal("patch releases are off without anyone switching them off")
	}
	if err := h.d.SetPHPUpdates(false); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(h.root.ConfigFile()); !strings.Contains(string(body), `"updates": false`) {
		t.Fatalf("not recorded in wharf.json:\n%s", body)
	}
	stageBuild(t, filepath.Join(h.root.Bin(), "php", ".update-8.4"), "8.4.3")
	probe := h.opts.Detector.Probe
	h.opts.Detector.Probe = func(ctx context.Context, bin string) (string, error) {
		if strings.Contains(bin, ".update-") {
			t.Errorf("%s was run with patch releases off", bin)
		}
		return probe(ctx, bin)
	}
	h.d.ApplyPHPUpdates(h.ctx())
	wantNoLeftovers(t, h)
	h.d.DownloadPHPUpdates(h.ctx())
	if got := fullPHP(h, "8.4"); got != "8.4.1" || h.php.latestCalls != 0 {
		t.Fatalf("8.4 is %s after %d lookups, want 8.4.1 after none", got, h.php.latestCalls)
	}

	if err := h.d.SetPHPUpdates(true); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(h.root.ConfigFile()); strings.Contains(string(body), `"updates"`) {
		t.Fatalf("switched on again, the key stays:\n%s", body)
	}
}
