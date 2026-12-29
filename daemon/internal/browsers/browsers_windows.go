package browsers

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
)

// script reads StartMenuInternet, the registry key every browser registers
// itself under so that Windows can offer it as the default. The command is
// the browser's own .exe, quoted when its path holds spaces.
const script = `
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$found = @(foreach ($root in 'HKCU:', 'HKLM:') {
  Get-ChildItem "$root\SOFTWARE\Clients\StartMenuInternet" -ErrorAction SilentlyContinue | ForEach-Object {
    $command = [string](Get-ItemProperty "$($_.PSPath)\shell\open\command" -ErrorAction SilentlyContinue).'(default)'
    if ($command -match '^\s*"([^"]+)"' -or $command -match '^\s*(.+?\.exe)') {
      $path = [Environment]::ExpandEnvironmentVariables($Matches[1])
      $name = [string]$_.GetValue('')
      if (-not $name) { $name = $_.PSChildName }
      if (Test-Path -LiteralPath $path -PathType Leaf) { [pscustomobject]@{ name = $name; path = $path } }
    }
  }
})
ConvertTo-Json -Compress -InputObject $found
`

func list(ctx context.Context) ([]Browser, error) {
	out, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if err != nil {
		return nil, fmt.Errorf("ask Windows for the installed browsers: %w", err)
	}
	var found []Browser
	if err := json.Unmarshal(out, &found); err != nil {
		return nil, fmt.Errorf("read the installed browsers: %w", err)
	}
	return found, nil
}
