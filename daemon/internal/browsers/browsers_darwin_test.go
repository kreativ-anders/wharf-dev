package browsers

import "testing"

func TestOnlyInstalledAppsCount(t *testing.T) {
	for path, want := range map[string]bool{
		"/Applications/Firefox.app":                                            true,
		"/Users/ada/Applications/Firefox.app":                                  true,
		"/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app": true,
		"/Users/ada/Library/Caches/ms-playwright/chromium-1/Chromium.app":      false,
		"/Volumes/Firefox/Firefox.app":                                         false,
	} {
		if got := inApplications(path, "/Users/ada"); got != want {
			t.Errorf("inApplications(%s) = %v, want %v", path, got, want)
		}
	}
}
