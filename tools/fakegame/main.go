//go:build windows

// Command fakegame stands in for the game, for checks of the companion app without the game.
// Built as acr.exe (so the app's game check finds it), it creates the game's two shared memory
// pages and plays a recording of the physics page into them.
//
// Usage: acr.exe <recording.bin> [--loop]
//
// The recording is a file of 808-byte records: the time in microseconds (int64, little-endian),
// then the 800 bytes of the physics packet. The stand-in does not read the bytes: it writes each
// packet to the page as it is in the file, empty ones included, at the recorded spacing.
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
	physicsName = `Local\acpmf_physics`
	staticName  = `Local\acpmf_static`
	packetBytes = 800
	recordBytes = 8 + packetBytes
	pageBytes   = 4096
	car         = "Lancia Stratos HF"
	track       = "Greece Loutraki - Aghii Theodori"
	carAt       = 68
	trackAt     = 134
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
	phys, closePhys, err := create(physicsName, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer closePhys()

	for {
		play(phys, data)
		if !loop {
			return 0
		}
	}
}

func usage() int {
	fmt.Fprintln(os.Stderr, "usage: acr.exe <recording.bin> [--loop]")
	return 2
}

// play writes every packet of data to the page at the spacing of the record times.
func play(phys, data []byte) {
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
	}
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
