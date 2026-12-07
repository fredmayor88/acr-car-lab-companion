//go:build windows

package main

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 2
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	procOpenClip     = user32.NewProc("OpenClipboard")
	procEmptyClip    = user32.NewProc("EmptyClipboard")
	procSetClipData  = user32.NewProc("SetClipboardData")
	procCloseClip    = user32.NewProc("CloseClipboard")
	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
)

// copyText puts text on the clipboard as Unicode text.
func copyText(text string) error {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}

	// Another program may hold the clipboard for a moment.
	for try := 1; ; try++ {
		r, _, err := procOpenClip.Call(0)
		if r != 0 {
			break
		}
		if try == 10 {
			return fmt.Errorf("open the clipboard: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer procCloseClip.Call()

	if r, _, err := procEmptyClip.Call(); r == 0 {
		return fmt.Errorf("empty the clipboard: %w", err)
	}
	size := uintptr(len(u)) * 2 // UTF-16, with the terminating zero
	mem, _, err := procGlobalAlloc.Call(gmemMoveable, size)
	if mem == 0 {
		return fmt.Errorf("allocate memory: %w", err)
	}
	p, _, err := procGlobalLock.Call(mem)
	if p == 0 {
		procGlobalFree.Call(mem)
		return fmt.Errorf("lock memory: %w", err)
	}
	dst := unsafe.Slice((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(u))
	copy(dst, u)
	procGlobalUnlock.Call(mem)

	if r, _, err := procSetClipData.Call(cfUnicodeText, mem); r == 0 {
		procGlobalFree.Call(mem) // the system owns the memory only after a successful call
		return fmt.Errorf("set the clipboard: %w", err)
	}
	return nil
}
