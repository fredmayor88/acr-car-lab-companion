package jsengine

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
	"time"
)

// With a memory limit, JavaScript that needs more gets "out of memory" (IsOutOfMemory); every VM the engine makes has
// the limit, also one made after a cancel. Without one, it gets what it needs.
func TestMemoryLimit(t *testing.T) {
	files := fstest.MapFS{"m.js": {Data: []byte(`
const kept = [];
export const keep = mb => { for (let i = 0; i < mb; i++) kept.push(new Uint8Array(1 << 20)); return kept.length; };
export const free = () => { kept.length = 0; return 0; };
export const spin = () => { for (;;) {} };
export const small = () => 1 + 1;
`)}}
	e, err := New(files, MemoryLimit(64<<20))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	load(t, e, "m", "m.js")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if r, err := e.Call(ctx, "m", "keep", 16); err != nil || string(r) != "16" {
		t.Fatalf("16 MB: %s %v", r, err)
	}
	// a cancel makes a new VM (what it kept is gone): it has the limit too
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := e.Call(short, "m", "spin"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("spin: %v", err)
	}
	if r, err := e.Call(ctx, "m", "keep", 1); err != nil || string(r) != "1" {
		t.Fatalf("1 MB in the new VM: %s %v", r, err)
	}
	if _, err := e.Call(ctx, "m", "keep", 100); !IsOutOfMemory(err) {
		t.Fatalf("100 MB more: %v", err)
	}
	// the VM still holds the memory: even a small call can fail now (the caller closes the engine)
	if _, err := e.Call(ctx, "m", "small"); err != nil && !IsOutOfMemory(err) {
		t.Fatalf("small: %v", err)
	}
	if IsOutOfMemory(errors.New("out of memory")) || IsOutOfMemory(&Error{Name: "TypeError", Message: "out of memory"}) {
		t.Error("IsOutOfMemory of other errors")
	}
	// without a limit
	u := start(t, files)
	load(t, u, "m", "m.js")
	if r, err := u.Call(ctx, "m", "keep", 100); err != nil || string(r) != "100" {
		t.Fatalf("no limit: %s %v", r, err)
	}
}
