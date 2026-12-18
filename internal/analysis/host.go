package analysis

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/bridge"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/jsengine"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/mcp"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
)

// maxLogText is the most of one host.log text that goes to the log.
const maxLogText = 4000

// hostError is an error thrown in JavaScript: a fixed sentence, never a path, never a Go error's text.
func hostError(code, message string) error {
	return &jsengine.Error{Name: "HostError", Code: code, Message: message}
}

// hostFuncs are the functions the site's analysis calls as host.<name>(...). All are synchronous. Nothing they give
// or throw holds a path.
func (a *Analysis) hostFuncs() map[string]jsengine.HostFunc {
	funcs := map[string]jsengine.HostFunc{
		"runs":      a.hostRuns,
		"runBytes":  a.hostRunBytes,
		"cars":      func([]json.RawMessage) (any, error) { return a.cars, nil },
		"carData":   a.hostCarData,
		"saveBytes": func([]json.RawMessage) (any, error) { return nilIfEmpty(a.saveBytes()), nil },
		"log":       a.hostLog,
	}
	if a.host.writes() {
		funcs["writeSave"] = a.hostWriteSave
	}
	return funcs
}

// maxSaveText is the longest base64 text of a save file host.writeSave takes: bridge.MaxSaveBytes and one byte more,
// so a file just over the limit is still decoded and refused by bridge.CheckSave.
var maxSaveText = base64.StdEncoding.EncodedLen(bridge.MaxSaveBytes + 1)

// base64Arg decodes args[i], a base64 text (standard alphabet, with padding) of at most maxSaveText characters.
func base64Arg(args []json.RawMessage, i int) ([]byte, bool) {
	if len(args) <= i || len(args[i]) == 0 || args[i][0] != '"' {
		return nil, false
	}
	var text string
	if json.Unmarshal(args[i], &text) != nil || len(text) > maxSaveText {
		return nil, false
	}
	b, err := base64.StdEncoding.Strict().DecodeString(text)
	return b, err == nil
}

// hostWriteSave: host.writeSave(next, was) -> { backup }, the contract of the site's save_setup (task-50-contract):
// next is the new save file and was the file it was built from, both base64. The save is replaced by next only when
// the game is not running, the disk still holds was, and a backup of it is written first (bridge.Store.Replace, which
// also keeps out a write of the tray app at the same moment). backup is the backup's file name, without a folder.
// Refusals throw with a code: 'not-a-setups-save', 'game-running', 'changed', 'no-save', 'call-ended'; anything else
// is 'save-failed', whose details go to the log only. Nothing is written when it throws, but for 'save-failed', after
// which nothing is known to be written.
//
// The game check and the question's mcp.Wanted check run at the moment of the write: with the save file's lock held,
// after the file was compared and just before the backup (bridge.Store.ReplaceChecked). 'call-ended' refuses a write
// that nobody would be told about: "Enable MCP" is off, or no call waits for the answer any more (it was cancelled, or
// answered "Still calculating" and not repeated yet). A question without the check (not asked through the server)
// writes as before.
func (a *Analysis) hostWriteSave(args []json.RawMessage) (any, error) {
	refuse := func(code, message, why string) (any, error) {
		a.logf("analysis: the save file was not written: %s", why)
		return nil, hostError(code, message)
	}
	notSave := func() (any, error) {
		return refuse("not-a-setups-save", "The new file is not a setups save, or is too large.",
			"the new file is not a setups save, or is too large")
	}
	next, ok := base64Arg(args, 0)
	if !ok || bridge.CheckSave(next) != nil {
		return notSave()
	}
	was, ok := base64Arg(args, 1)
	if !ok {
		return notSave()
	}
	failed := func(err error) (any, error) {
		return refuse("save-failed", "The save file could not be written.", mcp.LogText(err))
	}
	wanted := a.wanted.Load()
	check := func() error {
		running, err := a.host.GameRunning()
		if err != nil {
			return fmt.Errorf("the game check failed: %w", err)
		}
		if running {
			return errGameRunning
		}
		if wanted != nil && !(*wanted)() {
			return errCallEnded
		}
		return nil
	}
	_, backup, err := a.host.Store.ReplaceChecked(next, bridge.ETag(was), check)
	// whatever happened, the next host.saveBytes reads the file again
	a.saveMu.Lock()
	a.save = keptSave{}
	a.saveMu.Unlock()
	switch {
	case errors.Is(err, errGameRunning):
		return refuse("game-running", "The game is running.", "the game is running")
	case errors.Is(err, errCallEnded):
		return refuse("call-ended", "No call waits for this answer any more.",
			"the call ended before the write, or the MCP was switched off")
	case errors.Is(err, bridge.ErrChanged):
		return refuse("changed", "The save file changed since it was read.", "the file changed since it was read")
	case errors.Is(err, bridge.ErrNoSave):
		return refuse("no-save", "There is no save file.", "there is no save file")
	case errors.Is(err, bridge.ErrNotSave):
		return notSave()
	case err != nil:
		return failed(err)
	}
	name := filepath.Base(backup)
	a.logf("analysis: the save file was written: backup %s, %d bytes", name, len(next))
	return map[string]string{"backup": name}, nil
}

