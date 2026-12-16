package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// gate is a calculation the test lets end: each started calculation reports its key on started, then waits for a
// value on its own channel in answers (or for release to close).
type gate struct {
	started chan string
	calls   atomic.Int32
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	answers map[string]chan result
}

// newGate makes a gate whose calculations all end when the test ends.
func newGate(t *testing.T) *gate {
	g := &gate{started: make(chan string, 64), release: make(chan struct{}), answers: map[string]chan result{}}
	t.Cleanup(g.releaseAll)
	return g
}

func (g *gate) releaseAll() { g.once.Do(func() { close(g.release) }) }

func (g *gate) answerOf(key string) chan result {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.answers[key] == nil {
		g.answers[key] = make(chan result, 1)
	}
	return g.answers[key]
}

func (g *gate) run(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
	g.calls.Add(1)
	key := tool + " " + string(args)
	ch := g.answerOf(key)
	g.started <- key
	select {
	case r := <-ch:
		return r.answer, r.err
	case <-g.release:
		return json.RawMessage(`{"released":true}`), nil
	}
}

func (g *gate) finish(t *testing.T, key, answer string) {
	t.Helper()
	g.answerOf(key) <- result{answer: json.RawMessage(answer)}
}

func (g *gate) waitStarted(t *testing.T) string {
	t.Helper()
	select {
	case k := <-g.started:
		return k
	case <-time.After(5 * time.Second):
		t.Fatal("no calculation started")
		return ""
	}
}

func newWorks(t *testing.T, run func(context.Context, string, json.RawMessage) (json.RawMessage, error)) *works {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return newWorkKeeper(ctx, run, nil)
}

// never is a timeout that does not come
var never <-chan time.Time

func expired() <-chan time.Time {
	c := make(chan time.Time, 1)
	c <- time.Now()
	return c
}

func TestSameArgsInAnotherOrderAreTheSameKey(t *testing.T) {
	a := keyOf("measure", json.RawMessage(`{"run":"a.acrdrive","values":["speed_kmh",1.50],"b":{"y":1,"x":2}}`))
	b := keyOf("measure", json.RawMessage("{ \"b\" : {\"x\":2, \"y\":1},\n\t\"values\": [ \"speed_kmh\", 1.50 ], \"run\":\"a.acrdrive\" }"))
	if a != b {
		t.Fatalf("keys differ:\n%q\n%q", a, b)
	}
	if keyOf("measure", nil) != keyOf("measure", json.RawMessage(" {} ")) {
		t.Fatal("no arguments and {} differ")
	}
	if keyOf("measure", json.RawMessage(`{"a":1}`)) == keyOf("series", json.RawMessage(`{"a":1}`)) {
		t.Fatal("two tools share a key")
	}
	if keyOf("measure", json.RawMessage(`{"a":1}`)) == keyOf("measure", json.RawMessage(`{"a":2}`)) {
		t.Fatal("two values share a key")
	}
	if keyOf("measure", json.RawMessage(`["a","b"]`)) == keyOf("measure", json.RawMessage(`["b","a"]`)) {
		t.Fatal("the order inside a list must count")
	}
}

