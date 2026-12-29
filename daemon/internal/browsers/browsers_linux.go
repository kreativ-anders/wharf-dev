package browsers

import (
	"context"
	"os"
)

func list(context.Context) ([]Browser, error) {
	home, _ := os.UserHomeDir()
	return fromDesktopEntries(applicationDirs(os.Getenv("XDG_DATA_HOME"), os.Getenv("XDG_DATA_DIRS"), home)), nil
}
