//go:build windows

package main

import (
	_ "embed"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/applog"
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
)

// The start sound: a short two-note blip (start.wav, 120 ms, made for this program).
//
//go:embed start.wav
var startSound []byte

var procPlaySound = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")

// playStartSound plays the program's own short sound once, without waiting for it. It follows
// the Windows volume and mute; there is no fallback beep. The bytes are part of the program, so
// they stay valid while the sound plays. A failure only writes a log line.
func playStartSound(lg *applog.Log) {
	if err := procPlaySound.Find(); err != nil { // Call would panic on a missing procedure
		lg.Printf("chime not played: %v", err)
		return
	}
	r, _, err := procPlaySound.Call(uintptr(unsafe.Pointer(&startSound[0])), 0, sndMemory|sndAsync|sndNoDefault)
	if r == 0 {
		lg.Printf("chime not played: %v", winReason(err))
	}
}
