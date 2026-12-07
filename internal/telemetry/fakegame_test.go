package telemetry

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fakeSize is the size of each of the stand-in's two pages.
const fakeSize = 4096

// fakeGame stands in for the game: it creates the two mappings under test-only names and
// writes packets into the physics page.
type fakeGame struct {
	t                *testing.T
	physics, static  string // mapping names
	physH, staticH   windows.Handle
	physAt, staticAt uintptr
	phys             []byte
	staticPage       []byte
}

// newFakeGame creates the stand-in's mappings. They are closed when the test ends.
func newFakeGame(t *testing.T) *fakeGame {
	t.Helper()
	g := &fakeGame{
		t:       t,
		physics: fmt.Sprintf(`Local\acr-test-physics-%d`, os.Getpid()),
		static:  fmt.Sprintf(`Local\acr-test-static-%d`, os.Getpid()),
	}
	g.create(false)
	t.Cleanup(g.close)
	return g
}

// open creates both mappings again after close. The recorder may still hold the old ones open;
// then the stand-in gets those, and the physics page keeps its last packet.
func (g *fakeGame) open() { g.create(true) }

// create creates both mappings and fills the static page with 0x55. The physics page of a new
// mapping is all zero. Unless mayExist, a mapping that already exists fails the test.
func (g *fakeGame) create(mayExist bool) {
	g.t.Helper()
	g.physH, g.physAt, g.phys = createPage(g.t, g.physics, mayExist)
	g.staticH, g.staticAt, g.staticPage = createPage(g.t, g.static, mayExist)
	g.setStatic(0x55)
}

// setStatic fills the static page with b.
func (g *fakeGame) setStatic(b byte) {
	for i := range g.staticPage {
		g.staticPage[i] = b
	}
}

// close closes both mappings. Safe to call twice.
func (g *fakeGame) close() {
	if g.physAt != 0 {
		windows.UnmapViewOfFile(g.physAt)
		windows.CloseHandle(g.physH)
		windows.UnmapViewOfFile(g.staticAt)
		windows.CloseHandle(g.staticH)
		g.physAt, g.staticAt, g.phys, g.staticPage = 0, 0, nil, nil
	}
}

// write puts a live packet in the physics page: 1 at offset 4 (so the packet is never empty,
// even when byte(id) is 0) and byte(id) at offset 799 first, then id at offset 0.
func (g *fakeGame) write(id uint32) {
	g.phys[4] = 1
	g.phys[799] = byte(id)
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&g.phys[0])), id)
}

// writeEmpty puts an empty packet in the physics page, as the game does in a pause: bytes 4
// and up zero first, then id at offset 0.
func (g *fakeGame) writeEmpty(id uint32) {
	for i := 4; i < len(g.phys); i++ {
		g.phys[i] = 0
	}
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&g.phys[0])), id)
}

// clear zeroes the physics page.
func (g *fakeGame) clear() {
	for i := range g.phys {
		g.phys[i] = 0
	}
}

func createPage(t *testing.T, name string, mayExist bool) (windows.Handle, uintptr, []byte) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_READWRITE, 0, fakeSize, p)
	if h != 0 && errors.Is(err, windows.ERROR_ALREADY_EXISTS) && mayExist {
		err = nil
	}
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		t.Fatalf("create %s: %v", name, err)
	}
	at, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE, 0, 0, fakeSize)
	if err != nil {
		windows.CloseHandle(h)
		t.Fatalf("map %s: %v", name, err)
	}
	return h, at, unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&at))), fakeSize)
}
