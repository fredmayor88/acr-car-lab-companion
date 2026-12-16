// Package settings reads and writes the program's settings file, settings.json in the program's
// own folder. It makes no Windows calls of its own.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/renameover"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

// FileName is the name of the settings file in the program's folder.
const FileName = "settings.json"

// Settings is what the file holds.
type Settings struct {
	KeepMinutes int    `json:"keepMinutes"`        // minutes of driving kept, 15 to 60
	RunsDir     string `json:"runsDir,omitempty"`  // the runs folder; empty = the default folder
	Language    string `json:"language,omitempty"` // the language's code (lang.All); empty = the system's language
	MCP         bool   `json:"mcp,omitempty"`      // "Enable MCP (experimental)"; false = off
}

// Defaults are the settings when the file does not exist or cannot be used.
func Defaults() Settings {
	return Settings{KeepMinutes: telemetry.DefaultKeepMinutes}
}

// Load reads the settings from dir. Without a file it returns the defaults and no error. A file
// that cannot be read or parsed gives the defaults and an error that says why. Each key is checked
// by itself: a keepMinutes that is not a whole number from 15 to 60 (or is missing) gives the
// default minutes, a runsDir that is not an absolute path (or not a string) gives "", and so does a
// language the program does not have, and an mcp that is not true or false gives false. A missing
// mcp (a file written by an older version) is false, with no error. The other keys keep their
// values, and the error names every key that was not usable, joined with "; ". Keys other than
// these four are ignored.
func Load(dir string) (Settings, error) {
	if dir == "" {
		return Defaults(), errors.New("the program's folder is not known")
	}
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), fmt.Errorf("could not read %s: %w", FileName, err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return Defaults(), fmt.Errorf("%s is not a JSON object: %v", FileName, err)
	}
	s := Defaults()
	var problems []string
	if minutes, err := loadKeepMinutes(keys); err != nil {
		problems = append(problems, err.Error())
	} else {
		s.KeepMinutes = minutes
	}
	if raw, ok := keys["runsDir"]; ok {
		var d *string
		switch {
		// The value is not in the error: a path can hold the Windows user name.
		case json.Unmarshal(raw, &d) != nil:
			problems = append(problems, FileName+": runsDir is not text")
		case d != nil && *d != "" && !filepath.IsAbs(*d):
			problems = append(problems, FileName+": runsDir is not an absolute path")
		case d != nil:
			s.RunsDir = *d
		}
	}
	if raw, ok := keys["language"]; ok {
		var l *string
		switch {
		case json.Unmarshal(raw, &l) != nil:
			problems = append(problems, FileName+": language is not text")
		case l != nil && *l != "" && !lang.Known(*l):
			problems = append(problems, FileName+": language is not one the program has")
		case l != nil:
			s.Language = *l
		}
	}
	if raw, ok := keys["mcp"]; ok {
		var m *bool
		if json.Unmarshal(raw, &m) != nil || m == nil {
			problems = append(problems, FileName+": mcp is not true or false")
		} else {
			s.MCP = *m
		}
	}
	if len(problems) > 0 {
		return s, errors.New(strings.Join(problems, "; "))
	}
	return s, nil
}

// loadKeepMinutes gives the keepMinutes of the file's keys, or an error that says why not.
func loadKeepMinutes(keys map[string]json.RawMessage) (int, error) {
	raw, ok := keys["keepMinutes"]
	if !ok {
		return 0, fmt.Errorf("%s has no keepMinutes", FileName)
	}
	var m *float64
	if err := json.Unmarshal(raw, &m); err != nil || m == nil || *m != math.Trunc(*m) {
		return 0, fmt.Errorf("%s: keepMinutes is %s, not a whole number", FileName, raw)
	}
	if *m < telemetry.MinKeepMinutes || *m > telemetry.MaxKeepMinutes {
		return 0, fmt.Errorf("%s: keepMinutes is %s, not %d to %d", FileName, raw,
			telemetry.MinKeepMinutes, telemetry.MaxKeepMinutes)
	}
	return int(*m), nil
}

// syncFile writes a file's data through to the disk; tests replace it.
var syncFile = (*os.File).Sync

// Save writes s to dir, making the folder if needed: to a temporary file beside the old one,
// synced to the disk, then renamed over the old one. After a power loss the file is the old one
// or the new one, never empty.
func Save(dir string, s Settings) error {
	if dir == "" {
		return errors.New("the program's folder is not known")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err == nil {
		err = syncFile(tmp)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		// tried again for a moment while another process (the MCP server reads it at every call) has it open
		err = renameover.Rename(tmp.Name(), filepath.Join(dir, FileName))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
