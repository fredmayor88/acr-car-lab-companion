//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-car-lab-companion/internal/applog"
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndAlias     = 0x00010000
)

var procPlaySound = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")

// playStartSound plays the Windows "Asterisk" sound once, without waiting for it. It follows
// the user's sound settings: silent when system sounds are off, no fallback beep. A failure
// only writes a log line.
func playStartSound(lg *applog.Log) {
	if err := procPlaySound.Find(); err != nil { // Call would panic on a missing procedure
		lg.Printf("chime not played: %v", err)
		return
	}
	alias, _ := windows.UTF16PtrFromString("SystemAsterisk")
	r, _, err := procPlaySound.Call(uintptr(unsafe.Pointer(alias)), 0, sndAlias|sndAsync|sndNoDefault)
	if r == 0 {
		lg.Printf("chime not played: %v", winReason(err))
	}
}
