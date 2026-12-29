package browsers

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The real OS is asked, read-only: a query the OS refuses would otherwise
// only show as a list that stays empty. Which browsers it names is the
// machine's business, so only their shape is checked.
//
// features/settings.feature — "The browser list comes from the operating
// system"
func TestSystemAnswers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	found, err := System(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range found {
		t.Logf("%s: %s", b.Name, b.Path)
		if _, err := os.Stat(b.Path); err != nil {
			t.Errorf("%s is not there: %v", b.Name, err)
		}
	}
}

func TestTidyDropsRepeatsAndSorts(t *testing.T) {
	got := tidy([]Browser{
		{"Safari", "/Applications/Safari.app"},
		{"firefox", "/Applications/Firefox.app"},
		{"Safari", "/applications/safari.app"},
		{"", "/Applications/Nameless.app"},
	})
	want := []Browser{{"firefox", "/Applications/Firefox.app"}, {"Safari", "/Applications/Safari.app"}}
	if !slices.Equal(got, want) {
		t.Fatalf("tidy = %v, want %v", got, want)
	}
}

// features/settings.feature — "The browser list comes from the operating
// system"
func TestDesktopEntriesNameTheBrowsers(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	write := func(dir, name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const web = "Categories=Network;WebBrowser;\nMimeType=text/html;x-scheme-handler/https;\n"
	firefox := write(system, "firefox.desktop",
		"[Desktop Entry]\nName=Firefox\nName[de]=Feuerfuchs\n"+web+"\n[Desktop Action new-window]\nName=New Window\n")
	write(system, "editor.desktop", "[Desktop Entry]\nName=Editor\nCategories=Development;\nMimeType=text/html;\n")
	write(system, "mail.desktop", "[Desktop Entry]\nName=Mail\nCategories=Network;\nMimeType=x-scheme-handler/https;\n")
	write(system, "helper.desktop", "[Desktop Entry]\nName=Helper\nNoDisplay=true\n"+web)
	// INFO: The user's own entry of the same name hides the system's.
	write(system, "old.desktop", "[Desktop Entry]\nName=Old\n"+web)
	write(user, "old.desktop", "[Desktop Entry]\nName=Old\nHidden=true\n"+web)

	got := fromDesktopEntries([]string{user, system})
	if want := []Browser{{"Firefox", firefox}}; !slices.Equal(got, want) {
		t.Fatalf("browsers = %v, want %v", got, want)
	}
}
