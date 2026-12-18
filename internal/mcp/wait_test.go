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

func TestCancelledCallsResultIsDropped(t *testing.T) {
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
	if n := ws.kept(); n != 0 {
		t.Fatalf("%d kept: the result of a cancelled call was kept", n)
	}
	// the next call is not a repeat of one told "still calculating": it calculates again
	go ws.get(context.Background(), expired(), "events", nil)
	g.waitStarted(t)
	if g.calls.Load() != 2 {
		t.Fatalf("calculated %d times, want a new calculation", g.calls.Load())
	}
}

// list_runs, cancelled, then asked again: the second gets a new list, which holds a run saved in between.
func TestListRunsAfterACancelListsAgain(t *testing.T) {
	saved := []string{"a.acrdrive"}
	var mu sync.Mutex
	var calls atomic.Int32
	ws := newWorks(t, func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		calls.Add(1)
		mu.Lock()
		defer mu.Unlock()
		b, _ := json.Marshal(saved)
		return b, nil
	})
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ready := ws.get(cancelled, never, "list_runs", nil); ready {
		t.Fatal("a cancelled call says ready")
	}
	ws.waitEnded(t, 1)
	mu.Lock()
	saved = append(saved, "b.acrdrive")
	mu.Unlock()
	r, ready := ws.get(context.Background(), never, "list_runs", nil)
	if !ready || string(r.answer) != `["a.acrdrive","b.acrdrive"]` || calls.Load() != 2 {
		t.Fatalf("got %s, ready %v, %d calculations", r.answer, ready, calls.Load())
	}
}

// list_runs told "still calculating" gets the kept list when it asks again, as every tool does.
func TestListRunsToldStillTakesTheKeptList(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	if _, ready := ws.get(context.Background(), expired(), "list_runs", nil); ready {
		t.Fatal("ready before the calculation ended")
	}
	g.finish(t, g.waitStarted(t), `{"runs":[]}`)
	ws.waitEnded(t, 1)
	r, ready := ws.get(context.Background(), never, "list_runs", nil)
	if !ready || string(r.answer) != `{"runs":[]}` || g.calls.Load() != 1 {
		t.Fatalf("got %s, ready %v, %d calculations", r.answer, ready, g.calls.Load())
	}
}

// A call that comes while the calculation of a cancelled call still runs joins it, as before.
func TestJoinTheCalculationOfACancelledCall(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ready := ws.get(cancelled, never, "corners", nil); ready {
		t.Fatal("a cancelled call says ready")
	}
	key := g.waitStarted(t)
	out := make(chan result, 1)
	go func() {
		r, _ := ws.get(context.Background(), never, "corners", nil)
		out <- r
	}()
	ws.waitWaiting(t, 1)
	g.finish(t, key, `{"c":2}`)
	if r := <-out; string(r.answer) != `{"c":2}` || g.calls.Load() != 1 {
		t.Fatalf("got %s, %d calculations", r.answer, g.calls.Load())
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
	w, got := ws.wait(ctx, timeout, tool, args)
	if got != ready {
		return result{}, false
	}
	return ws.take(w), true
}

// wantedGate is a gate that keeps the Wanted check of each calculation it starts, by key.
type wantedGate struct {
	*gate
	mu     sync.Mutex
	wanted map[string]func() bool
}

func newWantedGate(t *testing.T) *wantedGate {
	return &wantedGate{gate: newGate(t), wanted: map[string]func() bool{}}
}

func (g *wantedGate) run(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error) {
	g.mu.Lock()
	g.wanted[tool+" "+string(args)] = Wanted(ctx)
	g.mu.Unlock()
	return g.gate.run(ctx, tool, args)
}

func (g *wantedGate) of(t *testing.T, key string) func() bool {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.wanted[key]
	if f == nil {
		t.Fatalf("no Wanted check for %s", key)
	}
	return f
}

// soon waits until f gives want.
func soon(t *testing.T, what string, f func() bool, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%s: still %v", what, !want)
		}
		time.Sleep(time.Millisecond)
	}
}

// A calculation is wanted while a call waits for it and the MCP is on: not after its only call was cancelled, nor after
// it was answered "Still calculating" until a repeat joins it.
func TestWantedWhileACallWaitsAndTheMCPIsOn(t *testing.T) {
	g := newWantedGate(t)
	ws := newWorks(t, g.run)
	var on atomic.Bool
	on.Store(true)
	ws.enabled = on.Load

	if Wanted(context.Background()) != nil {
		t.Fatal("a context without a calculation has a Wanted check")
	}

	// a call that waits, then is cancelled
	ctx, cancel := context.WithCancel(context.Background())
	go ws.get(ctx, never, "save_setup", json.RawMessage(`{"n":1}`))
	key := g.waitStarted(t)
	wanted := g.of(t, key)
	ws.waitWaiting(t, 1)
	if !wanted() {
		t.Fatal("not wanted while its call waits")
	}
	on.Store(false)
	if wanted() {
		t.Fatal("wanted while the MCP is off")
	}
	on.Store(true)
	cancel()
	soon(t, "after the cancel", wanted, false)
	g.finish(t, key, `{"saved":1}`)
	ws.waitEnded(t, 1)

	// "Still calculating", then a repeat that joins
	args := json.RawMessage(`{"n":2}`)
	if _, ready := ws.get(context.Background(), expired(), "save_setup", args); ready {
		t.Fatal("ready at once")
	}
	key = g.waitStarted(t)
	wanted = g.of(t, key)
	if wanted() {
		t.Fatal("wanted after the call was answered Still calculating")
	}
	got := make(chan result, 1)
	go func() { r, _ := ws.get(context.Background(), never, "save_setup", args); got <- r }()
	soon(t, "after a repeat joined", wanted, true)
	g.finish(t, key, `{"saved":2}`)
	if r := <-got; string(r.answer) != `{"saved":2}` {
		t.Fatalf("the repeat got %s", r.answer)
	}
}

// A write that went through drops the results kept for other calls, which may hold what the write changed; a refused
// write drops nothing.
func TestAWriteDropsKeptResults(t *testing.T) {
	g := newGate(t)
	ws := newWorks(t, g.run)
	ws.writes = func(tool string) bool { return tool == "save_setup" }
	keep := func(tool, args string) {
		t.Helper()
		if _, ready := ws.get(context.Background(), expired(), tool, json.RawMessage(args)); ready {
			t.Fatal("ready at once")
		}
	}
	keep("setup", `{"car":"x"}`)
	g.finish(t, g.waitStarted(t), `{"setups":["old"]}`)
	ws.waitEnded(t, 1)
	if ws.kept() != 1 {
		t.Fatalf("%d kept", ws.kept())
	}
	// refused: kept stays
	keep("save_setup", `{"n":1}`)
	g.finish(t, g.waitStarted(t), `{"error":"name-taken","message":"no"}`)
	ws.waitEnded(t, 2)
	if ws.kept() != 2 {
		t.Fatalf("%d kept after a refused write, want 2", ws.kept())
	}
	// written: every other ended result goes; its own is kept for its call
	keep("save_setup", `{"n":2}`)
	g.finish(t, g.waitStarted(t), `{"saved":{}}`)
	ws.waitEnded(t, 3)
	if ws.kept() != 1 {
		t.Fatalf("%d kept after a write, want only the write's own", ws.kept())
	}
	if r, ready := ws.get(context.Background(), never, "save_setup", json.RawMessage(`{"n":2}`)); !ready || string(r.answer) != `{"saved":{}}` {
		t.Fatalf("the write's own result: %s %v", r.answer, ready)
	}
}
