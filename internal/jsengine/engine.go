// Package jsengine runs the site's JavaScript modules in the app: QuickJS (modernc.org/quickjs, pure Go) with the
// modules loaded from an fs.FS as they are, plus what polyfill.js adds. One goroutine owns the VM; calls from other
// goroutines queue for it.
package jsengine

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"modernc.org/quickjs"
)

//go:embed polyfill.js
var polyfillJS string

//go:embed bridge.js
var bridgeJS string

// ErrClosed is the error of every call after Close, or after a panic in the engine closed it.
var ErrClosed = errors.New("jsengine: the engine is closed")

// Error is a JavaScript exception: the error's name ("TypeError", or a class's own such as "RunFileError"), its
// message, its code property ("" when it has none) and its stack. A host function can return one to throw it with
// that name and code.
type Error struct {
	Name, Message, Code, Stack string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s (%s): %s", e.Name, e.Code, e.Message)
	}
	return e.Name + ": " + e.Message
}

// HostFunc is a Go function the modules call as host.<name>(...): its arguments are JSON values; its result is
// Bytes or []byte (a Uint8Array), a string (text), json.RawMessage, nil (null) or anything encoding/json takes; an error is
// thrown in JavaScript (an *Error with its name and code), and so is a panic.
//
// It runs on the goroutine that owns the VM, while the JavaScript that called it waits. It must return promptly and
// must not call the Engine (Call, Load, Host or Close): those would wait for the call it is part of, and Close too
// waits for it to return.
type HostFunc func(args []json.RawMessage) (any, error)

// Engine is a JavaScript engine with the modules of one fs.FS. Its methods may be called from any goroutine.
//
// A call cancelled while it runs is interrupted wherever its JavaScript is. That can leave a module's own state half
// written, and promise jobs queued, so the engine then starts again from a new VM: the modules loaded so far are
// loaded again and the host functions given again. The same happens after a call that met promise jobs that never end
// (a stuck call). Whatever the modules kept in memory is gone after a cancelled or a stuck call.
type Engine struct {
	files       fs.FS
	memoryLimit int64 // bytes the JavaScript of a VM may use; 0: no limit
	reqs        chan *request
	quit        chan struct{} // closed by Close
	done        chan struct{} // closed when the owner goroutine has closed the VM

	mu       sync.Mutex  // guards vm (written by the owner), current, closing and failure
	vm       *quickjs.VM // used by the owner; Interrupt from others
	current  *request    // the request running now
	closing  bool
	failure  error // why the engine closed itself (a panic), or nil
	quitOnce sync.Once

	// owned by the goroutine that owns the VM
	hosts  map[string]HostFunc
	loaded []loadedModule // in the order of Load, to load again in a new VM
	slots  map[int]slot
	nextID int
}

type loadedModule struct{ name, module string }

type request struct {
	ctx   context.Context
	run   func(vm *quickjs.VM) (json.RawMessage, error)
	state atomic.Int32 // waiting, running or givenUp
	res   chan result  // one result, buffered
	ended chan struct{}
}

const (
	waiting = iota
	running
	givenUp
)

type result struct {
	v   json.RawMessage
	err error
}

// Option sets up an engine in New.
type Option func(*Engine)

// MemoryLimit limits the memory the JavaScript of each of the engine's VMs may use, in bytes (QuickJS's own count,
// without the Go side's). JavaScript that needs more gets an InternalError "out of memory" (IsOutOfMemory); a VM that
// still holds the memory then refuses even small calls, so the caller should close the engine.
func MemoryLimit(bytes int64) Option { return func(e *Engine) { e.memoryLimit = bytes } }

// IsOutOfMemory tells whether err is JavaScript's "out of memory", as QuickJS throws it when the limit is reached.
func IsOutOfMemory(err error) bool {
	var je *Error
	return errors.As(err, &je) && je.Name == "InternalError" && je.Message == "out of memory"
}

