package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kreativ-anders/wharf-dev/daemon/internal/config"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/php"
	wruntime "github.com/kreativ-anders/wharf-dev/daemon/internal/runtime"
	"github.com/kreativ-anders/wharf-dev/daemon/internal/supervisor"
)

// Folders beside bin/php/<version> while a patch release replaces it: the
// download, the checked build, and the one before until the new one started.
const (
	phpDownloadPrefix = ".download-"
	phpUpdatePrefix   = ".update-"
	phpPreviousPrefix = ".previous-"
)

func (d *Daemon) phpUpdateDir(version string) string {
	return filepath.Join(d.root.Bin(), "php", phpUpdatePrefix+version)
}

func (d *Daemon) phpPreviousDir(version string) string {
	return filepath.Join(d.root.Bin(), "php", phpPreviousPrefix+version)
}

// SetPHPUpdates switches patch releases on or off for the next start
// (php-runtime.feature, "Switching patch releases off").
func (d *Daemon) SetPHPUpdates(on bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.store.Update(func(c *config.Config) error {
		c.Services.PHP.Updates = nil
		if !on {
			c.Services.PHP.Updates = &on
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.publish()
	return nil
}

// ApplyPHPUpdates puts the patch releases the last run downloaded in place and
// clears what an interrupted one left. Called once, before projects can start.
func (d *Daemon) ApplyPHPUpdates(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()

	vendor := filepath.Join(d.root.Bin(), "php")
	entries, err := os.ReadDir(vendor)
	if err != nil {
		return
	}
	on, changed := d.store.Get().Services.PHP.UpdatesOn(), false
	for _, e := range entries {
		path := filepath.Join(vendor, e.Name())
		if strings.HasPrefix(e.Name(), phpDownloadPrefix) {
			os.RemoveAll(path)
		}
		if v, ok := strings.CutPrefix(e.Name(), phpPreviousPrefix); ok {
			if _, err := os.Stat(d.root.PHPBin(v)); errors.Is(err, fs.ErrNotExist) {
				// INFO: The last run ended between the two renames.
				d.warnPHPUpdate(v, os.Rename(path, d.root.PHPBin(v)))
				changed = true
			}
		}
	}
	for _, e := range entries {
		v, ok := strings.CutPrefix(e.Name(), phpUpdatePrefix)
		if !ok {
			continue
		}
		dir := d.phpUpdateDir(v)
		// WARNING: Before Verify, which runs the build: switched off, nothing of it runs.
		if !on || !php.Downloaded(d.root.PHPBin(v)) {
			os.RemoveAll(dir)
			continue
		}
		full, err := d.php.Verify(ctx, dir)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			os.RemoveAll(dir)
			continue
		}
		if err := d.swapPHP(v); err != nil {
			d.warnPHPUpdate(v, err)
			d.setPHPReady(v, full)
			continue
		}
		d.log.Info("updated PHP", "version", full)
		changed = true
	}
	if changed {
		d.RefreshPHP(ctx)
	}
}

// DownloadPHPUpdates looks for newer patch releases of the PHP versions Wharf
// downloaded and fetches them (php-runtime.feature, "A downloaded PHP version
// gets new patch releases when Wharf starts"). Nobody asked for it, so a
// failure is logged and never shown.
func (d *Daemon) DownloadPHPUpdates(ctx context.Context) {
	lister, ok := d.phpInstaller.(php.Lister)
	if !ok || !d.store.Get().Services.PHP.UpdatesOn() {
		return
	}
	var mine []php.Install
	for _, in := range d.PHPInstalls() {
		if in.FullVersion != "" && filepath.Clean(in.Dir) == filepath.Clean(d.root.PHPBin(in.Version)) && php.Downloaded(in.Dir) {
			mine = append(mine, in)
		}
	}
	if len(mine) == 0 {
		return
	}
	lookup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	latest, err := lister.Latest(lookup)
	if err != nil {
		d.log.Info("could not look for PHP patch releases", "err", err)
		return
	}
	for _, in := range mine {
		full := latest[in.Version]
		if full == "" || !php.Less(in.FullVersion, full) ||
			d.phpUpdatesReady()[in.Version] == full || d.rejectedPHP()[in.Version] == full {
			continue
		}
		if err := d.updatePHP(ctx, in.Version); err != nil {
			d.warnPHPUpdate(in.Version, err)
		}
	}
}

// updatePHP downloads and checks the newest patch release of a version, and
// puts it in place unless that version is running.
func (d *Daemon) updatePHP(ctx context.Context, version string) error {
	if !d.begin(d.downloading, version) {
		return nil
	}
	defer d.end(d.downloading, version)

	staging, err := os.MkdirTemp(filepath.Join(d.root.Bin(), "php"), phpDownloadPrefix+version+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	full, err := d.phpInstaller.Install(ctx, version, staging)
	if err != nil {
		return err
	}
	got, err := d.php.Verify(ctx, staging)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && got != full {
		err = fmt.Errorf("the build of %s says it is %s", full, got)
	}
	if err != nil {
		d.rejectPHP(version, full)
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	// INFO: Both can have changed during the download.
	if ctx.Err() != nil || !d.store.Get().Services.PHP.UpdatesOn() || !php.Downloaded(d.root.PHPBin(version)) {
		return ctx.Err()
	}
	dir := d.phpUpdateDir(version)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Rename(staging, dir); err != nil {
		return err
	}
	if d.sup.Running(wruntime.PHPServiceID(version)) {
		d.setPHPReady(version, full)
		d.log.Info("downloaded a PHP patch release for the next start", "version", full)
		return nil
	}
	if err := d.swapPHP(version); err != nil {
		d.setPHPReady(version, full)
		return err
	}
	d.log.Info("updated PHP", "version", full)
	d.RefreshPHP(ctx)
	return nil
}

// swapPHP puts the checked build in place of a version that is not running, and
// keeps the one before until the new one has started. Callers hold mu.
func (d *Daemon) swapPHP(version string) error {
	dest, next, previous := d.root.PHPBin(version), d.phpUpdateDir(version), d.phpPreviousDir(version)
	if err := keepUserFiles(dest, next); err != nil {
		return err
	}
	if err := os.RemoveAll(previous); err != nil {
		return err
	}
	// INFO: Windows refuses while a terminal still runs this php.
	if err := os.Rename(dest, previous); err != nil {
		return err
	}
	if err := os.Rename(next, dest); err != nil {
		return errors.Join(err, os.Rename(previous, dest))
	}
	d.setPHPReady(version, "")
	return nil
}

// settlePHPUpdate follows every start of a backend: started, the build before
// it goes; not started, it comes back. Callers hold mu.
func (d *Daemon) settlePHPUpdate(ctx context.Context, cfg *config.Config, version string, startErr error) error {
	dest, previous := d.root.PHPBin(version), d.phpPreviousDir(version)
	if _, err := os.Stat(previous); err != nil {
		return startErr
	}
	if startErr == nil {
		if err := os.RemoveAll(previous); err != nil {
			d.log.Info("the PHP before an update is still in use", "dir", previous, "err", err)
		}
		return nil
	}
	// INFO: Quitting ends a start as well; that says nothing about the build.
	if ctx.Err() != nil || errors.Is(startErr, supervisor.ErrShuttingDown) {
		return startErr
	}
	failed, _ := d.phpInstall(version)
	d.log.Warn("PHP does not start after an update, going back", "version", failed.FullVersion, "err", startErr)
	// INFO: An edit made since the update is the user's latest.
	err := copyFile(filepath.Join(dest, "php.ini"), filepath.Join(previous, "php.ini"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return startErr
	}
	trash := d.phpUpdateDir(version)
	if err := errors.Join(os.RemoveAll(trash), os.Rename(dest, trash)); err != nil {
		return startErr
	}
	defer os.RemoveAll(trash)
	if err := os.Rename(previous, dest); err != nil {
		return errors.Join(startErr, os.Rename(trash, dest))
	}
	d.RefreshPHP(ctx)
	spec, err := d.res.PHPSpec(cfg, version)
	if err != nil {
		return err
	}
	if err := d.sup.Start(ctx, spec); err != nil {
		// INFO: Neither starts, so the release is not to blame and may come again.
		return err
	}
	d.rejectPHP(version, failed.FullVersion)
	return nil
}

// dropPHPUpdate deletes what an update left beside a version being removed.
func (d *Daemon) dropPHPUpdate(version string) {
	d.setPHPReady(version, "")
	for _, dir := range []string{d.phpUpdateDir(version), d.phpPreviousDir(version)} {
		d.warnPHPUpdate(version, os.RemoveAll(dir))
	}
}

func (d *Daemon) warnPHPUpdate(version string, err error) {
	if err != nil {
		d.log.Warn("PHP patch release", "version", version, "err", err)
	}
}

func (d *Daemon) phpUpdatesReady() map[string]string {
	d.dlMu.Lock()
	defer d.dlMu.Unlock()
	return maps.Clone(d.phpReady)
}

func (d *Daemon) setPHPReady(version, full string) {
	d.dlMu.Lock()
	defer d.dlMu.Unlock()
	if full == "" {
		delete(d.phpReady, version)
		return
	}
	d.phpReady[version] = full
}

// rejectedPHP is the patch release of each version that did not work here.
func (d *Daemon) rejectedPHP() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(d.root.PHPRejected()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if out == nil {
		out = map[string]string{}
	}
	return out
}

func (d *Daemon) rejectPHP(version, full string) {
	rejected := d.rejectedPHP()
	rejected[version] = full
	b, err := json.MarshalIndent(rejected, "", "  ")
	if err == nil {
		err = os.WriteFile(d.root.PHPRejected(), b, 0o644)
	}
	d.warnPHPUpdate(version, err)
}

// keepUserFiles carries over what the user may have changed or added: php.ini,
// and every file the new build does not bring, such as an extension's DLL.
func keepUserFiles(from, to string) error {
	return filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(to, rel)
		if _, err := os.Lstat(dest); err == nil && rel != "php.ini" {
			return nil
		}
		return copyFile(path, dest)
	})
}

func copyFile(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
