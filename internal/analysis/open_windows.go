package analysis

import (
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// openShared opens a file for reading only, and lets others read, write, rename and delete it while it is open: the
// game may save while the file is read. (os.Open does not let others rename or delete it.) While it is open, a writer
// that shares reading can write it, and it can be renamed away or deleted. Two things fail while it is open: renaming
// another file over it (Windows refuses that while any handle is open, shared or not) and opening it without sharing
// reading. How the game saves the file is not known, so the caller keeps it open only while it reads it.
func openShared(name string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(h), name), nil
}
