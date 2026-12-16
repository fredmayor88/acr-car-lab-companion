package analysis

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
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
	return map[string]jsengine.HostFunc{
		"runs":      a.hostRuns,
		"runBytes":  a.hostRunBytes,
		"cars":      func([]json.RawMessage) (any, error) { return a.cars, nil },
		"carData":   a.hostCarData,
		"setups":    a.hostSetups,
		"saveBytes": func([]json.RawMessage) (any, error) { return nilIfEmpty(a.saveBytes()), nil },
		"log":       a.hostLog,
	}
}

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

// hostCarData: host.carData(slug) -> { data: setups-data/<slug>.json, game: setups-data/<slug>.game.json }, or null
// for a car the site does not have.
func (a *Analysis) hostCarData(args []json.RawMessage) (any, error) {
	slug := a.slugArg(args)
	if slug == "" {
		return nil, nil
	}
	data, err := fs.ReadFile(a.site, "setups-data/"+slug+".json")
	if err != nil {
		return nil, hostError("car-data", "The car's data could not be read.")
	}
	game, err := fs.ReadFile(a.site, "setups-data/"+slug+".game.json")
	if err != nil {
		return nil, hostError("car-data", "The car's data could not be read.")
	}
	if !json.Valid(data) || !json.Valid(game) {
		return nil, hostError("car-data", "The car's data could not be read.")
	}
	out := make([]byte, 0, len(data)+len(game)+20)
	out = append(out, `{"data":`...)
	out = append(out, data...)
	out = append(out, `,"game":`...)
	out = append(out, game...)
	out = append(out, '}')
	return json.RawMessage(out), nil
}

// hostSetups: host.setups(slug) -> the site's own setups of the car (the setups list of setups-data/<slug>.json), or
// null for a car the site does not have.
func (a *Analysis) hostSetups(args []json.RawMessage) (any, error) {
	slug := a.slugArg(args)
	if slug == "" {
		return nil, nil
	}
	b, err := fs.ReadFile(a.site, "setups-data/"+slug+".json")
	if err != nil {
		return nil, hostError("car-data", "The car's data could not be read.")
	}
	var data struct {
		Setups json.RawMessage `json:"setups"`
	}
	if json.Unmarshal(b, &data) != nil || len(data.Setups) == 0 || data.Setups[0] != '[' {
		return nil, hostError("car-data", "The car's data could not be read.")
	}
	return data.Setups, nil
}

// saveBytes is the game's setups save file, read as the bridge finds it but opened for reading only and shared, so
// the game can write or replace it meanwhile. nil when there is none, or it cannot be read, or is no setups save.
func (a *Analysis) saveBytes() []byte {
	if a.host.SaveFile == "" {
		return nil
	}
	f, err := openShared(a.host.SaveFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		a.logf("analysis: the save file could not be opened: %s", mcp.LogText(err))
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, bridge.MaxSaveBytes+1))
	if err != nil {
		a.logf("analysis: the save file could not be read: %s", mcp.LogText(err))
		return nil
	}
	if err := bridge.CheckSave(b); err != nil {
		a.logf("analysis: the save file is no setups save, or larger than %d bytes (%d bytes)", bridge.MaxSaveBytes, len(b))
		return nil
	}
	return b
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
	a.logf("analysis: %s", mcp.CutPaths(text))
	return nil, nil
}