// New starts an engine whose modules come from files (names as "js/setups/runfile.js").
func New(files fs.FS, opts ...Option) (*Engine, error) {
	e := &Engine{
		files: files,
		reqs:  make(chan *request),
		quit:  make(chan struct{}),
		done:  make(chan struct{}),
		hosts: map[string]HostFunc{},
		slots: map[int]slot{},
	}
	for _, o := range opts {
		o(e)
	}
	vm, err := e.newVM()
	if err != nil {
		return nil, err
	}
	e.vm = vm
	go e.own()
	return e, nil
}

// own is the goroutine that owns the VM: it runs the requests one at a time, and closes the VM at the end.
func (e *Engine) own() {
	defer func() {
		e.mu.Lock()
		e.closing = true
		vm := e.vm
		e.mu.Unlock()
		closeVM(vm)
		close(e.done)
	}()
	for {
		select {
		case <-e.quit:
			return
		case r := <-e.reqs:
			if !e.serve(r) {
				return
			}
		}
	}
}

func closeVM(vm *quickjs.VM) {
	defer func() { recover() }() // a VM that a panic abandoned can only leak its memory
	vm.Close()
}

// newVM makes a VM with the module loader, the bridge's Go functions, polyfill.js and bridge.js.
func (e *Engine) newVM() (vm *quickjs.VM, err error) {
	vm, err = quickjs.NewVM()
	if err != nil {
		return nil, fmt.Errorf("jsengine: %w", err)
	}
	defer func() {
		if err != nil {
			closeVM(vm)
			vm = nil
		}
	}()
	if e.memoryLimit > 0 {
		vm.SetMemoryLimit(uintptr(e.memoryLimit))
	}
	vm.SetModuleLoader(e.loadModule, normalize)
	for name, f := range map[string]quickjs.HostFunc{
		"__jsengine_slot":  e.slotHead,
		"__jsengine_piece": e.slotPiece,
		"__jsengine_host":  e.callHost,
	} {
		if err := vm.RegisterHostFunc(name, f); err != nil {
			return nil, fmt.Errorf("jsengine: %w", err)
		}
	}
	for _, src := range []string{polyfillJS, bridgeJS} {
		if _, err := vm.Eval(src, quickjs.EvalGlobal); err != nil {
			return nil, fmt.Errorf("jsengine: %w", jsError(err))
		}
	}
	return vm, nil
}

// restart puts a new VM in place of the one a cancelled call was interrupted in, with the same modules and host
// functions.
func (e *Engine) restart() error {
	vm, err := e.newVM()
	if err != nil {
		return err
	}
	// the host functions first: a module may call them at its top level
	for name := range e.hosts {
		if _, err := vm.Call("__jsengine.defineHost", name); err != nil {
			closeVM(vm)
			return fmt.Errorf("jsengine: %w", jsError(err))
		}
	}
	for _, m := range e.loaded {
		if err := importModule(vm, m.name, m.module); err != nil {
			closeVM(vm)
			return err
		}
	}
	e.mu.Lock()
	old := e.vm
	e.vm = vm
	e.mu.Unlock()
	closeVM(old)
	return nil
}

