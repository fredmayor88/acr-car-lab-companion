//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// build builds the stand-in as acr.exe in a temporary folder.
func build(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "acr.exe")
	out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return exe
}

// skipIfGameMapping skips the test when `Local\acpmf_physics` exists: the real game may run.
func skipIfGameMapping(t *testing.T) {
	t.Helper()
	if mappingExists(physicsName) {
		t.Skipf("%s exists (the game, or another stand-in, may be running); not touching it", physicsName)
	}
}

// writeRecording writes a recording file: one record per entry of ids, spaced step apart. A
// record whose id is negative is an empty packet of id -id (every byte after the number zero).
func writeRecording(t *testing.T, ids []int, step time.Duration) string {
	t.Helper()
	var b bytes.Buffer
	for i, id := range ids {
		rec := make([]byte, recordBytes)
		binary.LittleEndian.PutUint64(rec, uint64(time.Duration(i)*step/time.Microsecond))
		if id > 0 {
			binary.LittleEndian.PutUint32(rec[8:], uint32(id))
			rec[8+4] = 9
			rec[8+799] = byte(id)
		} else {
			binary.LittleEndian.PutUint32(rec[8:], uint32(-id))
		}
		b.Write(rec)
	}
	p := filepath.Join(t.TempDir(), "rec.bin")
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// openPage opens a mapping for reading and returns its first 4096 bytes.
func openPage(name string) ([]byte, func(), bool) {
	p, _ := windows.UTF16PtrFromString(name)
	h, _, _ := procOpenFileMappingW.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(p)))
	if h == 0 {
		return nil, nil, false
	}
	at, err := windows.MapViewOfFile(windows.Handle(h), windows.FILE_MAP_READ, 0, 0, 4096)
	if err != nil {
		windows.CloseHandle(windows.Handle(h))
		return nil, nil, false
	}
	data := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&at))), 4096)
	return data, func() { windows.UnmapViewOfFile(at); windows.CloseHandle(windows.Handle(h)) }, true
}

func utf16At(page []byte, at, n int) string {
	u := make([]uint16, n)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(page[at+2*i:])
	}
	return string(utf16.Decode(u))
}

func TestPlaysRecording(t *testing.T) {
	skipIfGameMapping(t)
	exe := build(t)
	// 1 and 3 are live packets, 2 is an empty one: it must reach the page as it is.
	rec := writeRecording(t, []int{1, -2, 3}, 300*time.Millisecond)
	cmd := exec.Command(exe, rec)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })

	var phys, static, gfx []byte
	deadline := time.Now().Add(5 * time.Second)
	for phys == nil || static == nil || gfx == nil {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in's pages did not appear")
		}
		if static == nil {
			var c func()
			if static, c, _ = openPage(staticName); c != nil {
				defer c()
			}
		}
		if gfx == nil {
			var c func()
			if gfx, c, _ = openPage(graphicsName); c != nil {
				defer c()
			}
		}
		if phys == nil {
			var c func()
			if phys, c, _ = openPage(physicsName); c != nil {
				defer c()
			}
		}
		time.Sleep(time.Millisecond)
	}
	if got := utf16At(static, 68, len("Lancia Stratos HF")); got != "Lancia Stratos HF" {
		t.Errorf("car at 68: %q", got)
	}
	if got := utf16At(static, 134, len("Greece Loutraki - Aghii Theodori")); got != "Greece Loutraki - Aghii Theodori" {
		t.Errorf("track at 134: %q", got)
	}

	seen := map[uint32][2]byte{} // packet number -> bytes 4 and 799
	for time.Now().Before(deadline) {
		id := binary.LittleEndian.Uint32(phys)
		if id != 0 {
			seen[id] = [2]byte{phys[4], phys[799]}
		}
		if len(seen) == 3 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	want := map[uint32][2]byte{1: {9, 1}, 2: {0, 0}, 3: {9, 3}}
	for id, w := range want {
		if seen[id] != w {
			t.Errorf("packet %d: bytes 4 and 799 = %v, want %v (seen %v)", id, seen[id], w, seen)
		}
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("exit: %v", err)
		}
		// Packet 1 is the first live packet (3 ms on the clock: the first write). Packet 3 makes
		// 6 ms: no new write. The empty packet 2 changes nothing.
		if n := binary.LittleEndian.Uint32(gfx); n != 1 {
			t.Errorf("graphics packet number %d, want 1", n)
		}
		if got := utf16At(gfx, 12, len("00:00.003")); got != "00:00.003" {
			t.Errorf("stage clock at 12: %q, want 00:00.003", got)
		}
		if binary.LittleEndian.Uint16(gfx[12+2*len("00:00.003"):]) != 0 {
			t.Errorf("the clock text is not ended by a zero")
		}
	case <-time.After(5 * time.Second):
		t.Error("the stand-in did not exit at the end of the recording")
	}
}

func TestRefusesWhenMappingExists(t *testing.T) {
	skipIfGameMapping(t)
	exe := build(t)
	rec := writeRecording(t, []int{1}, time.Millisecond)

	name, _ := windows.UTF16PtrFromString(physicsName)
	h, err := windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_READWRITE, 0, 4096, name)
	if err != nil {
		t.Fatalf("create mapping: %v", err)
	}
	defer windows.CloseHandle(h)

	var stderr bytes.Buffer
	cmd := exec.Command(exe, rec)
	cmd.Stderr = &stderr
	err = cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 {
		t.Fatalf("want exit code 2, got %v", err)
	}
	if stderr.Len() == 0 {
		t.Error("nothing on stderr")
	}
}

func TestBadArguments(t *testing.T) {
	exe := build(t)
	for _, args := range [][]string{{}, {filepath.Join(t.TempDir(), "missing.bin")}} {
		var stderr bytes.Buffer
		cmd := exec.Command(exe, args...)
		cmd.Stderr = &stderr
		ee, ok := cmd.Run().(*exec.ExitError)
		if !ok || ee.ExitCode() != 2 || stderr.Len() == 0 {
			t.Errorf("%v: err %v, stderr %q", args, ee, stderr.String())
		}
	}
	bad := filepath.Join(t.TempDir(), "bad.bin")
	os.WriteFile(bad, make([]byte, 809), 0o600)
	if ee, ok := exec.Command(exe, bad).Run().(*exec.ExitError); !ok || ee.ExitCode() != 2 {
		t.Errorf("a file that is not whole records: %v", ee)
	}
}

func TestStageClock(t *testing.T) {
	var c stageClock
	step := func(live bool, wantText string) {
		t.Helper()
		got, wrote := c.step(live)
		if wrote != (wantText != "") || got != wantText {
			t.Fatalf("step(%v) = %q, %v; want %q", live, got, wrote, wantText)
		}
	}
	step(false, "")         // nothing played yet: nothing to write
	step(true, "00:00.003") // 3 ms: the first write
	step(true, "")          // 6 ms
	step(true, "")          // 9 ms
	step(false, "")         // an empty packet: the text stays
	step(true, "00:00.012") // 12 ms: a new 10 ms step
	step(true, "")          // 15 ms
	step(true, "")          // 18 ms
	step(true, "00:00.021") // 21 ms

	var minute stageClock
	for i := 1; i <= 20000; i++ {
		text, wrote := minute.step(true)
		if i == 20000 && (!wrote || text != "01:00.000") {
			t.Fatalf("packet 20000 (60000 ms): %q, %v; want 01:00.000", text, wrote)
		}
	}
}
