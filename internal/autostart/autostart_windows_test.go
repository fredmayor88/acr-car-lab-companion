//go:build windows

package autostart

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

const testParent = `Software\ACR Car Lab Companion Test`

// testEntry gives an entry under a private test key; the real Run key is never used.
func testEntry(t *testing.T) Entry {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	key := testParent + `\Run-` + hex.EncodeToString(b)
	t.Cleanup(func() {
		registry.DeleteKey(registry.CURRENT_USER, key)
		// The parent goes only when nothing else is in it.
		registry.DeleteKey(registry.CURRENT_USER, testParent)
	})
	return Entry{Key: key, Name: ValueName}
}

func rawValue(t *testing.T, e Entry) string {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, e.Key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	s, _, err := k.GetStringValue(e.Name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDefault(t *testing.T) {
	d := Default()
	if d.Key != `Software\Microsoft\Windows\CurrentVersion\Run` || d.Name != "ACR Car Lab Companion" {
		t.Fatalf("got %+v", d)
	}
}

func TestCommand(t *testing.T) {
	if got := Command(`C:\A B\app.exe`); got != `"C:\A B\app.exe"` {
		t.Fatalf("got %q", got)
	}
}

func TestMissingKeyIsOff(t *testing.T) {
	e := testEntry(t)
	on, err := e.Enabled(`C:\A\app.exe`)
	if on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
}

func TestSetOnThenEnabled(t *testing.T) {
	e := testEntry(t)
	exe := `C:\Some Folder\app.exe`
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	if on, err := e.Enabled(exe); !on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
	if got := rawValue(t, e); got != `"`+exe+`"` {
		t.Fatalf("raw value %q", got)
	}
	if on, _ := e.Enabled(`C:\Other\app.exe`); on {
		t.Fatal("another exe path must not count as on")
	}
	if on, _ := e.Enabled(strings.ToUpper(exe)); !on {
		t.Fatal("letter case must not matter")
	}
}

func TestSetOff(t *testing.T) {
	e := testEntry(t)
	exe := `C:\A\app.exe`
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	if err := e.Set(exe, false); err != nil {
		t.Fatal(err)
	}
	if on, err := e.Enabled(exe); on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
	if err := e.Set(exe, false); err != nil {
		t.Fatalf("second off: %v", err)
	}
}

func TestOffWithMissingKey(t *testing.T) {
	e := testEntry(t)
	if err := e.Set(`C:\A\app.exe`, false); err != nil {
		t.Fatal(err)
	}
}

func TestNonStringValueIsOff(t *testing.T) {
	e := testEntry(t)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, e.Key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetDWordValue(e.Name, 1); err != nil {
		t.Fatal(err)
	}
	k.Close()
	if on, err := e.Enabled(`C:\A\app.exe`); on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
}
