package browsers

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// script asks Launch Services, through the osascript every Mac has, for the
// apps that open both https addresses and HTML files. Either one alone also
// lists FTP clients and editors.
const script = `
ObjC.import('AppKit');
$.NSBundle.bundleWithPath('/System/Library/Frameworks/UniformTypeIdentifiers.framework').load;
const workspace = $.NSWorkspace.sharedWorkspace;
const files = $.NSFileManager.defaultManager;
const paths = urls => ObjC.deepUnwrap(urls.valueForKey('path'));
const html = paths(workspace.URLsForApplicationsToOpenContentType(
  $.NSClassFromString('UTType').typeWithIdentifier('public.html')));
const web = paths(workspace.URLsForApplicationsToOpenURL($.NSURL.URLWithString('https://localhost')));
JSON.stringify(web.filter(p => html.includes(p))
  .map(p => ({name: files.displayNameAtPath(p).js.replace(/\.app$/, ''), path: p})));
`

func list(ctx context.Context) ([]Browser, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", script).Output()
	if err != nil {
		return nil, fmt.Errorf("ask macOS for the installed browsers: %w", err)
	}
	var all []Browser
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, fmt.Errorf("read the installed browsers: %w", err)
	}
	home, _ := os.UserHomeDir()
	installed := all[:0]
	for _, b := range all {
		if inApplications(b.Path, home) {
			installed = append(installed, b)
		}
	}
	return installed, nil
}

// inApplications reports whether an app is where macOS keeps installed ones.
// Launch Services also knows test builds in ~/Library/Caches and apps on
// mounted disk images, which nobody chose to install.
func inApplications(path, home string) bool {
	return strings.HasPrefix(path, "/Applications/") ||
		strings.HasPrefix(path, "/System/") ||
		(home != "" && strings.HasPrefix(path, filepath.Join(home, "Applications")+"/"))
}
