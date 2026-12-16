package jsengine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/quickjs"
)

// the site's files, from the submodule
var siteDir = filepath.Join("..", "..", "site")

func siteFiles(t *testing.T) fs.FS {
	t.Helper()
	if _, err := os.Stat(filepath.Join(siteDir, "js", "setups", "runfile.js")); err != nil {
		t.Fatalf("the site is not checked out (git submodule update --init): %v", err)
	}
	return os.DirFS(siteDir)
}

// opened records the names the engine opened, to show that a refused name is never opened
type opened struct {
	fs.FS
	mu    sync.Mutex
	names []string
}

func (o *opened) Open(name string) (fs.File, error) {
	o.mu.Lock()
	o.names = append(o.names, name)
	o.mu.Unlock()
	return o.FS.Open(name)
}

// overlay serves test/ from testdata and every other name from the site
type overlay struct{ test, site fs.FS }

func (o overlay) Open(name string) (fs.File, error) {
	if strings.HasPrefix(name, "test/") {
		return o.test.Open(name)
	}
	return o.site.Open(name)
}

func start(t *testing.T, files fs.FS) *Engine {
	t.Helper()
	e, err := New(files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func load(t *testing.T, e *Engine, name, module string) {
	t.Helper()
	if err := e.Load(name, module); err != nil {
		t.Fatalf("Load %s: %v", module, err)
	}
}

func testEngine(t *testing.T) *Engine {
	e := start(t, os.DirFS("testdata"))
	load(t, e, "v", "js/values.js")
	return e
}

// guard is the time limit of a wait that only keeps a broken test from hanging: CI runs this package with -race on
// a slow machine
const guard = 2 * time.Minute

func within(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func call(t *testing.T, e *Engine, fn string, args ...any) json.RawMessage {
	t.Helper()
	r, err := e.Call(within(t, guard), "v", fn, args...)
	if err != nil {
		t.Fatalf("%s: %v", fn, err)
	}
	return r
}

// sameJSON reports whether a and b are the same JSON value
func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatalf("%s: %v", a, err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}

func TestValuesGoInAndComeOut(t *testing.T) {
	e := testEngine(t)
	for _, v := range []any{
		42, -1.5, 1e300, 0, true, false, nil,
		"héllo ñandú ü 日本 𝄞 \"quoted\" \\ \n tab\t",
		"",
		map[string]any{"a": []any{1, map[string]any{"b": nil, "c": "ü"}}, "d": map[string]any{}},
		[]any{},
		json.RawMessage(`{"raw":[1,2,{"x":null}],"s":"日本"}`),
	} {
		want, _ := json.Marshal(v)
		got := call(t, e, "echo", v)
		if !sameJSON(t, got, want) {
			t.Errorf("echo %s: got %s", want, got)
		}
	}
	if got := call(t, e, "echo", 1, "two", nil); !sameJSON(t, got, []byte(`[1,"two",null]`)) {
		t.Errorf("three arguments: %s", got)
	}
	if got := call(t, e, "nothing"); string(got) != "null" {
		t.Errorf("undefined: %s", got)
	}
	// a module that imports another one beside it
	if got := call(t, e, "double", 21); string(got) != "42" {
		t.Errorf("double: %s", got)
	}
}

func TestAnExceptionBecomesAnError(t *testing.T) {
	e := testEngine(t)
	ctx := within(t, guard)
	check := func(fn string, name, message, code string) {
		t.Helper()
		_, err := e.Call(ctx, "v", fn, "E42")
		var je *Error
		if !errors.As(err, &je) {
			t.Fatalf("%s: %T %v", fn, err, err)
		}
		if je.Name != name || je.Message != message || je.Code != code {
			t.Errorf("%s: %+v", fn, je)
		}
	}
	check("fail", "RangeError", "failed with E42", "E42")
	check("failCoded", "CodedError", "too short", "not-a-run")
	check("failPlain", "Error", "just text", "")
	check("cyclic", "TypeError", "circular reference", "")
	check("big", "TypeError", "Do not know how to serialize a BigInt", "")

	if _, err := e.Call(ctx, "v", "nope"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown function: %v", err)
	}
	if _, err := e.Call(ctx, "nothing loaded", "echo"); err == nil || !strings.Contains(err.Error(), "nothing loaded") {
		t.Errorf("unknown module: %v", err)
	}
	if _, err := e.Call(ctx, "v", "echo", func() {}); err == nil {
		t.Error("an argument JSON cannot hold was taken")
	}
	// the engine still works
	if got := call(t, e, "double", 2); string(got) != "4" {
		t.Errorf("after the errors: %s", got)
	}
}

func everyByte(n int) Bytes {
	b := make(Bytes, n)
	for i := range b {
		b[i] = byte(i*7 + i>>8 + i>>16)
	}
	return b
}

func checkBytesInfo(t *testing.T, got json.RawMessage, want []byte) {
	t.Helper()
	var info struct {
		Uint8, Own bool
		Length     int
		Base64     string
	}
	if err := json.Unmarshal(got, &info); err != nil {
		t.Fatal(err)
	}
	if !info.Uint8 || !info.Own || info.Length != len(want) {
		t.Fatalf("got %+v for %d bytes", info, len(want))
	}
	b, err := base64.StdEncoding.DecodeString(info.Base64)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, want) {
		t.Fatal("the bytes changed on the way")
	}
}

func TestBytesArriveUnchanged(t *testing.T) {
	e := testEngine(t)
	mb := everyByte(1 << 20)
	seen := map[byte]bool{}
	for _, c := range mb {
		seen[c] = true
	}
	if len(seen) != 256 {
		t.Fatalf("the test bytes hold %d byte values", len(seen))
	}
	checkBytesInfo(t, call(t, e, "bytesInfo", mb), mb)
	checkBytesInfo(t, call(t, e, "bytesInfo", Bytes{}), nil)
	// a plain []byte is bytes too, not base64 text
	checkBytesInfo(t, call(t, e, "bytesInfo", []byte(mb)), mb)
	checkBytesInfo(t, call(t, e, "bytesInfo", []byte(nil)), nil)

	// in many pieces, the last one shorter
	defer func(p int) { pieceBytes = p }(pieceBytes)
	pieceBytes = 3 * 1001
	checkBytesInfo(t, call(t, e, "bytesInfo", mb), mb)
	odd := everyByte(3*1001*5 + 2)
	checkBytesInfo(t, call(t, e, "bytesInfo", odd), odd)

	// bytes among other arguments
	if got := call(t, e, "bytesPair", Bytes{1, 2, 3}, "x", Bytes{9, 8}); string(got) != `[3,"x",2,1,8]` {
		t.Errorf("bytesPair: %s", got)
	}
}

func TestHostFunctions(t *testing.T) {
	e := testEngine(t)
	mb := everyByte(1 << 20)
	var gotArgs []json.RawMessage
	hosts := map[string]func([]json.RawMessage) (any, error){
		"text":       func([]json.RawMessage) (any, error) { return "héllo 日本", nil },
		"value":      func([]json.RawMessage) (any, error) { return map[string]any{"a": []int{1, 2}, "b": nil}, nil },
		"raw":        func([]json.RawMessage) (any, error) { return json.RawMessage(`{"raw":true}`), nil },
		"none":       func([]json.RawMessage) (any, error) { return nil, nil },
		"bytes":      func([]json.RawMessage) (any, error) { return mb, nil },
		"plainBytes": func([]json.RawMessage) (any, error) { return []byte(mb), nil },
		"args": func(a []json.RawMessage) (any, error) {
			gotArgs = a
			return len(a), nil
		},
		"fails": func([]json.RawMessage) (any, error) {
			return nil, &Error{Name: "HostError", Message: "no such run", Code: "no-run"}
		},
		"failsPlain": func([]json.RawMessage) (any, error) { return nil, errors.New("the disk said no") },
		"failsUnnamed": func([]json.RawMessage) (any, error) {
			return nil, fmt.Errorf("wrapped: %w", &Error{Message: "no name", Code: "c"})
		},
		"panics": func([]json.RawMessage) (any, error) { panic("host bug") },
	}
	for name, f := range hosts {
		if err := e.Host(name, f); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{
		"text":  `{"value":"héllo 日本"}`,
		"value": `{"value":{"a":[1,2],"b":null}}`,
		"raw":   `{"value":{"raw":true}}`,
		"none":  `{"value":null}`,
	} {
		if got := call(t, e, "useHost", name); !sameJSON(t, got, []byte(want)) {
			t.Errorf("%s: %s", name, got)
		}
	}
	var r struct{ Bytes json.RawMessage }
	for _, name := range []string{"bytes", "plainBytes"} {
		r.Bytes = nil
		if err := json.Unmarshal(call(t, e, "useHost", name), &r); err != nil {
			t.Fatal(err)
		}
		checkBytesInfo(t, r.Bytes, mb)
	}

	if got := call(t, e, "useHost", "args", 1, "ü", nil, map[string]any{"x": []any{true}}); string(got) != `{"value":4}` {
		t.Errorf("args: %s", got)
	}
	want := []string{`1`, `"ü"`, `null`, `{"x":[true]}`}
	if len(gotArgs) != len(want) {
		t.Fatalf("args: %s", gotArgs)
	}
	for i := range want {
		if !sameJSON(t, gotArgs[i], []byte(want[i])) {
			t.Errorf("arg %d: %s", i, gotArgs[i])
		}
	}

	for name, want := range map[string]string{
		"fails":        `{"name":"HostError","message":"no such run","code":"no-run","isError":true}`,
		"failsPlain":   `{"name":"Error","message":"the disk said no","code":null,"isError":true}`,
		"failsUnnamed": `{"name":"Error","message":"no name","code":"c","isError":true}`,
	} {
		if got := call(t, e, "hostError", name); !sameJSON(t, got, []byte(want)) {
			t.Errorf("%s: %s", name, got)
		}
	}
	// a host function that panics fails its call, and the engine goes on
	_, err := e.Call(within(t, guard), "v", "useHost", "panics")
	if err == nil || !strings.Contains(err.Error(), "host bug") {
		t.Errorf("panics: %v", err)
	}
	if got := call(t, e, "unknownHost"); string(got) != `"undefined"` {
		t.Errorf("unknown host function: %s", got)
	}
	if err := e.Host("", hosts["text"]); err == nil {
		t.Error("a host function without a name")
	}
	if got := call(t, e, "double", 5); string(got) != "10" {
		t.Errorf("after the host calls: %s", got)
	}
}

// signals gives the test functions of values.js a host function `started`, which they call as they start
func signals(t *testing.T, e *Engine) <-chan struct{} {
	t.Helper()
	c := make(chan struct{}, 64)
	err := e.Host("started", func([]json.RawMessage) (any, error) {
		select {
		case c <- struct{}{}:
		default:
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// started waits until a test function has started
func waitStarted(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(guard):
		t.Fatal("the call did not start")
	}
}

// cancelRunning calls fn and cancels the call once it runs; it gives how long the call took after the cancel, and
// the call's error
func cancelRunning(t *testing.T, e *Engine, started <-chan struct{}, fn string, args ...any) (time.Duration, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelled := make(chan time.Time, 1)
	go func() {
		select {
		case <-started:
			time.Sleep(20 * time.Millisecond)
		case <-time.After(guard):
		}
		cancelled <- time.Now()
		cancel()
	}()
	_, err := e.Call(ctx, "v", fn, args...)
	return time.Since(<-cancelled), err
}

func TestACancelledRunningCallIsInterrupted(t *testing.T) {
	e := testEngine(t)
	started := signals(t, e)
	load(t, e, "text", "js/text.js")
	if err := e.Host("text", func([]json.RawMessage) (any, error) { return "from Go", nil }); err != nil {
		t.Fatal(err)
	}
	call(t, e, "bump")
	if got := call(t, e, "bump"); string(got) != "2" {
		t.Fatalf("bump: %s", got)
	}
	d, err := cancelRunning(t, e, started, "spin")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("spin: %v", err)
	}
	if d > 10*time.Second {
		t.Errorf("the cancelled call returned %v after the cancel", d)
	}
	if got := call(t, e, "double", 21); string(got) != "42" {
		t.Errorf("the next call: %s", got)
	}
	// the engine started again from new modules, with the same modules and host functions
	if got := call(t, e, "bump"); string(got) != "1" {
		t.Errorf("the module's state after a cancelled call: bump gave %s", got)
	}
	if got := call(t, e, "useHost", "text"); string(got) != `{"value":"from Go"}` {
		t.Errorf("a host function after a cancelled call: %s", got)
	}
	if got, err := e.Call(within(t, guard), "text", "checks"); err != nil || string(got) != "[]" {
		t.Errorf("the other module after a cancelled call: %s %v", got, err)
	}

	// the same for a call that runs in promise jobs: its jobs do not run on in the next call
	if _, err := cancelRunning(t, e, started, "spinLater"); !errors.Is(err, context.Canceled) {
		t.Fatalf("spinLater: %v", err)
	}
	if got := call(t, e, "later", "x"); string(got) != `{"later":"x"}` {
		t.Errorf("an async call after: %s", got)
	}

	// promise chains that feed themselves
	if _, err := cancelRunning(t, e, started, "chains"); !errors.Is(err, context.Canceled) {
		t.Fatalf("chains: %v", err)
	}
	before := call(t, e, "tickCount")
	if got := call(t, e, "later", "y"); string(got) != `{"later":"y"}` {
		t.Errorf("an async call after the chains: %s", got)
	}
	if after := call(t, e, "tickCount"); string(after) != string(before) {
		t.Errorf("the chains ran on in the next call: %s ticks, then %s", before, after)
	}
}

func TestAModuleThatCallsTheHostAtItsTopLevelLoadsAgainAfterACancel(t *testing.T) {
	e := testEngine(t)
	started := signals(t, e)
	if err := e.Host("text", func([]json.RawMessage) (any, error) { return "from Go", nil }); err != nil {
		t.Fatal(err)
	}
	load(t, e, "uh", "js/usehost.js")
	if _, err := cancelRunning(t, e, started, "spin"); !errors.Is(err, context.Canceled) {
		t.Fatalf("spin: %v", err)
	}
	got, err := e.Call(within(t, guard), "uh", "get")
	if err != nil || string(got) != `"from Go"` {
		t.Errorf("after the cancelled call: %s %v", got, err)
	}
}

func TestJobsLeftBehindByACallDoNotStopTheEngine(t *testing.T) {
	e := testEngine(t)
	if got := call(t, e, "leaveChains"); string(got) != `"left"` {
		t.Fatalf("leaveChains: %s", got)
	}
	// the next call that runs promise jobs meets the jobs that never end, and says so
	_, err := e.Call(within(t, guard), "v", "later", "x")
	if err == nil || !strings.Contains(err.Error(), "aborted draining") {
		t.Fatalf("the call that met the jobs: %v", err)
	}
	// then the engine works again
	if got := call(t, e, "later", "y"); string(got) != `{"later":"y"}` {
		t.Errorf("the next async call: %s", got)
	}
	load(t, e, "a", "js/awaits.js")

	// the same when a Load meets them
	call(t, e, "leaveChains")
	if err := e.Load("b", "js/awaits.js"); err == nil || !strings.Contains(err.Error(), "aborted draining") {
		t.Fatalf("the Load that met the jobs: %v", err)
	}
	load(t, e, "b", "js/awaits.js")
	if got := call(t, e, "later", "z"); string(got) != `{"later":"z"}` {
		t.Errorf("after the Load: %s", got)
	}
}

// A drain that ran its limit of jobs leaves a VM whose jobs never end, also when one of the jobs threw: the wrapper
// then gives that job's JavaScript error, not its "aborted draining" error.
func TestADrainAtTheJobLimitIsStuckAlsoWhenAJobThrew(t *testing.T) {
	jsErr := &quickjs.Error{Name: "TypeError", Message: "x is not a function"}
	plain := errors.New("quickjs: aborted draining after 1048576 pending jobs")
	for _, c := range []struct {
		n     int
		err   error
		stuck bool
	}{
		{1 << 20, jsErr, true},
		{1<<20 + 1, jsErr, true},
		{1 << 20, plain, true},
		{12, plain, true}, // not JavaScript's: the wrapper's own
		{1<<20 - 1, jsErr, false},
		{3, jsErr, false},
	} {
		err := drainError(c.n, c.err)
		var stuck *stuckError
		if errors.As(err, &stuck) != c.stuck {
			t.Errorf("drainError(%d, %v) = %T %v, stuck want %v", c.n, c.err, err, err, c.stuck)
		}
		if !c.stuck {
			var je *Error
			if !errors.As(err, &je) || je.Name != "TypeError" {
				t.Errorf("drainError(%d, %v) = %v, want the JavaScript error", c.n, c.err, err)
			}
		}
	}
}

func TestACancelledWaitingCallReturnsAtOnceAndNeverRuns(t *testing.T) {
	e := testEngine(t)
	started := signals(t, e)
	var runs atomic.Int32
	if err := e.Host("count", func([]json.RawMessage) (any, error) { runs.Add(1); return nil, nil }); err != nil {
		t.Fatal(err)
	}
	busy := make(chan error, 1)
	go func() {
		_, err := e.Call(context.Background(), "v", "busy", 2000)
		busy <- err
	}()
	waitStarted(t, started)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	t0 := time.Now()
	_, err := e.Call(ctx, "v", "useHost", "count")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting call: %v", err)
	}
	// it did not wait for busy, which runs 2 s
	if d := time.Since(t0); d > time.Second {
		t.Errorf("the waiting call returned after %v", d)
	}
	if err := <-busy; err != nil {
		t.Fatalf("busy: %v", err)
	}
	call(t, e, "double", 1)
	if n := runs.Load(); n != 0 {
		t.Errorf("the cancelled call ran %d times", n)
	}
}

func TestCallsAtOnceQueueAndNeverMix(t *testing.T) {
	e := testEngine(t)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	t0 := time.Now()
	for i := range 2 {
		wg.Go(func() {
			r, err := e.Call(context.Background(), "v", "busy", 300+i)
			if err == nil && string(r) != fmt.Sprint(300+i) {
				err = fmt.Errorf("busy %d gave %s", 300+i, r)
			}
			errs <- err
		})
	}
	for i := range 30 {
		wg.Go(func() {
			want := fmt.Sprintf(`{"later":%d}`, i)
			fn := "later"
			if i%2 == 0 {
				fn, want = "echo", fmt.Sprintf(`[%d,"x%d"]`, i, i)
			}
			var r json.RawMessage
			var err error
			if fn == "echo" {
				r, err = e.Call(context.Background(), "v", fn, i, fmt.Sprintf("x%d", i))
			} else {
				r, err = e.Call(context.Background(), "v", fn, i)
			}
			if err == nil && string(r) != want {
				err = fmt.Errorf("%s %d gave %s", fn, i, r)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	// one goroutine owns the VM: the two busy calls ran one after the other
	if d := time.Since(t0); d < 600*time.Millisecond {
		t.Errorf("two calls of 300 ms took %v together", d)
	}
}

func TestAsyncFunctions(t *testing.T) {
	e := testEngine(t)
	if got := call(t, e, "later", 5); string(got) != `{"later":5}` {
		t.Errorf("later: %s", got)
	}
	_, err := e.Call(within(t, guard), "v", "laterFail")
	var je *Error
	if !errors.As(err, &je) || je.Name != "CodedError" || je.Code != "async" || je.Message != "failed later" {
		t.Errorf("laterFail: %v", err)
	}
}

func TestModulesThatDoNotLoad(t *testing.T) {
	files := &opened{FS: os.DirFS("testdata")}
	e := start(t, files)
	for module, says := range map[string]string{
		"js/broken.js":        "SyntaxError",
		"js/throws.js":        "the module throws at its top level",
		"js/missingimport.js": "nothere.js",
		"js/awaitfails.js":    "the top-level await failed",
		"js/escape.js":        "outside",
		"js/nothere.js":       "nothere.js",
		"../outside.js":       "outside",
		"/js/values.js":       "values.js",
		"C:/Windows/win.ini":  "win.ini",
		`js\values.js`:        "values.js",
		"js/../../x.js":       "x.js",
		"":                    "module",
	} {
		err := e.Load("m", module)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v", module, err)
		}
	}
	for _, name := range files.names {
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) || strings.HasPrefix(name, "..") {
			t.Errorf("opened %q", name)
		}
	}
	// a top-level await that succeeds, and the engine works after the failures
	load(t, e, "a", "js/awaits.js")
	load(t, e, "v", "js/values.js")
	if got := call(t, e, "double", 3); string(got) != "6" {
		t.Errorf("after the failed loads: %s", got)
	}
}

func TestThePolyfill(t *testing.T) {
	e := start(t, os.DirFS("testdata"))
	load(t, e, "text", "js/text.js")
	got, err := e.Call(within(t, guard), "text", "checks")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "[]" {
		t.Errorf("cases that came out other than in Node: %s", got)
	}
}

// the modules the analysis uses (js/analysis/ comes with the site's Task 11)
var analysisModules = []string{
	"js/setups/telemetry.js", "js/setups/runfile.js", "js/setups/replay.js", "js/setups/derived.js",
	"js/setups/kinematics.js", "js/setups/dynamics.js", "js/setups/model.js", "js/setups/runsetup.js",
	"js/setups/savefile.js", "js/gearing.js",
}

func TestEveryModuleTheAnalysisUsesLoads(t *testing.T) {
	e := start(t, siteFiles(t))
	t0 := time.Now()
	for _, m := range analysisModules {
		load(t, e, m, m)
	}
	t.Logf("%d modules loaded in %v", len(analysisModules), time.Since(t0))
}

// what Node 26 gives for roundTrip(50) of testdata/test/roundtrip.js beside the site's js/
const nodeRoundTrip = `{"n":50,"step":0.0033333333333333335,"columns":27,"different":[],"extra":[],"carModel":"lancia_stratos","track":"Greece Loutraki - Aghii Theodori","started":"2026-12-16T09:30:00.250Z","setup":{"name":"Gravel ñ ü 日本","surface":"gravel","values":{"Wheels.Front.TyrePressure":1.9,"Gearbox.Final":"short"},"compound":"gravel_soft"},"app":"0.7.0"}`

func TestARunFileRoundTrip(t *testing.T) {
	e := start(t, overlay{test: os.DirFS("testdata"), site: siteFiles(t)})
	load(t, e, "rt", "test/roundtrip.js")
	ctx := within(t, guard)
	got, err := e.Call(ctx, "rt", "roundTrip", 50)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != nodeRoundTrip {
		t.Errorf("roundTrip:\n got %s\nwant %s", got, nodeRoundTrip)
	}

	// the file's bytes out to Go and in again
	b64, err := e.Call(ctx, "rt", "encodedBase64", 50)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(b64, &s); err != nil {
		t.Fatal(err)
	}
	file, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(file) != 19078 || string(file[:8]) != "ACRDRIVE" {
		t.Fatalf("the file: %d bytes, %q", len(file), file[:8])
	}
	got, err = e.Call(ctx, "rt", "decoded", Bytes(file), 50)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != nodeRoundTrip {
		t.Errorf("decoded:\n got %s\nwant %s", got, nodeRoundTrip)
	}

	// a damaged file is the site's own error, with its code
	_, err = e.Call(ctx, "rt", "decoded", Bytes(file[:20]), 50)
	var je *Error
	if !errors.As(err, &je) || je.Name != "RunFileError" || je.Code != "not-a-run" {
		t.Errorf("a damaged file: %v", err)
	}
}

func TestAPanicInTheEngineClosesIt(t *testing.T) {
	e := testEngine(t)
	// a Go function the engine calls without the guard Host puts around host functions
	_, err := e.exec(context.Background(), func(vm *quickjs.VM) (json.RawMessage, error) {
		return nil, vm.RegisterFunc("rawPanic", func() { panic("engine bug") }, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.exec(context.Background(), func(vm *quickjs.VM) (json.RawMessage, error) {
		_, err := vm.Eval("rawPanic()", quickjs.EvalGlobal)
		return nil, err
	})
	if err == nil || !strings.Contains(err.Error(), "engine bug") {
		t.Fatalf("the panic: %v", err)
	}
	if _, err := e.Call(context.Background(), "v", "double", 1); !errors.Is(err, ErrClosed) {
		t.Errorf("after the panic: %v", err)
	}
	if err := e.Load("w", "js/values.js"); !errors.Is(err, ErrClosed) {
		t.Errorf("Load after the panic: %v", err)
	}
	if err := e.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestCloseEndsARunningCall(t *testing.T) {
	e := testEngine(t)
	started := signals(t, e)
	done := make(chan error, 3)
	go func() {
		_, err := e.Call(context.Background(), "v", "spin")
		done <- err
	}()
	waitStarted(t, started)
	// a call that waits behind spin; should it come only after Close, it gets ErrClosed all the same
	go func() {
		_, err := e.Call(context.Background(), "v", "echo", 1)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	t0 := time.Now()
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > 30*time.Second {
		t.Errorf("Close took %v", d)
	}
	for range 2 {
		select {
		case err := <-done:
			if !errors.Is(err, ErrClosed) {
				t.Errorf("a call when closing: %v", err)
			}
		case <-time.After(guard):
			t.Fatal("a call did not end")
		}
	}
	if _, err := e.Call(context.Background(), "v", "echo", 1); !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: %v", err)
	}
	if err := e.Close(); err != nil {
		t.Errorf("a second Close: %v", err)
	}
}
