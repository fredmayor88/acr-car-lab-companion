package analysis

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// What fails for the milliseconds the save file is open: renaming another file over it, and opening it without
// sharing reading. Both work again once it is closed.
func TestWhatFailsWhileTheSaveIsOpen(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "CarSetupsDataSaveSlot.sav")
	if err := os.WriteFile(p, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := openShared(p)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "new.tmp")
	if err := os.WriteFile(tmp, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Errorf("renaming over it while it is open: %v, want access denied", err)
	}
	if err := openUnshared(p); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Errorf("opening it without sharing while it is open: %v, want a sharing violation", err)
	}
	f.Close()
	if err := os.Rename(tmp, p); err != nil {
		t.Errorf("renaming over it once closed: %v", err)
	}
	if err := openUnshared(p); err != nil {
		t.Errorf("opening it without sharing once closed: %v", err)
	}
}

// openUnshared opens p for writing without sharing anything, and closes it.
func openUnshared(p string) error {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	return windows.CloseHandle(h)
}
