// Package browsers asks the operating system which browsers are installed
// (settings.feature, "The browser list comes from the operating system"). It
// is the fourth platform-specific package, beside internal/elevate,
// internal/proctree and internal/shellpath (dev/architecture.md §6). Wharf
// keeps no list of browser names: a new browser registers itself with the OS
// when it is installed, and is offered from then on.
package browsers

import (
	"cmp"
	"context"
	"slices"
	"strings"
)

// Browser is one installed browser. Path is what "browser" in wharf.json
// records: a .app on macOS, a .exe on Windows, a .desktop file on Linux.
type Browser struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Finder lists the installed browsers.
type Finder func(ctx context.Context) ([]Browser, error)

// System is the Finder that asks this machine's OS.
func System(ctx context.Context) ([]Browser, error) {
	found, err := list(ctx)
	if err != nil {
		return nil, err
	}
	return tidy(found), nil
}

// tidy drops incomplete and repeated entries and sorts the rest by name.
func tidy(in []Browser) []Browser {
	out := []Browser{}
	seen := map[string]bool{}
	for _, b := range in {
		if b.Name == "" || b.Path == "" || seen[strings.ToLower(b.Path)] {
			continue
		}
		seen[strings.ToLower(b.Path)] = true
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b Browser) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Path, b.Path))
	})
	return out
}