// serve runs r and gives its result. It reports false when the engine must stop: a panic, or runtime.Goexit, went
// through it.
func (e *Engine) serve(r *request) (goOn bool) {
	defer close(r.ended)
	if !r.state.CompareAndSwap(waiting, running) {
		return true // the caller gave up while it waited
	}
	e.mu.Lock()
	if e.closing {
		e.mu.Unlock()
		r.res <- result{err: ErrClosed}
		return true
	}
	e.current = r
	e.mu.Unlock()

	finished := false
	defer func() {
		e.mu.Lock()
		e.current = nil
		e.mu.Unlock()
		clear(e.slots)
		if finished {
			return
		}
		p := recover()
		err := fmt.Errorf("jsengine: the engine failed and is closed: %v", p)
		if p == nil {
			err = errors.New("jsengine: the engine's goroutine ended, and the engine is closed")
		}
		e.fail(err)
		r.res <- result{err: err}
		goOn = false
	}()
	v, err := r.run(e.vm)
	cancelled := err != nil && r.ctx.Err() != nil
	e.mu.Lock()
	e.current = nil // no interrupt meant for r reaches what follows
	closing := e.closing
	e.mu.Unlock()
	switch {
	case closing && err != nil:
		err = ErrClosed
	case cancelled || errors.As(err, new(*stuckError)):
		var stuck *stuckError
		if errors.As(err, &stuck) {
			err = stuck.err
		}
		if cancelled {
			err = r.ctx.Err()
		}
		if rerr := e.restart(); rerr != nil {
			rerr = fmt.Errorf("jsengine: the engine could not start again after a cancelled or stuck call, and is closed: %w", rerr)
			e.fail(rerr)
			finished = true
			r.res <- result{err: err}
			return false
		}
	}
	finished = true
	r.res <- result{v, err}
	return true
}

func (e *Engine) fail(err error) {
	e.mu.Lock()
	e.closing = true
	e.failure = err
	e.mu.Unlock()
}

// exec runs f on the goroutine that owns the VM. A ctx that ends while the request waits gives up the request; one
// that ends while it runs interrupts the JavaScript. Either way exec returns ctx.Err() at once.
func (e *Engine) exec(ctx context.Context, f func(vm *quickjs.VM) (json.RawMessage, error)) (json.RawMessage, error) {
	if err := e.closedErr(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r := &request{ctx: ctx, run: f, res: make(chan result, 1), ended: make(chan struct{})}
	select {
	case e.reqs <- r:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.quit:
		return nil, e.closedErr()
	case <-e.done:
		return nil, e.closedErr()
	}
	select {
	case res := <-r.res:
		return res.v, res.err
	case <-ctx.Done():
		if !r.state.CompareAndSwap(waiting, givenUp) {
			go e.interrupt(r)
		}
		return nil, ctx.Err()
	}
}

// interrupt interrupts r until it has ended. The engine clears a pending interrupt each time Go calls into
// JavaScript, and a request can call into it several times, so once is not enough. The mutex makes sure that no
// interrupt meant for r reaches what runs after it.
func (e *Engine) interrupt(r *request) {
	t := time.NewTicker(5 * time.Millisecond)
	defer t.Stop()
	for {
		e.mu.Lock()
		if e.current == r {
			e.vm.Interrupt()
		}
		e.mu.Unlock()
		select {
		case <-r.ended:
			return
		case <-t.C:
		}
	}
}

func (e *Engine) closedErr() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failure != nil {
		return fmt.Errorf("%w: %v", ErrClosed, e.failure)
	}
	if e.closing {
		return ErrClosed
	}
	return nil
}

// Close ends a running call, refuses the calls that wait, and frees the engine.
func (e *Engine) Close() error {
	e.mu.Lock()
	e.closing = true
	r := e.current
	e.mu.Unlock()
	e.quitOnce.Do(func() { close(e.quit) })
	if r != nil {
		go e.interrupt(r)
	}
	<-e.done
	return nil
}

// Load imports the module and keeps its exports under name, for Call. A module that does not load, or whose
// top-level await fails, is an error.
func (e *Engine) Load(name, module string) error {
	_, err := e.exec(context.Background(), func(vm *quickjs.VM) (json.RawMessage, error) {
		if err := importModule(vm, name, module); err != nil {
			return nil, err
		}
		e.loaded = append(e.loaded, loadedModule{name, module})
		return nil, nil
	})
	return err
}

