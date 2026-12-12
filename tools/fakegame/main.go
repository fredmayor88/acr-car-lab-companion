//go:build windows

// Command fakegame stands in for the game, for checks of the companion app without the game.
// Built as acr.exe (so the app's game check finds it), it creates the game's three shared memory
// pages and plays a recording of the physics page into them.
//
// Usage: acr.exe <recording.bin> [--loop]
//
// The recording is a file of 808-byte records: the time in microseconds (int64, little-endian),
// then the 800 bytes of the physics packet. The stand-in does not read the bytes: it writes each
// packet to the page as it is in the file, empty ones included, at the recorded spacing.
//
// The graphics page (4096 bytes) holds a running stage clock, as the game's does: the packet
// number (int32, byte 0) goes up by one at each write; the clock is text at byte 12 (UTF-16,
// little endian, ended by zeros) as mm:ss.mmm. The clock counts 3 ms for each non-empty packet
// played since the start (so over loops too) and the text is rewritten every 10 ms of that count,
// about 100 times a second. While empty packets are played the text stays. The page is all zero
// until the first non-empty packet.
//
// Never build it into the repository and never run it while the real game runs.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	physicsName  = `Local\acpmf_physics`
	staticName   = `Local\acpmf_static`
	graphicsName = `Local\acpmf_graphics`
	clockAt      = 12 // the stage clock text in the graphics page
	clockUnits   = 15 // its length in UTF-16 units, the zero end included
	packetMs     = 3  // the clock counts this many ms for each non-empty packet
	rewriteMs    = 10 // and the text is rewritten when this many ms have passed
	packetBytes  = 800
	recordBytes  = 8 + packetBytes
	pageBytes    = 4096
	car          = "Lancia Stratos HF"
	track        = "Greece Loutraki - Aghii Theodori"
	carAt        = 68
	trackAt      = 134
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procOpenFileMappingW = kernel32.NewProc("OpenFileMappingW")
)

func main() {
	os.Exit(run())
}

func run() int {
	var file string
	loop := false
	for _, a := range os.Args[1:] {
		switch {
		case a == "--loop":
			loop = true
		case file == "" && a != "" && a[0] != '-':
			file = a
		default:
			return usage()
		}
	}
	if file == "" {
		return usage()
	}
	data, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot read the recording:", err)
		return 2
	}
	if len(data) == 0 || len(data)%recordBytes != 0 {
		fmt.Fprintf(os.Stderr, "%s is not a recording: its size is not a whole number of %d-byte records\n", file, recordBytes)
		return 2
	}
	if mappingExists(physicsName) {
		fmt.Fprintln(os.Stderr, physicsName+" already exists (the game may be running): not starting")
		return 2
	}
	if mappingExists(staticName) {
		// Another program keeps the static page open; the stand-in uses it and writes its two names.
		fmt.Fprintln(os.Stderr, staticName+" already exists: using it")
	}

	// The static page first: whoever opens the physics page then finds the static page too.
	static, closeStatic, err := create(staticName, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer closeStatic()
	putUTF16(static[carAt:], car)
	putUTF16(static[trackAt:], track)
	gfx, closeGfx, err := create(graphicsName, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer closeGfx()
	phys, closePhys, err := create(physicsName, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer closePhys()

	var clock stageClock
	for {
		play(phys, gfx, &clock, data)
		if !loop {
			return 0
		}
	}
}

func usage() int {
	fmt.Fprintln(os.Stderr, "usage: acr.exe <recording.bin> [--loop]")
	return 2
}

// play writes every packet of data to the physics page at the spacing of the record times, and
// the stage clock to the graphics page.
func play(phys, gfx []byte, clock *stageClock, data []byte) {
	first := int64(binary.LittleEndian.Uint64(data))
	start := time.Now()
	for off := 0; off < len(data); off += recordBytes {
		rec := data[off : off+recordBytes]
		at := time.Duration(int64(binary.LittleEndian.Uint64(rec))-first) * time.Microsecond
		for {
			wait := at - time.Since(start)
			if wait <= 0 {
				break
			}
			if wait > 2*time.Millisecond {
				time.Sleep(wait - time.Millisecond)
			}
		}
		publish(phys, rec[8:])
		live := false
		for _, b := range rec[8+4:] {
			if b != 0 {
				live = true
				break
			}
		}
		if text, wrote := clock.step(live); wrote {
			publishClock(gfx, text)
		}
	}
}

// stageClock is the running stage clock of the graphics page.
type stageClock struct {
	ms    int // ms counted so far
	last  int // the ms of the last write; meaningful once wrote is true
	wrote bool
}

// step plays one packet. It returns the text to write and true when the clock is to be rewritten.
func (c *stageClock) step(live bool) (string, bool) {
	if !live {
		return "", false
	}
	c.ms += packetMs
	if c.wrote && c.ms/rewriteMs == c.last/rewriteMs {
		return "", false
	}
	c.last, c.wrote = c.ms, true
	return fmt.Sprintf("%02d:%02d.%03d", c.ms/60000, c.ms/1000%60, c.ms%1000), true
}

// publishClock writes the clock text and then the packet number, one more than before.
func publishClock(gfx []byte, text string) {
	var buf [2 * clockUnits]byte
	putUTF16(buf[:2*(clockUnits-1)], text)
	copy(gfx[clockAt:], buf[:])
	n := atomic.LoadUint32((*uint32)(unsafe.Pointer(&gfx[0])))
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&gfx[0])), n+1)
}

// publish writes a packet the way the game does: bytes 4 and up first, the packet number last.
func publish(phys, packet []byte) {
	copy(phys[4:packetBytes], packet[4:])
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&phys[0])), binary.LittleEndian.Uint32(packet))
}

func putUTF16(dst []byte, s string) {
	u, _ := windows.UTF16FromString(s)
	for i, c := range u {
		binary.LittleEndian.PutUint16(dst[2*i:], c)
	}
}

// mappingExists reports whether a mapping with this name exists.
func mappingExists(name string) bool {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	h, _, _ := procOpenFileMappingW.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(p)))
	if h == 0 {
		return false
	}
	windows.CloseHandle(windows.Handle(h))
	return true
}

// create makes a named mapping of pageBytes and returns its bytes, writable. A mapping that
// exists already is an error, unless mayExist.
func create(name string, mayExist bool) ([]byte, func(), error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, nil, err
	}
	h, err := windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_READWRITE, 0, pageBytes, p)
	if h != 0 && mayExist && errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		err = nil
	}
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, nil, fmt.Errorf("cannot create %s: %w", name, err)
	}
	at, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE, 0, 0, pageBytes)
	if err != nil {
		windows.CloseHandle(h)
		return nil, nil, fmt.Errorf("cannot map %s: %w", name, err)
	}
	data := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&at))), pageBytes)
	return data, func() { windows.UnmapViewOfFile(at); windows.CloseHandle(h) }, nil
}
