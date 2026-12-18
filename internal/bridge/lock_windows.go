package bridge

import (
	"errors"
	"io/fs"

	"golang.org/x/sys/windows"
)

// tryLock opens path once, shared with nobody, and deleted by Windows when it is closed: also when the process ends
// without closing it, so a lock never outlives its writer. While it is open, every other open of it fails.
func tryLock(path string) (func(), error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &fs.PathError{Op: "lock", Path: path, Err: err}
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE, 0, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "lock", Path: path, Err: err}
	}
	return func() { windows.CloseHandle(h) }, nil
}

// lockBusy tells the errors of an open while another writer holds the lock: it is open (sharing violation), or it
// is being deleted as that writer closes it (access denied).
func lockBusy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