func TestReadyAtOnce(t *testing.T) {
	ws := newWorks(t, func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"ok":1}`), nil
	})
	r, ready := ws.get(context.Background(), never, "list_runs", nil)
	if !ready || string(r.answer) != `{"ok":1}` || r.err != nil {
		t.Fatalf("got %s, %v, ready %v", r.answer, r.err, ready)
	}
	if n := ws.kept(); n != 0 {
		t.Fatalf("%d kept after the answer was given", n)
	}
}

func TestStillCalculatingThenTheResultOnce(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	args := json.RawMessage(`{"run":"a.acrdrive"}`)

	if _, ready := ws.get(context.Background(), expired(), "run_overview", args); ready {
		t.Fatal("ready before the calculation ended")
	}
	key := g.waitStarted(t)
	g.finish(t, key, `{"stage":"x"}`)
	ws.waitEnded(t, 1)

	r, ready := ws.get(context.Background(), expired(), "run_overview", args)
	if !ready || string(r.answer) != `{"stage":"x"}` {
		t.Fatalf("second call: %s, ready %v", r.answer, ready)
	}
	if g.calls.Load() != 1 {
		t.Fatalf("calculated %d times", g.calls.Load())
	}
	// given once: the next call calculates again
	go ws.get(context.Background(), expired(), "run_overview", args)
	g.waitStarted(t)
	if g.calls.Load() != 2 {
		t.Fatalf("calculated %d times, want a new calculation", g.calls.Load())
	}
}

func TestJoinWhileRunning(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	if _, ready := ws.get(context.Background(), expired(), "measure", json.RawMessage(`{"a":1,"b":2}`)); ready {
		t.Fatal("ready")
	}
	key := g.waitStarted(t)

	type got struct {
		r     result
		ready bool
	}
	out := make(chan got, 2)
	for range 2 {
		go func() {
			r, ready := ws.get(context.Background(), never, "measure", json.RawMessage(`{ "b": 2, "a": 1 }`))
			out <- got{r, ready}
		}()
	}
	ws.waitWaiting(t, 2)
	g.finish(t, key, `{"v":3}`)
	for range 2 {
		g := <-out
		if !g.ready || string(g.r.answer) != `{"v":3}` {
			t.Fatalf("joined call: %s, ready %v", g.r.answer, g.ready)
		}
	}
	if g.calls.Load() != 1 {
		t.Fatalf("calculated %d times", g.calls.Load())
	}
	if n := ws.kept(); n != 0 {
		t.Fatalf("%d kept", n)
	}
}

func TestCancelledCallLeavesTheWork(t *testing.T) {
	g := newGate(t)
	var workCtx context.Context
	ws := newWorks(t, func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
		workCtx = ctx
		return g.run(ctx, tool, args)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool)
	go func() {
		_, ready := ws.get(ctx, never, "events", nil)
		done <- ready
	}()
	key := g.waitStarted(t)
	cancel()
	if <-done {
		t.Fatal("a cancelled call says ready")
	}
	g.finish(t, key, `{"n":1}`)
	ws.waitEnded(t, 1)
	if workCtx.Err() != nil {
		t.Fatal("the calculation's context was cancelled by the call")
	}
	r, ready := ws.get(context.Background(), expired(), "events", nil)
	if !ready || string(r.answer) != `{"n":1}` || g.calls.Load() != 1 {
		t.Fatalf("after the cancel: %s, ready %v, %d calculations", r.answer, ready, g.calls.Load())
	}
}

func TestServerEndCancelsTheWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	ws := newWorkKeeper(ctx, func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		<-ctx.Done()
		ended <- ctx.Err()
		return nil, ctx.Err()
	}, nil)
	if _, ready := ws.get(context.Background(), expired(), "measure", nil); ready {
		t.Fatal("ready")
	}
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server's end did not reach the calculation")
	}
}

func TestUncollectedResultIsForgotten(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	ws.keep = 20 * time.Millisecond

	ws.get(context.Background(), expired(), "corners", nil)
	key := g.waitStarted(t)
	g.finish(t, key, `{"c":1}`)
	ws.waitEnded(t, 1)
	ws.waitFor(t, "the result forgotten", func() bool { return len(ws.all) == 0 })
	go ws.get(context.Background(), expired(), "corners", nil)
	g.waitStarted(t)
	if g.calls.Load() != 2 {
		t.Fatal("a forgotten result was given")
	}
}

func TestTheDefaultKeepIsTenMinutesAndEight(t *testing.T) {
	ws := newWorks(t, nil)
	if ws.keep != 10*time.Minute || ws.max != 8 {
		t.Fatalf("keep %v, max %d", ws.keep, ws.max)
	}
}

func TestAtMostEightKept(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	arg := func(i int) json.RawMessage { return json.RawMessage(`{"i":` + string(rune('0'+i)) + `}`) }

	// eight that end and are never collected, the oldest first
	for i := range 8 {
		ws.get(context.Background(), expired(), "measure", arg(i))
		key := g.waitStarted(t)
		g.finish(t, key, `{"i":`+string(rune('0'+i))+`}`)
		ws.waitEnded(t, i+1)
	}
	if n := ws.kept(); n != 8 {
		t.Fatalf("%d kept", n)
	}
	// a ninth forgets the oldest ended one
	ws.get(context.Background(), expired(), "measure", arg(8))
	g.waitStarted(t)
	if n := ws.kept(); n != 8 {
		t.Fatalf("%d kept", n)
	}
	r, ready := ws.get(context.Background(), expired(), "measure", arg(7))
	if !ready || string(r.answer) != `{"i":7}` {
		t.Fatalf("the newest one: %s, ready %v", r.answer, ready)
	}
	before := g.calls.Load()
	go ws.get(context.Background(), expired(), "measure", arg(0))
	g.waitStarted(t)
	if g.calls.Load() != before+1 {
		t.Fatal("the oldest one was still kept")
	}
}

func TestEightRunningMakeTheNinthWait(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	keys := make([]string, 8)
	for i := range 8 {
		ws.get(context.Background(), expired(), "measure", json.RawMessage(`{"i":`+string(rune('0'+i))+`}`))
		keys[i] = g.waitStarted(t)
	}
	// nothing ended: the ninth is not started and says still calculating
	if _, ready := ws.get(context.Background(), expired(), "measure", json.RawMessage(`{"i":9}`)); ready {
		t.Fatal("ready")
	}
	if g.calls.Load() != 8 {
		t.Fatalf("%d calculations, want 8", g.calls.Load())
	}
	// a waiting ninth starts as soon as a place is free
	out := make(chan result, 1)
	go func() {
		r, _ := ws.get(context.Background(), never, "measure", json.RawMessage(`{"i":9}`))
		out <- r
	}()
	ws.waitWaiting(t, 1)
	g.finish(t, keys[0], `{"i":0}`)
	key := g.waitStarted(t)
	g.finish(t, key, `{"i":9}`)
	if r := <-out; string(r.answer) != `{"i":9}` {
		t.Fatalf("got %s", r.answer)
	}
}

func TestPanicBecomesAnError(t *testing.T) {
	ws := newWorks(t, func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		panic("index out of range")
	})
	r, ready := ws.get(context.Background(), never, "measure", nil)
	var p *panicError
	if !ready || !errors.As(r.err, &p) || p.value != "index out of range" {
		t.Fatalf("got %v, ready %v", r.err, ready)
	}
}

// waitFor waits until cond, read under the keeper's lock, holds.
func (ws *works) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		ws.mu.Lock()
		ok, changed := cond(), ws.changed
		ws.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// waitEnded waits until n calculations have ended in all.
func (ws *works) waitEnded(t *testing.T, n int) {
	t.Helper()
	ws.waitFor(t, "calculations to end", func() bool { return ws.endedN >= n })
}

// waitWaiting waits until n calls wait in get.
func (ws *works) waitWaiting(t *testing.T, n int) {
	t.Helper()
	ws.waitFor(t, "calls to wait", func() bool { return ws.waiting >= n })
}

func (ws *works) kept() int {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return len(ws.all)
}

// A call cancelled when its result is there takes nothing, even when the result and the cancel came together.
func TestCancelledCallTakesNothingEvenWhenEnded(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	ws.get(context.Background(), expired(), "events", nil)
	g.finish(t, g.waitStarted(t), `{"n":1}`)
	ws.waitEnded(t, 1)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for range 50 {
		if _, ready := ws.get(cancelled, never, "events", nil); ready {
			t.Fatal("a cancelled call took the result")
		}
	}
	if r, ready := ws.get(context.Background(), never, "events", nil); !ready || string(r.answer) != `{"n":1}` {
		t.Fatalf("got %s, ready %v", r.answer, ready)
	}
}

// get waits for the result of tool with args and takes it, as a call does when the checkbox stays on.
func (ws *works) get(ctx context.Context, timeout <-chan time.Time, tool string, args json.RawMessage) (result, bool) {
	w, ready := ws.wait(ctx, timeout, tool, args)
	if !ready {
		return result{}, false
	}
	return ws.take(w), true
}
