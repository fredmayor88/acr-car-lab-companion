package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"
)

// result is what a calculation gave: the analysis's answer, or a Go error.
type result struct {
	answer json.RawMessage
	err    error
}

// panicError is a panic inside the analysis, turned into an error, with the stack where it happened.
type panicError struct {
	value any
	stack []byte
}

func (e *panicError) Error() string { return fmt.Sprintf("panic: %v", e.value) }

// Unwrap gives the value when it is an error.
func (e *panicError) Unwrap() error {
	err, _ := e.value.(error)
	return err
}

// works keeps the calculations the calls started. A calculation goes on when its call stops waiting for it; the next
// call with the same tool and arguments joins it while it runs. A result is given once (to every call waiting at that
// moment), then forgotten. An ended result nobody waits for is kept only when a call was told to come back for it
// (promised): then the repeated call takes it; one nobody takes is forgotten after keep. The result of a calculation
// whose calls all gave up is forgotten when it ends. At most max calculations are kept, running or ended.
type works struct {
	ctx   context.Context // the server's: only its end cancels a calculation
	run   func(ctx context.Context, tool string, args json.RawMessage) (json.RawMessage, error)
	ended func(tool string, args json.RawMessage, took time.Duration, r result) // for the log; may be nil
	keep  time.Duration
	max   int
	// enabled is the MCP's switch, asked by a calculation's Wanted check; nil: on. writes tells a tool that writes:
	// when one of its calculations ends with an answer that is not a refusal, the results kept for other calls are
	// dropped, as they may hold what it changed. nil: none writes.
	enabled func() bool
	writes  func(tool string) bool

	mu    sync.Mutex
	all   map[string]*work
	seq   uint64        // counts the calculations that ended, for their order
	freed chan struct{} // closed and replaced when a calculation ends or is forgotten: a place may be free
	// for the tests
	changed chan struct{} // closed and replaced at every change below or above
	waiting int           // calls waiting in wait
	endedN  int           // calculations ended in all
}

type work struct {
	key      string
	done     chan struct{} // closed when r is set
	r        result
	seq      uint64      // set when it ends
	forget   *time.Timer // set when it ends
	waiters  int         // calls waiting for it in await
	promised bool        // a call was told to come back for the result: keep it when it ends
}

// outcome is how a call's wait ended.
type outcome int

const (
	gaveUp outcome = iota // the call's ctx ended: it takes nothing, and the client ignores its answer
	later                 // the timeout came first: the call answers "still calculating", and the result is kept for it
	ready                 // the result is there: take gives it
)

func newWorkKeeper(ctx context.Context, run func(context.Context, string, json.RawMessage) (json.RawMessage, error),
	ended func(string, json.RawMessage, time.Duration, result)) *works {
	return &works{ctx: ctx, run: run, ended: ended, keep: 10 * time.Minute, max: 8,
		all: map[string]*work{}, freed: make(chan struct{}), changed: make(chan struct{})}
}

// wait waits for the calculation of tool with args, started now, joined, or kept from before. When timeout comes
// first the outcome is later, when ctx ends first gaveUp; the calculation goes on either way. A ready one is still
// kept: take gives it.
func (ws *works) wait(ctx context.Context, timeout <-chan time.Time, tool string, args json.RawMessage) (*work, outcome) {
	key := keyOf(tool, args)
	ws.mu.Lock()
	for {
		w := ws.all[key]
		if w == nil && len(ws.all) >= ws.max {
			ws.forgetOldestEnded()
		}
		if w == nil && len(ws.all) < ws.max {
			w = ws.start(key, tool, args)
		}
		if w != nil {
			ws.mu.Unlock()
			return ws.await(ctx, timeout, w)
		}
		// every place holds a calculation that still runs: wait for one to end
		freed := ws.freed
		ws.waiting++
		ws.note(false)
		ws.mu.Unlock()
		select {
		case <-freed:
		case <-timeout:
			ws.stopWaiting()
			return nil, later // nothing started: the repeated call starts it
		case <-ctx.Done():
			ws.stopWaiting()
			return nil, gaveUp
		}
		ws.mu.Lock()
		ws.waiting--
	}
}

func (ws *works) stopWaiting() {
	ws.mu.Lock()
	ws.waiting--
	ws.mu.Unlock()
}

// await waits for w.
func (ws *works) await(ctx context.Context, timeout <-chan time.Time, w *work) (*work, outcome) {
	ws.mu.Lock()
	ws.waiting++
	w.waiters++
	ws.note(false)
	ws.mu.Unlock()
	select {
	case <-w.done:
	case <-timeout:
	case <-ctx.Done():
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	ws.waiting--
	w.waiters--
	switch {
	// ctx is asked again: when the result and the cancel came together, select may have picked the result
	case ctx.Err() != nil:
		// a call given up on takes nothing: the client ignores its answer. Nor does it keep the result for later.
		if isClosed(w.done) && !w.promised && w.waiters == 0 && ws.all[w.key] == w {
			ws.drop(w)
		}
		return w, gaveUp
	case !isClosed(w.done):
		w.promised = true
		return w, later
	}
	return w, ready
}

// promise keeps the result of w, which ended, for a later call: as when that call was told "still calculating".
func (ws *works) promise(w *work) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	w.promised = true
}