// The refusals of hostWriteSave's check at the moment of the write.
var (
	errGameRunning = errors.New("the game is running")
	errCallEnded   = errors.New("the call ended")
)

// nilIfEmpty gives an untyped nil (null in JavaScript) for no bytes, else the bytes (a Uint8Array).
func nilIfEmpty(b []byte) any {
	if b == nil {
		return nil
	}
	return jsengine.Bytes(b)
}

type runEntry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // milliseconds since 1970
}

// hostRuns: host.runs() -> [{ name, size, modified }], newest first. A missing folder, or none, is an empty list.
func (a *Analysis) hostRuns([]json.RawMessage) (any, error) {
	f := a.folder.Load()
	if f == nil {
		return []runEntry{}, nil
	}
	files, err := f.List()
	if err != nil {
		a.logf("analysis: the runs folder could not be read: %s", mcp.LogText(err))
		return nil, hostError("runs-folder", "The runs folder could not be read.")
	}
	list := make([]runEntry, len(files))
	for i, x := range files {
		list[i] = runEntry{Name: x.Name, Size: x.Size, Modified: x.Modified.UnixMilli()}
	}
	return list, nil
}

// hostRunBytes: host.runBytes(name) -> the run file's bytes, or null when the folder holds no run file of that name
// (also for a name that is not one: runs.CheckName). A file that cannot be read, or is larger than the limit, throws.
func (a *Analysis) hostRunBytes(args []json.RawMessage) (any, error) {
	var name string
	if len(args) < 1 || json.Unmarshal(args[0], &name) != nil {
		return nil, hostError("bad-request", "A run is named by its file name, a text.")
	}
	folder := a.folder.Load()
	if folder == nil || runs.CheckName(name) != nil {
		return nil, nil
	}
	f, size, err := folder.Open(name)
	if errors.Is(err, runs.ErrNoFile) || errors.Is(err, runs.ErrBadName) {
		return nil, nil
	}
	if err != nil {
		a.logf("analysis: run file %s could not be opened: %s", name, mcp.LogText(err))
		return nil, hostError("unreadable", "The run file could not be read.")
	}
	defer f.Close()
	max := folder.Max
	if max <= 0 {
		max = runs.MaxBytes
	}
	if size > max {
		a.logf("analysis: run file %s is too large (%d bytes, at most %d)", name, size, max)
		return nil, hostError("too-large", "The run file is too large.")
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		a.logf("analysis: run file %s could not be read: %s", name, mcp.LogText(err))
		return nil, hostError("unreadable", "The run file could not be read.")
	}
	if int64(len(b)) > max {
		a.logf("analysis: run file %s is too large (it grew past %d bytes)", name, max)
		return nil, hostError("too-large", "The run file is too large.")
	}
	return jsengine.Bytes(b), nil
}

// slugArg gives the car of a host call's first argument when it is one of the cars, else "".
func (a *Analysis) slugArg(args []json.RawMessage) string {
	var slug string
	if len(args) < 1 || json.Unmarshal(args[0], &slug) != nil {
		return ""
	}
	for _, c := range a.cars {
		if c == slug {
			return slug
		}
	}
	return ""
}

// hostCarData: host.carData(slug) -> { data: setups-data/<slug>.json, game: setups-data/<slug>.game.json,
// gearing: data/<slug>.json, or null when the site has none for the car }, or null for a car the site does not have.
func (a *Analysis) hostCarData(args []json.RawMessage) (any, error) {
	slug := a.slugArg(args)
	if slug == "" {
		return nil, nil
	}
	unreadable := hostError("car-data", "The car's data could not be read.")
	data, err := fs.ReadFile(a.site, "setups-data/"+slug+".json")
	if err != nil || !json.Valid(data) {
		return nil, unreadable
	}
	game, err := fs.ReadFile(a.site, "setups-data/"+slug+".game.json")
	if err != nil || !json.Valid(game) {
		return nil, unreadable
	}
	gearing, err := fs.ReadFile(a.site, "data/"+slug+".json")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		gearing = []byte("null")
	case err != nil || !json.Valid(gearing):
		return nil, unreadable
	}
	out := make([]byte, 0, len(data)+len(game)+len(gearing)+32)
	out = append(out, `{"data":`...)
	out = append(out, data...)
	out = append(out, `,"game":`...)
	out = append(out, game...)
	out = append(out, `,"gearing":`...)
	out = append(out, gearing...)
	out = append(out, '}')
	return json.RawMessage(out), nil
}

