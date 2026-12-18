//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/analysis"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/applog"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/bridge"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/game"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/guide"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/mcp"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/settings"
)

// isMCPArg tells the arguments that start the MCP server.
func isMCPArg(a string) bool { return a == "--mcp" || a == "-mcp" }

// wantsMCP tells whether the program was started as the MCP server of an AI program: --mcp or -mcp among args.
func wantsMCP(args []string) bool {
	for _, a := range args {
		if isMCPArg(a) {
			return true
		}
	}
	return false
}

// ignoredArgsText is the log line for the arguments --mcp ignores (all but --mcp itself), "" for none. It counts them
// only: an argument can hold a path.
func ignoredArgsText(args []string) string {
	n := 0
	for _, a := range args {
		if !isMCPArg(a) {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "1 other argument was ignored"
	}
	return fmt.Sprintf("%d other arguments were ignored", n)
}

// mcpPlaces are the folders and the file the MCP server reads: main gives the real ones, the process test its own.
type mcpPlaces struct {
	appDir      string // the settings file, and mcp.log beside the app's log
	defaultRuns string // the runs folder when the settings name none ("": none)
	saveFile    string // the game's setups save file ("": none)
	backupDir   string // the backups folder, the tray app's ("": none, and then no writing)
}

// realMCPPlaces are the app's own folder, the default runs folder, the game's save file and the backups folder. One
// that cannot be found is "": the server still answers, without it.
func realMCPPlaces() mcpPlaces {
	var p mcpPlaces
	p.appDir, _ = game.AppDir()
	p.defaultRuns, _ = game.DefaultRunsDir()
	if dir, err := game.SaveDir(); err == nil {
		p.saveFile = filepath.Join(dir, bridge.SaveName)
	}
	p.backupDir, _ = game.BackupDir()
	return p
}

// mcpHost is where the analysis reads and writes: the runs folder of the settings (runsSetting, read at every
// question) or the default one, and the save file. With the save file and the backups folder known, it writes the
// save as the tray app does: through a Store on the same folders, never while the game runs (game.Running).
func mcpHost(p mcpPlaces, runsSetting func() string) analysis.Host {
	h := analysis.Host{
		RunsDir: func() string {
			if dir := runsSetting(); dir != "" {
				return dir
			}
			return p.defaultRuns
		},
		SaveFile: p.saveFile,
	}
	if p.saveFile != "" && p.backupDir != "" {
		h.Store = &bridge.Store{SaveDir: filepath.Dir(p.saveFile), BackupDir: p.backupDir, Now: time.Now}
		h.GameRunning = game.Running
	}
	return h
}

// mcpHidden is the app log's hide map (its folders, hidden anywhere); mcpWords are the Windows user name and the
// profile folder's name, hidden as whole words: an error text without any path can still hold them.
func mcpHidden() map[string]string { return hidden() }

func mcpWords() map[string]string { return userWords(os.Getenv("USERNAME"), os.Getenv("USERPROFILE")) }

// userWords maps user and the last part of profile to %USERNAME%, leaving out what is empty.
func userWords(user, profile string) map[string]string {
	out := map[string]string{}
	if user != "" {
		out[user] = "%USERNAME%"
	}
	if profile != "" {
		if name := filepath.Base(profile); name != "." && name != `\` && name != "/" {
			out[name] = "%USERNAME%"
		}
	}
	return out
}

// serveMCP is the program started with --mcp: the MCP server of an AI program on in and out, until in closes. It
// runs beside the tray app and without it, opens no window, makes no sound, listens on no port, and writes nothing
// but MCP messages to out. The settings are read at every call, so the tray's checkbox and runs folder count at
// once. It gives the exit code.
func serveMCP(in io.Reader, out io.Writer, args []string, p mcpPlaces, files fs.FS, hide, words map[string]string) int {
	lg := applog.OpenHiding(p.appDir, "mcp", time.Now, hide, words)
	defer lg.Close()
	if text := ignoredArgsText(args); text != "" {
		lg.Printf("mcp: %s", text)
	}
	load := func() settings.Settings {
		s, _ := settings.Load(p.appDir) // what is wrong with the file: the tray app logs it
		return s
	}
	a, err := analysis.New(files, mcpHost(p, func() string { return load().RunsDir }), lg.Printf)
	if err != nil {
		lg.Printf("mcp could not start: %s", mcp.LogText(err))
		return 1
	}
	inputEnded := make(chan struct{})
	served := make(chan error, 1)
	go func() {
		served <- mcp.Serve(context.Background(), &endReader{r: in, ended: inputEnded}, out, mcp.Options{
			Version:      version,
			Enabled:      func() bool { return load().MCP },
			MenuName:     func() string { return lang.Pick(load().Language, systemLanguages()).Texts.EnableMCP },
			Analysis:     guide.With(a),
			Logf:         lg.Printf,
			Instructions: guide.Instructions(),
			Skills:       []mcp.Skill{guide.Skill()},
		})
	}()
	var timeUp <-chan time.Time
	for {
		select {
		case err := <-served:
			a.Close()
			if err != nil {
				return 1 // Serve logged why
			}
			return 0
		case <-inputEnded:
			inputEnded, timeUp = nil, time.After(outputWait)
		case <-timeUp:
			// Serve still writes an answer nobody reads: the process ends without it, and without closing the
			// analysis, which may be in a calculation
			lg.Printf("mcp ended: the output was not read for %s after the input closed", outputWait)
			return 0
		}
	}
}

// outputWait is how long the process still writes its answers after the input closed. The client reads them in that
// time, or no longer reads at all.
const outputWait = 5 * time.Second

// endReader is r, and closes ended when r ends (at its end or with an error).
type endReader struct {
	r     io.Reader
	ended chan struct{}
	once  sync.Once
}

func (e *endReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil {
		e.once.Do(func() { close(e.ended) })
	}
	return n, err
}
