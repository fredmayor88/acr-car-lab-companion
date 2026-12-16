//go:build !windows

package analysis

import "os"

// openShared opens a file for reading only (elsewhere than on Windows, others may always write and rename it).
func openShared(name string) (*os.File, error) { return os.Open(name) }