// importModule imports module in vm, runs the promise jobs until the import is done, and keeps the exports as name.
func importModule(vm *quickjs.VM, name, module string) error {
	if _, err := vm.Call("__jsengine.load", name, module); err != nil {
		return jsError(err)
	}
	for {
		r, err := vm.Call("__jsengine.loaded", name)
		if err != nil {
			return jsError(err)
		}
		if s, _ := r.(string); s != "p" {
			if _, err := answer(r); err != nil {
				return fmt.Errorf("jsengine: %s did not load: %w", module, err)
			}
			return nil
		}
		n, err := vm.ExecutePendingJobs()
		if err != nil {
			return drainError(n, err)
		}
		if n == 0 {
			return fmt.Errorf("jsengine: %s did not finish loading: its top-level await never ended", module)
		}
	}
}

// Call calls the exported function fn of the module loaded as name. args are JSON values (json.RawMessage, or
// anything encoding/json takes) or Bytes ([]byte too); the result is the function's result as JSON (a promise is
// waited for). An exception becomes an *Error with the JavaScript error's name, message and code.
func (e *Engine) Call(ctx context.Context, name, fn string, args ...any) (json.RawMessage, error) {
	slots := make([]slot, len(args))
	for i, a := range args {
		s, err := newSlot(a)
		if err != nil {
			return nil, err
		}
		slots[i] = s
	}
	return e.exec(ctx, func(vm *quickjs.VM) (json.RawMessage, error) {
		first := e.nextID
		for _, s := range slots {
			e.slots[e.nextID] = s
			e.nextID++
		}
		id := e.nextID
		e.nextID++
		r, err := vm.Call("__jsengine.call", id, name, fn, first, len(slots))
		if err != nil {
			return nil, jsError(err)
		}
		for {
			if s, _ := r.(string); s != "p" {
				return answer(r)
			}
			n, err := vm.ExecutePendingJobs()
			if err != nil {
				return nil, drainError(n, err)
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if r, err = vm.Call("__jsengine.result", id); err != nil {
				return nil, jsError(err)
			}
			if s, _ := r.(string); s == "p" && n == 0 {
				vm.Call("__jsengine.forget", id)
				return nil, fmt.Errorf("jsengine: %s never settled its promise", fn)
			}
		}
	})
}

// Host gives the modules a function they call as host.<name>(...).
func (e *Engine) Host(name string, f HostFunc) error {
	if name == "" || f == nil {
		return errors.New("jsengine: a host function needs a name and a function")
	}
	_, err := e.exec(context.Background(), func(vm *quickjs.VM) (json.RawMessage, error) {
		if _, err := vm.Call("__jsengine.defineHost", name); err != nil {
			return nil, jsError(err)
		}
		e.hosts[name] = f
		return nil, nil
	})
	return err
}

// answer reads what bridge.js gives back: 'r' + JSON, or 'e' + an error.
func answer(r any) (json.RawMessage, error) {
	s, ok := r.(string)
	if !ok || s == "" {
		return nil, fmt.Errorf("jsengine: the bridge gave %T", r)
	}
	switch s[0] {
	case 'r':
		return json.RawMessage(s[1:]), nil
	case 'e':
		var je Error
		if err := json.Unmarshal([]byte(s[1:]), &je); err != nil {
			return nil, fmt.Errorf("jsengine: an error the bridge gave: %w", err)
		}
		return nil, &je
	}
	return nil, fmt.Errorf("jsengine: the bridge gave %.20q", s)
}

// stuckError is an error after which the VM cannot be used: its promise jobs never end. serve gives the error to the
// call that met it and starts the engine again, as after a cancelled call.
type stuckError struct{ err error }

func (e *stuckError) Error() string { return e.err.Error() }
func (e *stuckError) Unwrap() error { return e.err }

// maxDrainJobs is how many jobs ExecutePendingJobs runs at most in one drain (the wrapper's own limit).
const maxDrainJobs = 1 << 20

// drainError is the error of ExecutePendingJobs, which ran n jobs: a JavaScript exception, an interrupt, or the
// wrapper's "aborted draining after 1048576 pending jobs" (an error that is not JavaScript's) when jobs keep making new
// ones. Such jobs were left by an earlier call and would stop every later drain, so the VM is stuck. A drain that ran
// the limit of jobs is stuck too when one of its jobs threw: the wrapper then gives that job's error instead.
func drainError(n int, err error) error {
	var qe *quickjs.Error
	if n < maxDrainJobs && errors.As(err, &qe) {
		return jsError(err)
	}
	return &stuckError{jsError(err)}
}

// jsError makes an error of the engine into an *Error.
func jsError(err error) error {
	var qe *quickjs.Error
	if errors.As(err, &qe) {
		return &Error{Name: qe.Name, Message: qe.Message, Stack: qe.Stack}
	}
	return err
}

// the Go functions bridge.js calls

func intArg(args []any, i int) (int, error) {
	if i >= len(args) {
		return 0, errors.New("jsengine: an argument is missing")
	}
	switch x := args[i].(type) {
	case int:
		return x, nil
	case float64:
		return int(x), nil
	}
	return 0, fmt.Errorf("jsengine: argument %d is %T", i, args[i])
}

func (e *Engine) slotHead(args []any) (any, error) {
	id, err := intArg(args, 0)
	if err != nil {
		return nil, err
	}
	s, ok := e.slots[id]
	if !ok {
		return nil, fmt.Errorf("jsengine: no value %d", id)
	}
	if s.bytes == nil {
		delete(e.slots, id)
	}
	return s.head, nil
}

func (e *Engine) slotPiece(args []any) (any, error) {
	id, err := intArg(args, 0)
	if err != nil {
		return nil, err
	}
	at, err := intArg(args, 1)
	if err != nil {
		return nil, err
	}
	s, ok := e.slots[id]
	if !ok {
		return nil, fmt.Errorf("jsengine: no value %d", id)
	}
	p, err := s.piece(at)
	if at+pieceBytes >= len(s.bytes) {
		delete(e.slots, id)
	}
	return p, err
}

// callHost calls the host function args[0] with the JSON array args[1]. It gives 's' + the id of the result's slot,
// or 'e' + the error as JSON.
func (e *Engine) callHost(args []any) (any, error) {
	if len(args) != 2 {
		return nil, errors.New("jsengine: a host call needs a name and its arguments")
	}
	name, _ := args[0].(string)
	argsJSON, _ := args[1].(string)
	v, err := func() (v any, err error) {
		f := e.hosts[name]
		if f == nil {
			return nil, fmt.Errorf("jsengine: no host function %s", name)
		}
		var list []json.RawMessage
		if err := json.Unmarshal([]byte(argsJSON), &list); err != nil {
			return nil, fmt.Errorf("jsengine: the arguments of host.%s: %w", name, err)
		}
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("host.%s failed: %v", name, p)
			}
		}()
		return f(list)
	}()
	var s slot
	if err == nil {
		s, err = newSlot(v)
	}
	if err != nil {
		var je *Error
		if !errors.As(err, &je) {
			je = &Error{Message: err.Error()}
		}
		name := je.Name
		if name == "" {
			name = "Error"
		}
		b, _ := json.Marshal(map[string]string{"name": name, "message": je.Message, "code": je.Code})
		return "e" + string(b), nil
	}
	id := e.nextID
	e.nextID++
	e.slots[id] = s
	return "s" + strconv.Itoa(id), nil
}

// the module loader: names are paths in files, from its root

// normalize resolves an import from the module base: "./x.js" and "../x.js" from base's folder, any other name from
// the root of files. A name that would leave files, or that no fs.FS can open, is refused.
func normalize(_ *quickjs.VM, base, name string) (string, error) {
	full := name
	if strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
		full = path.Join(path.Dir(base), name)
	}
	if !fs.ValidPath(full) || full == "." || strings.ContainsAny(full, `\:`) {
		return "", fmt.Errorf("%q is not a module of the site", name)
	}
	return full, nil
}

func (e *Engine) loadModule(_ *quickjs.VM, name string) (string, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
		return "", fmt.Errorf("%q is not a module of the site", name)
	}
	b, err := fs.ReadFile(e.files, name)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return string(b), nil
}