// take gives the result of w, which ended, and forgets it: a result is given once.
func (ws *works) take(w *work) result {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.all[w.key] == w {
		ws.drop(w)
	}
	return w.r
}

// start runs a new calculation. ws.mu is held.
func (ws *works) start(key, tool string, args json.RawMessage) *work {
	w := &work{key: key, done: make(chan struct{})}
	ws.all[key] = w
	go func() {
		began := time.Now()
		r := ws.safeRun(context.WithValue(ws.ctx, wantedKey{}, func() bool { return ws.wanted(w) }), tool, args)
		took := time.Since(began)
		ws.finish(w, tool, r)
		if ws.ended != nil {
			ws.ended(tool, args, took, r)
		}
	}()
	return w
}

// finish keeps the result of w for the calls waiting and a promised one, and starts the clock that forgets it. With
// neither it is forgotten at once: a call whose question was given up on must not answer a later one, which may
// need newer data (a run saved since).
func (ws *works) finish(w *work, tool string, r result) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	w.r = r
	if ws.writes != nil && ws.writes(tool) && r.err == nil && !isErrorAnswer(r.answer) {
		ws.dropEndedBut(w)
	}
	ws.seq++
	w.seq = ws.seq
	ws.endedN++
	if !w.promised && w.waiters == 0 {
		if ws.all[w.key] == w {
			ws.drop(w)
		}
		close(w.done)
		ws.note(true)
		return
	}
	w.forget = time.AfterFunc(ws.keep, func() {
		ws.mu.Lock()
		defer ws.mu.Unlock()
		if ws.all[w.key] == w {
			ws.drop(w)
		}
	})
	close(w.done)
	ws.note(true)
}

// safeRun runs the calculation; a panic becomes a *panicError.
func (ws *works) safeRun(ctx context.Context, tool string, args json.RawMessage) (r result) {
	defer func() {
		if v := recover(); v != nil {
			r = result{err: &panicError{value: v, stack: debug.Stack()}}
		}
	}()
	answer, err := ws.run(ctx, tool, args)
	if err == nil && len(bytes.TrimSpace(answer)) == 0 {
		err = errors.New("the analysis gave no answer")
	}
	return result{answer: answer, err: err}
}

// forgetOldestEnded forgets the result that ended first, if any. ws.mu is held. A known limit: a new calculation
// that needs a place throws away a finished result nobody took yet. The real engine does one calculation at a time,
// so eight kept ones are rare.
func (ws *works) forgetOldestEnded() {
	var oldest *work
	for _, w := range ws.all {
		if isClosed(w.done) && (oldest == nil || w.seq < oldest.seq) {
			oldest = w
		}
	}
	if oldest != nil {
		ws.drop(oldest)
	}
}

// drop forgets w. ws.mu is held.
func (ws *works) drop(w *work) {
	delete(ws.all, w.key)
	if w.forget != nil {
		w.forget.Stop()
	}
	ws.note(true)
}

// note wakes those waiting for a change; freed: a place may have become free. ws.mu is held.
func (ws *works) note(freed bool) {
	if freed {
		close(ws.freed)
		ws.freed = make(chan struct{})
	}
	close(ws.changed)
	ws.changed = make(chan struct{})
}

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// keyOf names a calculation: the tool and its arguments, written the same way whatever their key order and white
// space. No arguments are the same as {}.
func keyOf(tool string, args json.RawMessage) string {
	return tool + "\n" + string(normalJSON(args))
}

// normalJSON writes args with sorted keys and no white space, numbers as they were written. Arguments that are not
// JSON stay as they are.
func normalJSON(args json.RawMessage) json.RawMessage {
	args = bytes.TrimSpace(args)
	if len(args) == 0 {
		return json.RawMessage("{}")
	}
	d := json.NewDecoder(bytes.NewReader(args))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return args
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return args
	}
	return bytes.TrimSpace(b.Bytes())
}

// wantedKey is the key of a calculation's Wanted check in its context.
type wantedKey struct{}

// Wanted gives the check that a calculation started by the server carries in its context: true while a call waits for
// its answer and the MCP is on. It is false once its only call was cancelled, or was answered "Still calculating" and no
// repeated call has joined it yet, and while "Enable MCP" is off: then nobody would be told what it does. A tool that
// writes asks it at the moment of the write. nil for a context without one (a calculation started without the server).
func Wanted(ctx context.Context) func() bool {
	f, _ := ctx.Value(wantedKey{}).(func() bool)
	return f
}

// wanted is the Wanted check of w.
func (ws *works) wanted(w *work) bool {
	ws.mu.Lock()
	waited := w.waiters > 0 && !isClosed(w.done)
	ws.mu.Unlock()
	return waited && (ws.enabled == nil || ws.enabled())
}

// dropEndedBut forgets every ended result but w's that no call waits for. ws.mu is held.
func (ws *works) dropEndedBut(w *work) {
	for _, o := range ws.all {
		if o != w && isClosed(o.done) && o.waiters == 0 {
			ws.drop(o)
		}
	}
}
