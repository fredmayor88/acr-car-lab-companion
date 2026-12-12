//go:build windows

package keepwindow

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestActCtxIsACTCTXW(t *testing.T) {
	want := uintptr(56) // 64-bit Windows
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 32
	}
	if got := unsafe.Sizeof(actCtx{}); got != want {
		t.Fatalf("actCtx is %d bytes, want %d", got, want)
	}
}

func moduleFile(t *testing.T, h windows.Handle) string {
	t.Helper()
	var buf [windows.MAX_LONG_PATH]uint16
	n, err := windows.GetModuleFileName(h, &buf[0], uint32(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	return windows.UTF16ToString(buf[:n])
}

// With themed's activation context, comctl32.dll is version 6 (the system's side-by-side copy),
// even when version 5 is loaded already; the up and down buttons' class registers. No window is
// made.
func TestThemedLoadsCommonControls6(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	classic, err := loadCommonControls()
	if err != nil {
		t.Fatal(err)
	}
	classicFile := moduleFile(t, classic)

	undo, err := themed()
	if err != nil {
		t.Fatalf("themed: %v", err)
	}
	defer undo()
	v6, err := loadCommonControls()
	if err != nil {
		t.Fatal(err)
	}
	file := strings.ToLower(moduleFile(t, v6))
	if !strings.Contains(file, "microsoft.windows.common-controls") || !strings.Contains(file, "_6.0.") {
		t.Fatalf("comctl32.dll under the activation context is %s (without it %s), want the version 6 copy", file, classicFile)
	}
	t.Logf("comctl32.dll: %s without the activation context, %s with it", classicFile, file)
	if err := initCommonControls(); err != nil {
		t.Fatal(err)
	}
}
