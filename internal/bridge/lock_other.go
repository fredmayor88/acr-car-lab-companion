//go:build !windows

package bridge

import (
	"errors"
	"io/fs"
	"os"
)

// tryLock makes path, failing when it exists; the unlock removes it. Elsewhere than on Windows a lock left by a
// process that ended without removing it stays until it is removed by hand: the app runs on Windows.
func tryLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	f.Close()
	return func() { os.Remove(path) }, nil
}

func lockBusy(err error) bool { return errors.Is(err, fs.ErrExist) }
