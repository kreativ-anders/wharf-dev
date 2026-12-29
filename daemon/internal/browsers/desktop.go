package browsers

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// applicationDirs lists the folders desktop entries are in, the user's first,
// as the XDG base directory specification orders them.
func applicationDirs(dataHome, dataDirs, home string) []string {
	if dataHome == "" {
		dataHome = filepath.Join(home, ".local", "share")
	}
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}
	var dirs []string
	for _, d := range append([]string{dataHome}, strings.Split(dataDirs, ":")...) {
		if filepath.IsAbs(d) {
			dirs = append(dirs, filepath.Join(d, "applications"))
		}
	}
	return dirs
}

// fromDesktopEntries finds the entries that call themselves a web browser and
// open https addresses. An entry in an earlier folder replaces one of the same
// name in a later one, so a user can hide or change what the system ships.
//
// It is in no _linux file, so its tests run on every OS.
func fromDesktopEntries(dirs []string) []Browser {
	var out []Browser
	seen := map[string]bool{}
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.desktop"))
		for _, file := range files {
			id := filepath.Base(file)
			if seen[id] {
				continue
			}
			seen[id] = true
			e := desktopEntry(file)
			if e["Hidden"] == "true" || e["NoDisplay"] == "true" ||
				!has(e["Categories"], "WebBrowser") || !has(e["MimeType"], "x-scheme-handler/https") {
				continue
			}
			out = append(out, Browser{Name: e["Name"], Path: file})
		}
	}
	return out
}

func has(list, item string) bool { return slices.Contains(strings.Split(list, ";"), item) }

// desktopEntry reads the [Desktop Entry] group of a .desktop file.
func desktopEntry(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	entry := map[string]string{}
	inGroup := false
	for lines := bufio.NewScanner(f); lines.Scan(); {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			inGroup = line == "[Desktop Entry]"
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok && inGroup {
			entry[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return entry
}
