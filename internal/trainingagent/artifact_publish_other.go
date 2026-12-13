//go:build !windows

package trainingagent

import "os"

func publishAdapterNoReplace(dir *os.Root, temp, name string) error {
	return dir.Link(temp, name)
}
