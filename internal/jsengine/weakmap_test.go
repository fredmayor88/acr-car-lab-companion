package jsengine

import (
	"os"
	"testing"
	"testing/fstest"
)

// weakJS: a module-level WeakMap that lives on, as the site's caches do, and keys of 16 MB whose value refers back to
// the key, directly or by a closure. Each call makes one such entry and drops the key.
const weakJS = `
const cache = new WeakMap();
export const direct = () => { const key = { data: new Uint8Array(16 << 20) }; cache.set(key, { key, n: 1 }); return 1; };
export const closure = () => { const key = { data: new Uint8Array(16 << 20) }; cache.set(key, () => key.data.length); return 1; };
`

// A WeakMap entry whose value refers back to its key is freed with the key: 30 keys of 16 MB each, one at a time, fit
// in 200 MB. The engine's own WeakMap held each value as long as the map lived, so every key stayed.
func TestAWeakMapFreesAValueThatRefersBackToItsKey(t *testing.T) {
	for _, fn := range []string{"direct", "closure"} {
		e, err := New(fstest.MapFS{"w.js": {Data: []byte(weakJS)}}, MemoryLimit(200<<20))
		if err != nil {
			t.Fatal(err)
		}
		load(t, e, "w", "w.js")
		for i := range 30 {
			if _, err := e.Call(within(t, guard), "w", fn); err != nil {
				t.Errorf("%s, key %d: %v", fn, i+1, err)
				break
			}
		}
		e.Close()
	}
}

// The WeakMap the engine gives behaves as the language's: testdata/js/weakmap.js lists every case that does not.
func TestTheWeakMapsBehaviour(t *testing.T) {
	e := start(t, os.DirFS("testdata"))
	load(t, e, "wm", "js/weakmap.js")
	got, err := e.Call(within(t, guard), "wm", "checks")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "[]" {
		t.Errorf("cases that came out other than the language's WeakMap: %s", got)
	}
}
