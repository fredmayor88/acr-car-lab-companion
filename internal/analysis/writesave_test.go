package analysis

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/bridge"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
)

// otherSave is a second file that passes bridge.CheckSave, as the site builds it from fakeSave with a setup more.
var otherSave = []byte("GVAS\x00\x00 a made-up file for the test CarSetupsSaveGameData\x00 one setup more end")

// backupTime names the backups of these tests.
var backupTime = time.Date(2026, 12, 17, 9, 30, 15, 0, time.Local)

const backupName = "CarSetupsDataSaveSlot_2026-12-17_09-30-15.sav"

// saving gives the host the store and the game check of the save file in its folder, the backups beside it.
func saving(running func() (bool, error)) func(h *Host) {
	return func(h *Host) {
		base := filepath.Dir(filepath.Dir(h.SaveFile))
		h.Store = &bridge.Store{SaveDir: filepath.Dir(h.SaveFile), BackupDir: filepath.Join(base, "Backups"),
			Now: func() time.Time { return backupTime }}
		h.GameRunning = running
	}
}

func notRunning() (bool, error) { return false, nil }

// writer is an analysis with a save file in a temporary folder, called directly, without an engine.
type writer struct {
	a       *Analysis
	logs    *logs
	save    string
	backups string
}

func newWriter(t *testing.T, running func() (bool, error), save []byte) *writer {
	t.Helper()
	base := t.TempDir()
	w := &writer{logs: newLogs(), save: filepath.Join(base, "SaveGames", bridge.SaveName), backups: filepath.Join(base, "Backups")}
	h := Host{SaveFile: w.save}
	saving(running)(&h)
	a, err := New(standIn(), h, w.logs.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	w.a = a
	if err := os.MkdirAll(filepath.Dir(w.save), 0o755); err != nil {
		t.Fatal(err)
	}
	if save != nil {
		if err := os.WriteFile(w.save, save, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// args gives the host function's arguments: each value as JSON.
func args(t *testing.T, values ...any) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	for _, v := range values {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

// write calls host.writeSave and gives the backup's name, or the code of the error it throws.
func (w *writer) write(t *testing.T, a []json.RawMessage) (backup, code string) {
	t.Helper()
	f, ok := w.a.hostFuncs()["writeSave"]
	if !ok {
		t.Fatal("host.writeSave is not offered")
	}
	v, err := f(a)
	if err != nil {
		var je *jsengine.Error
		if !errors.As(err, &je) || je.Code == "" {
			t.Fatalf("an error that is not a coded host error: %v", err)
		}
		if je.Name != "HostError" || strings.ContainsAny(je.Message, `\/:`) {
			t.Fatalf("the error's name or message: %+v", je)
		}
		return "", je.Code
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]string
	if err := json.Unmarshal(b, &r); err != nil || len(r) != 1 {
		t.Fatalf("the result %s: want { backup }", b)
	}
	return r["backup"], ""
}

func (w *writer) holds(t *testing.T, want []byte) {
	t.Helper()
	got, err := os.ReadFile(w.save)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the save holds %q, want %q", got, want)
	}
}

func (w *writer) noBackup(t *testing.T) {
	t.Helper()
	if entries, _ := os.ReadDir(w.backups); len(entries) != 0 {
		t.Fatalf("%d backups", len(entries))
	}
}

func TestWriteSaveWritesAfterABackup(t *testing.T) {
	w := newWriter(t, notRunning, fakeSave)
	backup, code := w.write(t, args(t, b64(otherSave), b64(fakeSave)))
	if code != "" {
		t.Fatalf("refused: %s", code)
	}
	if backup != backupName {
		t.Fatalf("backup %q, want the file name %q", backup, backupName)
	}
	w.holds(t, otherSave)
	if b, err := os.ReadFile(filepath.Join(w.backups, backupName)); err != nil || string(b) != string(fakeSave) {
		t.Fatalf("the backup: %v %q", err, b)
	}
	if got := w.a.saveBytes(); string(got) != string(otherSave) {
		t.Fatalf("saveBytes after the write: %q", got)
	}
	// one line, with the backup's name and the byte count, and nothing of the folders
	line := "analysis: the save file was written: backup " + backupName + ", " + itoa(len(otherSave)) + " bytes"
	if all := w.logs.all(); all != line {
		t.Fatalf("the log:\n%s\nwant:\n%s", all, line)
	}
	// nothing left beside the save: no temporary file, no lock
	if entries, _ := os.ReadDir(filepath.Dir(w.save)); len(entries) != 1 {
		t.Fatalf("the save folder holds %d entries", len(entries))
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The kept copy of the save is dropped by a write: the next saveBytes reads the new file, also when its time and size
// would let the kept copy stand.
func TestWriteSaveDropsTheKeptCopy(t *testing.T) {
	w := newWriter(t, notRunning, fakeSave)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(w.save, old, old); err != nil {
		t.Fatal(err)
	}
	w.a.saveBytes()
	if !w.a.save.known {
		t.Fatal("the save read an hour after its time is not kept")
	}
	if _, code := w.write(t, args(t, b64(otherSave), b64(fakeSave))); code != "" {
		t.Fatalf("refused: %s", code)
	}
	if w.a.save.known {
		t.Fatal("the kept copy is still there after the write")
	}
}

func TestWriteSaveRefusals(t *testing.T) {
	for _, c := range []struct {
		name    string
		running func() (bool, error)
		save    []byte // the file on the disk; nil: none
		args    []any
		code    string
	}{
		{"the game runs", func() (bool, error) { return true, nil }, fakeSave, []any{b64(otherSave), b64(fakeSave)}, "game-running"},
		{"the game check fails", func() (bool, error) { return false, errors.New("no snapshot") }, fakeSave,
			[]any{b64(otherSave), b64(fakeSave)}, "save-failed"},
		{"the file changed", notRunning, fakeSave, []any{b64(otherSave), b64([]byte("GVAS another CarSetupsSaveGameData\x00"))}, "changed"},
		{"no save file", notRunning, nil, []any{b64(otherSave), b64(fakeSave)}, "no-save"},
		{"next is no save", notRunning, fakeSave, []any{b64([]byte("not a save")), b64(fakeSave)}, "not-a-setups-save"},
		{"next is too large", notRunning, fakeSave, []any{b64(append(append([]byte{}, otherSave...), make([]byte, bridge.MaxSaveBytes)...)), b64(fakeSave)},
			"not-a-setups-save"},
		{"next is no base64", notRunning, fakeSave, []any{"GVAS!!", b64(fakeSave)}, "not-a-setups-save"},
		{"next is base64 without padding", notRunning, fakeSave, []any{strings.TrimRight(b64(otherSave), "="), b64(fakeSave)},
			"not-a-setups-save"},
		{"was is no base64", notRunning, fakeSave, []any{b64(otherSave), "%%%"}, "not-a-setups-save"},
		{"next is a number", notRunning, fakeSave, []any{3, b64(fakeSave)}, "not-a-setups-save"},
		{"was is null", notRunning, fakeSave, []any{b64(otherSave), nil}, "not-a-setups-save"},
		{"no was", notRunning, fakeSave, []any{b64(otherSave)}, "not-a-setups-save"},
		{"no arguments", notRunning, fakeSave, nil, "not-a-setups-save"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWriter(t, c.running, c.save)
			if _, code := w.write(t, args(t, c.args...)); code != c.code {
				t.Fatalf("code %q, want %q", code, c.code)
			}
			if c.save != nil {
				w.holds(t, c.save)
			} else if _, err := os.Stat(w.save); !os.IsNotExist(err) {
				t.Fatalf("a save file was made: %v", err)
			}
			w.noBackup(t)
		})
	}
}

func TestWriteSaveWithoutTheSaveFolder(t *testing.T) {
	w := newWriter(t, notRunning, nil)
	if err := os.Remove(filepath.Dir(w.save)); err != nil {
		t.Fatal(err)
	}
	if _, code := w.write(t, args(t, b64(otherSave), b64(fakeSave))); code != "no-save" {
		t.Fatalf("code %q", code)
	}
	if _, err := os.Stat(filepath.Dir(w.save)); !os.IsNotExist(err) {
		t.Fatal("the save folder was made")
	}
}

// A failure of the disk is 'save-failed'; its text goes to the log without a folder, never to JavaScript.
func TestWriteSaveFailureGoesToTheLog(t *testing.T) {
	w := newWriter(t, notRunning, fakeSave)
	blocker := filepath.Join(filepath.Dir(w.backups), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.a.host.Store.BackupDir = filepath.Join(blocker, "Backups") // under a file: it cannot be made
	if _, code := w.write(t, args(t, b64(otherSave), b64(fakeSave))); code != "save-failed" {
		t.Fatalf("code %q", code)
	}
	w.holds(t, fakeSave)
	all := w.logs.all()
	if !strings.Contains(all, "analysis: the save file was not written: ") || !strings.Contains(all, "create backup folder") {
		t.Fatalf("the log: %s", all)
	}
	noPrivateText(t, all, w.backups, w.save)
}

func TestWriteSaveIsOfferedOnlyWithAStoreAndAGameCheck(t *testing.T) {
	store := &bridge.Store{SaveDir: "x", BackupDir: "y", Now: time.Now}
	for _, c := range []struct {
		name string
		h    Host
		want bool
	}{
		{"neither", Host{SaveFile: filepath.Join("x", bridge.SaveName)}, false},
		{"no game check", Host{SaveFile: filepath.Join("x", bridge.SaveName), Store: store}, false},
		{"no store", Host{SaveFile: filepath.Join("x", bridge.SaveName), GameRunning: notRunning}, false},
		{"both", Host{SaveFile: filepath.Join("x", bridge.SaveName), Store: store, GameRunning: notRunning}, true},
	} {
		a, err := New(standIn(), c.h, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, ok := a.hostFuncs()["writeSave"]; ok != c.want {
			t.Errorf("%s: offered %v, want %v", c.name, ok, c.want)
		}
		a.Close()
	}
}

// The store writes the file the analysis reads, or the analysis does not start.
func TestNewRefusesAStoreOfAnotherSaveFile(t *testing.T) {
	store := &bridge.Store{SaveDir: "x", BackupDir: "y", Now: time.Now}
	for _, saveFile := range []string{"", filepath.Join("z", bridge.SaveName), filepath.Join("x", "other.sav")} {
		if _, err := New(standIn(), Host{SaveFile: saveFile, Store: store, GameRunning: notRunning}, nil); err == nil {
			t.Errorf("SaveFile %q with the store of x: no error", saveFile)
		}
	}
}

// Through the server: the tool that writes is listed as one, host.writeSave's result and its codes reach the site's
// JavaScript, and the checkbox refuses it as every tool.
func TestWriteSaveThroughTheServer(t *testing.T) {
	var running atomic.Bool
	w := newWorld(t, saving(func() (bool, error) { return running.Load(), nil }))
	if !strings.HasSuffix(b64(otherSave), "==") {
		t.Fatal("otherSave's base64 has no padding: the case without padding would test nothing")
	}
	if err := os.MkdirAll(filepath.Dir(w.save), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.save, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}

	var list struct {
		Tools []struct {
			Name        string
			Annotations map[string]any
		}
	}
	if err := json.Unmarshal(w.request("tools/list", `{}`), &list); err != nil {
		t.Fatal(err)
	}
	// as before for the others: the library writes idempotentHint always
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}
	writes := map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false}
	for _, tool := range list.Tools {
		want := readOnly
		if tool.Name == "write_save" {
			want = writes
		}
		if !sameMap(tool.Annotations, want) {
			t.Errorf("%s: annotations %v, want %v", tool.Name, tool.Annotations, want)
		}
	}

	// refused while the game runs: the code reaches the site's JavaScript
	running.Store(true)
	var r refused
	w.callJSON("write_save", `{"next":"`+b64(otherSave)+`"}`, true, &r)
	if r.Error != "game-running" || !strings.HasPrefix(r.Message, "HostError: ") {
		t.Errorf("while the game runs: %+v", r)
	}
	running.Store(false)

	// off: refused as every tool, nothing written
	w.enabled.Store(false)
	if text, isError := w.call("write_save", `{"next":"`+b64(otherSave)+`"}`); !isError || !strings.Contains(text, `Turn on "Enable MCP"`) {
		t.Errorf("off: %v %s", isError, text)
	}
	if b, _ := os.ReadFile(w.save); string(b) != string(fakeSave) {
		t.Fatal("written while off")
	}
	w.enabled.Store(true)

	var saved struct {
		Backup string
		Keys   []string
		After  string
	}
	w.callJSON("write_save", `{"next":"`+b64(otherSave)+`"}`, false, &saved)
	if saved.Backup != backupName || len(saved.Keys) != 1 || saved.Keys[0] != "backup" || saved.After != b64(otherSave) {
		t.Errorf("written: %+v", saved)
	}
	if b, _ := os.ReadFile(w.save); string(b) != string(otherSave) {
		t.Fatal("the save was not written")
	}
	// built from a file that is no longer on the disk
	w.callJSON("write_save", `{"next":"`+b64(fakeSave)+`","was":"`+b64(fakeSave)+`"}`, true, &r)
	if r.Error != "changed" {
		t.Errorf("from an old file: %+v", r)
	}
	w.logs.waitFor(t, "the save file was written: backup "+backupName)
	noPrivateText(t, w.logs.all(), filepath.Dir(w.save)) // the log only: the output holds base64, which can hold anything
}

// gate holds host.writeSave at the moment of the write: its game check, which runs with the save file's lock held,
// just before the call check, waits until the gate opens. Once open it lets every later write through.
type gate struct {
	reached chan struct{}
	open    chan struct{}
}

func newGate() *gate { return &gate{reached: make(chan struct{}, 10), open: make(chan struct{})} }

func (g *gate) running() (bool, error) {
	g.reached <- struct{}{}
	<-g.open
	return false, nil
}

func (g *gate) wait(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(guard):
		t.Fatal("the write did not reach its check")
	}
}

// gatedWorld is a world whose write_save stops at the gate, with fakeSave on the disk; wait is how long a call waits
// for its calculation (0: the server's own 40 s).
func gatedWorld(t *testing.T, wait time.Duration) (*world, *gate) {
	t.Helper()
	g := newGate()
	w := newWorldOf(t, standIn(), saving(g.running), wait)
	if err := os.MkdirAll(filepath.Dir(w.save), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.save, fakeSave, 0o644); err != nil {
		t.Fatal(err)
	}
	return w, g
}

// wantedIs waits until the question being answered is wanted, or not, by its mcp.Wanted check.
func (w *world) wantedIs(want bool) {
	w.t.Helper()
	timeout := time.After(guard)
	for {
		f := w.a.wanted.Load()
		if f != nil && (*f)() == want {
			return
		}
		select {
		case <-timeout:
			w.t.Fatalf("the question is not wanted %v", want)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// unchanged checks that the save holds fakeSave and that no backup was written.
func (w *world) unchanged() {
	w.t.Helper()
	if b, _ := os.ReadFile(w.save); string(b) != string(fakeSave) {
		w.t.Fatal("the save file was written")
	}
	if entries, err := os.ReadDir(filepath.Join(filepath.Dir(filepath.Dir(w.save)), "Backups")); err == nil && len(entries) != 0 {
		w.t.Fatalf("%d backups", len(entries))
	}
}

var writeArgs = `{"next":"` + b64(otherSave) + `"}`

// "Enable MCP" switched off while a save waits for its write: nothing is written, no backup, and the call gets the
// off text.
func TestWriteSaveRefusedWhenSwitchedOffBeforeTheWrite(t *testing.T) {
	w, g := gatedWorld(t, 0)
	id := w.sendCall("write_save", writeArgs)
	g.wait(t)
	w.enabled.Store(false)
	close(g.open)
	if text, isError := w.answerOf("write_save", id); !isError || !strings.Contains(text, `Turn on "Enable MCP"`) {
		t.Fatalf("%v %s", isError, text)
	}
	w.logs.waitFor(t, "the save file was not written: the call ended before the write")
	w.unchanged()
}

// A save whose call was cancelled before the write writes nothing.
func TestWriteSaveRefusedAfterTheCallWasCancelled(t *testing.T) {
	w, g := gatedWorld(t, 0)
	id := w.sendCall("write_save", writeArgs)
	g.wait(t)
	w.send(fmt.Sprintf(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d}}`, id))
	w.wantedIs(false)
	close(g.open)
	w.logs.waitFor(t, "calculation write_save")
	w.logs.waitFor(t, "the save file was not written: the call ended before the write")
	w.unchanged()
	w.answerOf("write_save", id) // the library still answers the cancelled call: read it, so the output does not stop
}

// A save answered "Still calculating" that nobody repeats before the write writes nothing; the repeat gets the
// 'call-ended' refusal, and one more call saves.
func TestWriteSaveRefusedAfterStillCalculatingWithoutARepeat(t *testing.T) {
	w, g := gatedWorld(t, 2*time.Second)
	if text, isError := w.call("write_save", writeArgs); isError || !strings.HasPrefix(text, "Still calculating") {
		t.Fatalf("%v %s", isError, text)
	}
	g.wait(t)
	w.wantedIs(false)
	close(g.open)
	w.logs.waitFor(t, "calculation write_save")
	w.unchanged()

	var r refused
	w.callJSON("write_save", writeArgs, true, &r)
	if r.Error != "call-ended" {
		t.Fatalf("the repeat: %+v", r)
	}
	w.unchanged()

	var saved struct{ Backup string }
	w.callJSON("write_save", writeArgs, false, &saved)
	if saved.Backup != backupName {
		t.Fatalf("one more call: %+v", saved)
	}
	if b, _ := os.ReadFile(w.save); string(b) != string(otherSave) {
		t.Fatal("one more call did not write")
	}
}

// A repeat that joined the save before its write: the save is written, and the repeat is answered with it.
func TestWriteSaveWrittenForARepeatThatJoined(t *testing.T) {
	w, g := gatedWorld(t, 2*time.Second)
	if text, isError := w.call("write_save", writeArgs); isError || !strings.HasPrefix(text, "Still calculating") {
		t.Fatalf("%v %s", isError, text)
	}
	g.wait(t)
	id := w.sendCall("write_save", writeArgs)
	w.wantedIs(true)
	close(g.open)
	text, isError := w.answerOf("write_save", id)
	var saved struct{ Backup string }
	if isError || json.Unmarshal([]byte(text), &saved) != nil || saved.Backup != backupName {
		t.Fatalf("%v %s", isError, text)
	}
	if b, _ := os.ReadFile(w.save); string(b) != string(otherSave) {
		t.Fatal("not written")
	}
}

func sameMap(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// An app without a store (a test, or no save folder): host.writeSave is not there, and the site says so.
func TestWriteSaveWithoutAStore(t *testing.T) {
	w := newWorld(t, nil)
	var r refused
	w.callJSON("write_save", `{"next":"`+b64(otherSave)+`"}`, true, &r)
	if r.Error != "cannot-save" {
		t.Errorf("%+v", r)
	}
}
