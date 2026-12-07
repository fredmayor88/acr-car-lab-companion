//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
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

// winReason replaces the error of a failed Windows call when Windows set none (Errno 0,
// "The operation completed successfully").
func winReason(err error) error {
	if err == windows.Errno(0) {
		return errors.New("unknown error")
	}
	return err
}

// copyText puts text on the clipboard as Unicode text. On failure the clipboard keeps what
// it had.
func copyText(text string) error {
	// Windows ties an open clipboard to the thread that opened it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}

	// Fill the memory first, so nothing below can fail after the clipboard is emptied
	// except SetClipboardData itself.
	size := uintptr(len(u)) * 2 // UTF-16, with the terminating zero
	mem, _, err := procGlobalAlloc.Call(gmemMoveable, size)
	if mem == 0 {
		return fmt.Errorf("allocate memory: %w", winReason(err))
	}
	p, _, err := procGlobalLock.Call(mem)
	if p == 0 {
		procGlobalFree.Call(mem)
		return fmt.Errorf("lock memory: %w", winReason(err))
	}
	dst := unsafe.Slice((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(u))
	copy(dst, u)
	procGlobalUnlock.Call(mem)

	// Another program may hold the clipboard for a moment.
	for try := 1; ; try++ {
		r, _, err := procOpenClip.Call(0)
		if r != 0 {
			break
		}
		if try == 10 {
			procGlobalFree.Call(mem)
			return fmt.Errorf("open the clipboard: %w", winReason(err))
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer procCloseClip.Call()

	if r, _, err := procEmptyClip.Call(); r == 0 {
		procGlobalFree.Call(mem)
		return fmt.Errorf("empty the clipboard: %w", winReason(err))
	}
	if r, _, err := procSetClipData.Call(cfUnicodeText, mem); r == 0 {
		procGlobalFree.Call(mem) // the system owns the memory only after a successful call
		return fmt.Errorf("set the clipboard: %w", winReason(err))
	}
	return nil
}
