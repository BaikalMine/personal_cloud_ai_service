package trainingagent

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Same directory, no MOVEFILE_REPLACE_EXISTING and no hard-link privilege.
func publishAdapterNoReplace(dir *os.Root, temp, name string) error {
	from, err := windows.UTF16PtrFromString(filepath.Join(dir.Name(), temp))
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(filepath.Join(dir.Name(), name))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, 0)
}
