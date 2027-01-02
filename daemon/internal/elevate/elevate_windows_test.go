package elevate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPathCmdWouldExpandIsRefused(t *testing.T) {
	t.Setenv("WHARF_TEST_VAR", "elsewhere")
	if err := expandable(`C:\Users\me\%WHARF_TEST_VAR%\Wharf`); err == nil {
		t.Fatal("a path naming a set variable was allowed")
	}
	for _, ok := range []string{`C:\Users\me\100%\Wharf`, `C:\Users\me\%NOT_SET_ANYWHERE%\Wharf`, `CAROOT=C:\Users\me\Wharf`} {
		if err := expandable(ok); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
}

func TestAPartThatWouldEndTheCommandIsRefused(t *testing.T) {
	for _, bad := range []string{"C:\\a\" & calc & \"", "C:\\a\r\ncalc"} {
		if err := expandable(bad); err == nil {
			t.Fatalf("%q was allowed", bad)
		}
	}
}

// Asked of PowerShell itself: every quote it knows comes back as written.
func TestPowerShellReadsAQuotedPathAsWritten(t *testing.T) {
	system, err := systemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(system, "cmd.exe")); err != nil {
		t.Fatal(err)
	}
	want := "C:\\Ada\u2019s 'x' \u2018y\u201a \u201b; exit 7"
	script := "[BitConverter]::ToString([Text.Encoding]::Unicode.GetBytes('" + quoteForPowerShell(want) + "')) -eq " +
		"[BitConverter]::ToString([Text.Encoding]::Unicode.GetBytes($env:WHARF_WANT))"
	cmd := exec.Command(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "WHARF_WANT="+want)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "True" {
		t.Fatalf("PowerShell read another path: %v: %s", err, out)
	}
}
