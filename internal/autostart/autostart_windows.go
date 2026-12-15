//go:build windows

// Package autostart keeps the "Start with Windows" setting: a value under the current user's
// Run key that holds the program's own command.
package autostart

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// RunKey is the key whose values Windows starts at sign-in, under HKEY_CURRENT_USER.
const RunKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// ValueName is the name of this program's value.
const ValueName = "ACR Car Lab Companion"

// Entry is a value under HKEY_CURRENT_USER. Tests give it a key of their own.
type Entry struct{ Key, Name string }

// Default is the real Run entry.
func Default() Entry { return Entry{Key: RunKey, Name: ValueName} }

// Command is what the value holds for the program at exe: the path in quotes, no options.
func Command(exe string) string { return `"` + exe + `"` }

// Enabled says whether the value exists, is a string and equals Command(exe) (letter case
// does not matter). A missing key or value is false, with no error.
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
	return strings.EqualFold(got, Command(exe)), nil
}

// Set writes Command(exe) (on, creating the key if needed) or deletes the value (off; a
// missing key or value is fine).
func (e Entry) Set(exe string, on bool) error {
	if !on {
		k, err := registry.OpenKey(registry.CURRENT_USER, e.Key, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer k.Close()
		if err := k.DeleteValue(e.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, e.Key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(e.Name, Command(exe))
}
