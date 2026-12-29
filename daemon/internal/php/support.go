// Package php knows which PHP versions exist, which are still supported, and
// which are installed on this machine.
package php

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Release is one PHP minor version's published support timeline.
//
// PHP has no formal LTS track: each minor version gets roughly two years of
// active (bug-fix) support followed by two years of security fixes. The
// closest equivalent to "the latest LTS" is therefore the newest release still
// in active support, which is what Recommended returns.
type Release struct {
	Version       string    `json:"version"`
	Released      time.Time `json:"released"`
	ActiveUntil   time.Time `json:"active_until"`
	SecurityUntil time.Time `json:"security_until"`
}

// valid keeps out what a lookup may carry but Wharf cannot use: versions
// older than MinimumForKirby, entries without dates, names that are no
// version — the version becomes a folder name under bin/php.
func (r Release) valid() bool {
	return minorVersion.MatchString(r.Version) && !Less(r.Version, MinimumForKirby) &&
		!r.Released.IsZero() && r.Released.Before(r.ActiveUntil) && !r.SecurityUntil.Before(r.ActiveUntil)
}

var minorVersion = regexp.MustCompile(`^\d{1,3}\.\d{1,3}$`)

// Timeline is a list of releases, oldest first.
type Timeline []Release

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic("php: bad date in release table: " + s)
	}
	return t
}

// BuiltIn is the timeline this Wharf was built with. It holds until the first
// lookup at php.net (php-runtime.feature, "A new PHP version is offered
// without updating Wharf").
//
// WARNING: Add a version only once static-php-cli publishes it as well: a
// first start recommends the newest one here without a lookup, and one with
// no build for macOS or Linux could not be downloaded there.
var BuiltIn = Timeline{
	{"8.1", date("2021-11-25"), date("2023-11-25"), date("2025-12-31")},
	{"8.2", date("2022-12-08"), date("2024-12-31"), date("2026-12-31")},
	{"8.3", date("2023-11-23"), date("2025-12-31"), date("2027-12-31")},
	{"8.4", date("2024-11-21"), date("2026-12-31"), date("2028-12-31")},
	{"8.5", date("2025-11-20"), date("2027-12-31"), date("2029-12-31")},
}

// MinimumForKirby is the oldest version Kirby 4 and 5 run on. Offering
// anything older would serve a Kirby site that cannot boot.
const MinimumForKirby = "8.1"

// With returns t brought up to date by newer: its entries replace those of
// the same version and add the ones t lacks. Unusable entries are ignored.
func (t Timeline) With(newer Timeline) Timeline {
	out := slices.Clone(t)
	for _, r := range newer {
		if !r.valid() {
			continue
		}
		if i := slices.IndexFunc(out, func(o Release) bool { return o.Version == r.Version }); i >= 0 {
			out[i] = r
		} else {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Release) int {
		switch {
		case Less(a.Version, b.Version):
			return -1
		case Less(b.Version, a.Version):
			return 1
		}
		return 0
	})
	return out
}

// Known returns the release entry for a version.
func (t Timeline) Known(version string) (Release, bool) {
	for _, r := range t {
		if r.Version == version {
			return r, true
		}
	}
	return Release{}, false
}

// Status is how a version stands at a point in time.
type Status string

const (
	// StatusActive is in active support: the version to prefer.
	StatusActive Status = "active"
	// StatusSecurity still receives security fixes.
	StatusSecurity Status = "security"
	// StatusEndOfLife receives nothing.
	StatusEndOfLife Status = "eol"
	// StatusUnreleased is in the timeline but not out yet.
	StatusUnreleased Status = "unreleased"
	// StatusUnknown is a version the timeline does not list, such as a build the
	// user compiled themselves.
	StatusUnknown Status = "unknown"
)

// StatusAt reports where a version stands at a given time.
func (t Timeline) StatusAt(version string, now time.Time) Status {
	r, ok := t.Known(version)
	if !ok {
		return StatusUnknown
	}
	switch {
	case now.Before(r.Released):
		return StatusUnreleased
	case now.Before(r.ActiveUntil):
		return StatusActive
	case now.Before(r.SecurityUntil):
		return StatusSecurity
	default:
		return StatusEndOfLife
	}
}

// Downloadable lists the versions worth offering for download, newest first:
// every release still receiving at least security fixes that has a build for
// this platform. builds names those; nil means nobody has looked yet, and the
// versions Wharf was built with stand in. End-of-life releases are left out on
// purpose (php-runtime.feature, "Only supported versions are offered for
// download").
func (t Timeline) Downloadable(now time.Time, builds []string) []string {
	var out []string
	for _, r := range slices.Backward(t) {
		if builds == nil {
			if _, ok := BuiltIn.Known(r.Version); !ok {
				continue
			}
		} else if !slices.Contains(builds, r.Version) {
			continue
		}
		switch t.StatusAt(r.Version, now) {
		case StatusActive, StatusSecurity:
			out = append(out, r.Version)
		}
	}
	return out
}

// Recommended is the version to default to when nothing is installed: the
// newest downloadable release still in active support, so the daemon never
// points at a build nobody can download.
func (t Timeline) Recommended(now time.Time, builds []string) string {
	offered := t.Downloadable(now, builds)
	for _, v := range offered {
		if t.StatusAt(v, now) == StatusActive {
			return v
		}
	}
	if len(offered) > 0 {
		return offered[0]
	}
	// INFO: Every known release has aged out. Fall back to the newest one that
	// was ever released rather than to nothing.
	for _, r := range slices.Backward(t) {
		if !now.Before(r.Released) {
			return r.Version
		}
	}
	return MinimumForKirby
}

// Preferred picks the default from what is actually installed: the newest
// version in active support, else the newest still receiving security fixes,
// else the newest installed at all. It returns "" when nothing is installed,
// leaving the caller to fall back to Recommended.
func (t Timeline) Preferred(installed []string, now time.Time) string {
	byStatus := map[Status][]string{}
	for _, v := range installed {
		s := t.StatusAt(v, now)
		byStatus[s] = append(byStatus[s], v)
	}
	for _, s := range []Status{StatusActive, StatusSecurity, StatusUnknown, StatusEndOfLife} {
		if best := newest(byStatus[s]); best != "" {
			return best
		}
	}
	return ""
}

func newest(versions []string) string {
	best := ""
	for _, v := range versions {
		if best == "" || Less(best, v) {
			best = v
		}
	}
	return best
}

// Less orders version strings numerically, so "8.10" sorts above "8.9".
func Less(a, b string) bool {
	as, bs := parts(a), parts(b)
	for i := 0; i < len(as) && i < len(bs); i++ {
		if as[i] != bs[i] {
			return as[i] < bs[i]
		}
	}
	return len(as) < len(bs)
}

// Sort orders versions oldest first.
func Sort(versions []string) {
	sort.Slice(versions, func(i, j int) bool { return Less(versions[i], versions[j]) })
}

func parts(v string) []int {
	fields := strings.Split(v, ".")
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return out
		}
		out = append(out, n)
	}
	return out
}

// Minor reduces a full version like "8.3.14" to the "8.3" the tool tracks.
func Minor(full string) string {
	f := strings.Split(strings.TrimSpace(full), ".")
	if len(f) < 2 {
		return strings.TrimSpace(full)
	}
	return f[0] + "." + f[1]
}