// keptSave is the save file as it was last read: its time and size, and its bytes (nil when it was no setups save).
type keptSave struct {
	known    bool
	modified time.Time
	size     int64
	bytes    []byte
}

// saveBytes is the game's setups save file, found as the bridge finds it, or nil when there is none, it cannot be
// read, or it is no setups save (bridge.CheckSave, which also limits its size).
//
// The file is opened only when its time or size differs from the last read (os.Stat opens no handle), or that read
// was within 2 s of the file's time; otherwise the bytes kept from that read are given. When it is read, it is opened
// for reading only and shared for reading, writing and deleting (openShared), and closed as soon as it is read: a few
// milliseconds. While it is open, a writer that shares reading can write it, and it can be renamed away or deleted.
// For those milliseconds two things fail: renaming another file over it (Windows refuses that while any handle is
// open, shared or not; the companion's own save tries again for a moment, internal/renameover) and opening it without
// sharing reading. How the game saves the file is not known, so it is opened as rarely as possible.
func (a *Analysis) saveBytes() []byte {
	if a.host.SaveFile == "" {
		return nil
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	st, err := os.Stat(a.host.SaveFile)
	if err != nil || !st.Mode().IsRegular() {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			a.logf("analysis: the save file could not be read: %s", mcp.LogText(err))
		}
		a.save = keptSave{}
		return nil
	}
	if a.save.known && a.save.modified.Equal(st.ModTime()) && a.save.size == st.Size() {
		return a.save.bytes
	}
	a.save = keptSave{}
	b, ok := a.readSave(st.Size())
	// The time and size from before the read: a change while it was read makes the next question read it again. A copy
	// read within untrustedSave of the file's time is not kept: a write in the same step of the file's clock (about 0.5
	// to 16 ms on Windows) would leave the time as it was, and the size can stay too.
	if ok && st.ModTime().Sub(a.now()).Abs() >= untrustedSave {
		a.save = keptSave{known: true, modified: st.ModTime(), size: st.Size(), bytes: b}
	}
	return b
}

// untrustedSave: a save file read this close to its own time is read again at the next question.
const untrustedSave = 2 * time.Second

// readSave reads the save file, of size bytes by os.Stat, once; ok is false when it could not be read (then it is
// read again next time). A file larger than a setups save can be is not opened.
func (a *Analysis) readSave(size int64) (b []byte, ok bool) {
	if size > bridge.MaxSaveBytes {
		a.logf("analysis: the save file is larger than %d bytes (%d bytes)", bridge.MaxSaveBytes, size)
		return nil, true
	}
	f, err := a.open(a.host.SaveFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	if err != nil {
		a.logf("analysis: the save file could not be opened: %s", mcp.LogText(err))
		return nil, false
	}
	defer f.Close()
	b, err = io.ReadAll(io.LimitReader(f, bridge.MaxSaveBytes+1))
	if err != nil {
		a.logf("analysis: the save file could not be read: %s", mcp.LogText(err))
		return nil, false
	}
	if err := bridge.CheckSave(b); err != nil {
		a.logf("analysis: the save file is no setups save, or larger than %d bytes (%d bytes)", bridge.MaxSaveBytes, len(b))
		return nil, true
	}
	return b, true
}

// ranOutInLog tells whether a line the site logged says the engine ran out of memory: "out of memory" anywhere in it,
// or a first line that ends in " failed: null". The site logs "<tool> failed: <the error's message, or the error>", and
// QuickJS throws null when it cannot even make the error object.
func ranOutInLog(text string) bool {
	first, _, _ := strings.Cut(text, "\n")
	return strings.Contains(text, "out of memory") || strings.HasSuffix(first, " failed: null")
}

// hostLog: host.log(text) writes a line to the log, without any path, and at most maxLogText bytes of it.
func (a *Analysis) hostLog(args []json.RawMessage) (any, error) {
	var text string
	if len(args) < 1 || json.Unmarshal(args[0], &text) != nil {
		text = "(no text)"
	}
	if len(text) > maxLogText {
		cut := maxLogText
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + " [cut]"
	}
	if ranOutInLog(text) {
		a.outOfMemory.Store(true)
	}
	a.logf("analysis: %s", mcp.CutPaths(text))
	return nil, nil
}
