//go:build windows

package renameover

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// holdFor opens p, as a program that reads it does, and closes it after d. The handle shares reading and writing but
// not deleting, so renaming over p fails while it is open.
func holdFor(t *testing.T, p string, d time.Duration) (closed chan struct{}) {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	closed = make(chan struct{})
	go func() {
		time.Sleep(d)
		f.Close()
		close(closed)
	}()
	return closed
}

func files(t *testing.T) (tmp, target string) {
	t.Helper()
	dir := t.TempDir()
	tmp, target = filepath.Join(dir, "new.tmp"), filepath.Join(dir, "file.json")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	return tmp, target
}

func counted(t *testing.T) *atomic.Int32 {
	var n atomic.Int32
	old := rename
	rename = func(a, b string) error { n.Add(1); return old(a, b) }
	t.Cleanup(func() { rename = old })
	return &n
}

func TestARenameWaitsForAShortReader(t *testing.T) {
	tmp, target := files(t)
	n := counted(t)
	closed := holdFor(t, target, 60*time.Millisecond)
	if err := Rename(tmp, target); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	<-closed
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("the file holds %q", b)
	}
	if n.Load() < 2 {
		t.Errorf("%d tries: the reader did not hold the file", n.Load())
	}
}

func TestARenameGivesUpAfterFiveTries(t *testing.T) {
	tmp, target := files(t)
	n := counted(t)
	closed := holdFor(t, target, 500*time.Millisecond)
	began := time.Now()
	err := Rename(tmp, target)
	took := time.Since(began)
	<-closed
	if err == nil {
		t.Fatal("no error while the file was held the whole time")
	}
	if n.Load() != 5 || took < 4*40*time.Millisecond {
		t.Errorf("%d tries in %s, want 5 tries 40 ms apart", n.Load(), took)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Errorf("the file holds %q", b)
	}
}

func TestOtherErrorsAreNotTriedAgain(t *testing.T) {
	dir := t.TempDir()
	n := counted(t)
	if err := Rename(filepath.Join(dir, "missing.tmp"), filepath.Join(dir, "x")); err == nil {
		t.Fatal("no error")
	}
	if n.Load() != 1 {
		t.Errorf("%d tries for a missing file", n.Load())
	}
}
