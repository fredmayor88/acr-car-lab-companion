//go:build !windows

package renameover

// busy is false elsewhere than on Windows: an open file never stops a rename over it there.
func busy(error) bool { return false }
