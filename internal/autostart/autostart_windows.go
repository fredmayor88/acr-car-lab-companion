//go:build windows

// Package autostart keeps the "Start with Windows" setting: a value under the current user's
// Run key that holds the program's own command, together with the value of the same name
// under the StartupApproved key, where Windows records that the user turned the program off
// in the Startup apps list.
package autostart

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// RunKey is the key whose values Windows starts at sign-in, under HKEY_CURRENT_USER.
const RunKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// ApprovedKey is the key, under HKEY_CURRENT_USER, where Windows records whether each Run
// value is turned on or off in the Startup apps list: a binary value with the same name as
// the Run value. A missing value means on.
const ApprovedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`

// ValueName is the name of this program's value.
const ValueName = "ACR Setup Studio Companion"

// Entry is a value named Name under the key Key, and the value of the same name under the
// key Approved, all under HKEY_CURRENT_USER. An empty Approved means that key is never
// looked at. Tests give it keys of their own.
type Entry struct{ Key, Name, Approved string }

// Default is the real Run entry, with the real StartupApproved key.
func Default() Entry { return Entry{Key: RunKey, Name: ValueName, Approved: ApprovedKey} }

// Command is what the value holds for the program at exe: the path in quotes, no options.
func Command(exe string) string { return `"` + exe + `"` }

// Enabled says whether the Run value exists, is a string and equals Command(exe) (letter
// case does not matter), and the program is not turned off under the Approved key. A
// missing key or value is false, with no error.
func (e Entry) Enabled(exe string) (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, e.Key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	got, _, err := k.GetStringValue(e.Name)
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(got, Command(exe)) {
		return false, nil
	}
	off, err := e.disabled()
	if err != nil {
		return false, err
	}
	return !off, nil
}

// disabled says whether the Approved value marks the program as turned off: it exists, is
// binary, has at least one byte and its first byte is odd (01, 03 and 07 are the off forms;
// 00, 02 and 06 the on ones). A missing key or value, an empty value or a value of another
// type is not off. An empty Approved field is never off.
func (e Entry) disabled() (bool, error) {
	if e.Approved == "" {
		return false, nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, e.Approved, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	data, _, err := k.GetBinaryValue(e.Name)
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return len(data) > 0 && data[0]&1 == 1, nil
}

// Set writes Command(exe) (on, creating the Run key if needed) or deletes the Run value
// (off; a missing key or value is fine). Both ways it also deletes this program's value
// under the Approved key, so a program turned off in the Startup apps list starts again
// after on, and nothing of it is left after off. Only that one value is touched there: the
// Approved key is never made or deleted, and a missing key or value is fine.
func (e Entry) Set(exe string, on bool) error {
	if !on {
		if err := deleteValue(e.Key, e.Name); err != nil {
			return err
		}
		return e.clearApproved()
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, e.Key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue(e.Name, Command(exe)); err != nil {
		return err
	}
	return e.clearApproved()
}

// clearApproved deletes this program's value under the Approved key (nothing when the field
// is empty).
func (e Entry) clearApproved() error {
	if e.Approved == "" {
		return nil
	}
	return deleteValue(e.Approved, e.Name)
}

// deleteValue deletes one value under HKEY_CURRENT_USER; a missing key or value is fine.
func deleteValue(key, name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
