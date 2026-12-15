//go:build windows

package autostart

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

const testParent = `Software\ACR Setup Studio Companion Test`

// testEntry gives an entry under private test keys, with an empty Approved field; the real
// Run and StartupApproved keys are never used.
func testEntry(t *testing.T) Entry {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	key := testParent + `\Run-` + hex.EncodeToString(b)
	approved := testParent + `\Approved-` + hex.EncodeToString(b)
	t.Cleanup(func() {
		registry.DeleteKey(registry.CURRENT_USER, key)
		registry.DeleteKey(registry.CURRENT_USER, approved)
		// The parent goes only when nothing else is in it.
		registry.DeleteKey(registry.CURRENT_USER, testParent)
	})
	return Entry{Key: key, Name: ValueName}
}

// testApprovedEntry is testEntry with an Approved key of its own (made, empty).
func testApprovedEntry(t *testing.T) Entry {
	t.Helper()
	e := testEntry(t)
	e.Approved = strings.Replace(e.Key, `\Run-`, `\Approved-`, 1)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, e.Approved, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	k.Close()
	return e
}

func setApprovedBinary(t *testing.T, e Entry, name string, data []byte) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, e.Approved, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetBinaryValue(name, data); err != nil {
		t.Fatal(err)
	}
}

// valueExists says whether the value name is in the key (false when the key is missing).
func valueExists(t *testing.T, key, name string) bool {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	_, _, err = k.GetValue(name, nil)
	if errors.Is(err, registry.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

// Two seen forms: enabled 02 + 11 zero bytes, disabled 03 + 3 zero bytes + 8 bytes of time.
var (
	approvedOn  = []byte{0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	approvedOff = []byte{0x03, 0, 0, 0, 0x8B, 0x16, 0x2D, 0xFB, 0x98, 0x8C, 0xDD, 0x01}
)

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
	if d.Key != `Software\Microsoft\Windows\CurrentVersion\Run` || d.Name != "ACR Setup Studio Companion" ||
		d.Approved != `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run` {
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

func TestApprovedValueDecidesEnabled(t *testing.T) {
	exe := `C:\A\app.exe`
	cases := []struct {
		name string
		set  func(t *testing.T, e Entry)
		want bool
	}{
		{"03 disabled", func(t *testing.T, e Entry) { setApprovedBinary(t, e, e.Name, approvedOff) }, false},
		{"07 disabled", func(t *testing.T, e Entry) {
			setApprovedBinary(t, e, e.Name, append([]byte{0x07}, approvedOff[1:]...))
		}, false},
		{"02 enabled", func(t *testing.T, e Entry) { setApprovedBinary(t, e, e.Name, approvedOn) }, true},
		{"06 enabled", func(t *testing.T, e Entry) {
			setApprovedBinary(t, e, e.Name, append([]byte{0x06}, approvedOn[1:]...))
		}, true},
		{"missing value", func(t *testing.T, e Entry) {}, true},
		{"empty binary value", func(t *testing.T, e Entry) { setApprovedBinary(t, e, e.Name, []byte{}) }, true},
		{"string value", func(t *testing.T, e Entry) {
			k, err := registry.OpenKey(registry.CURRENT_USER, e.Approved, registry.SET_VALUE)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			if err := k.SetStringValue(e.Name, "03"); err != nil {
				t.Fatal(err)
			}
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := testApprovedEntry(t)
			if err := e.Set(exe, true); err != nil {
				t.Fatal(err)
			}
			c.set(t, e)
			on, err := e.Enabled(exe)
			if err != nil || on != c.want {
				t.Fatalf("got %v, %v; want %v", on, err, c.want)
			}
		})
	}
}

func TestMissingApprovedKeyIsNotDisabled(t *testing.T) {
	e := testEntry(t)
	e.Approved = strings.Replace(e.Key, `\Run-`, `\Approved-`, 1) // never made
	exe := `C:\A\app.exe`
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	if on, err := e.Enabled(exe); !on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
	if valueExists(t, e.Approved, e.Name) {
		t.Fatal("Set must not make the Approved value")
	}
}

func TestSetOnRemovesDisabledMark(t *testing.T) {
	e := testApprovedEntry(t)
	exe := `C:\A\app.exe`
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	setApprovedBinary(t, e, e.Name, approvedOff)
	setApprovedBinary(t, e, "Another Program", approvedOff)
	if on, _ := e.Enabled(exe); on {
		t.Fatal("must be off while the Approved value says disabled")
	}
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	if valueExists(t, e.Approved, e.Name) {
		t.Fatal("Set(on) must remove this program's Approved value")
	}
	if !valueExists(t, e.Approved, "Another Program") {
		t.Fatal("another program's Approved value must stay")
	}
	if on, err := e.Enabled(exe); !on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
}

func TestSetOffRemovesBothValues(t *testing.T) {
	e := testApprovedEntry(t)
	exe := `C:\A\app.exe`
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	setApprovedBinary(t, e, e.Name, approvedOn)
	setApprovedBinary(t, e, "Another Program", approvedOn)
	if err := e.Set(exe, false); err != nil {
		t.Fatal(err)
	}
	if valueExists(t, e.Key, e.Name) {
		t.Fatal("Set(off) must remove the Run value")
	}
	if valueExists(t, e.Approved, e.Name) {
		t.Fatal("Set(off) must remove this program's Approved value")
	}
	if !valueExists(t, e.Approved, "Another Program") {
		t.Fatal("another program's Approved value must stay")
	}
	if on, err := e.Enabled(exe); on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
}

// With Approved empty, Set on, Enabled, Set off and Enabled again give the same answers as a
// Run value alone gives.
func TestEmptyApprovedFieldKeepsOldBehaviour(t *testing.T) {
	e := testEntry(t)
	if e.Approved != "" {
		t.Fatal("testEntry must leave Approved empty")
	}
	exe := `C:\A\app.exe`
	if err := e.Set(exe, true); err != nil {
		t.Fatal(err)
	}
	if on, err := e.Enabled(exe); !on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
	if err := e.Set(exe, false); err != nil {
		t.Fatal(err)
	}
	if on, err := e.Enabled(exe); on || err != nil {
		t.Fatalf("got %v, %v", on, err)
	}
}
