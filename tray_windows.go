//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/appicon"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/applog"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/autostart"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/bridge"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/game"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/howto"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/keepwindow"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/runs"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/settings"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

func messageBox(text string, failure bool) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	icon := uint32(windows.MB_ICONINFORMATION)
	if failure {
		icon = windows.MB_ICONWARNING
	}
	windows.MessageBox(0, t, c, windows.MB_OK|icon)
}

// showFailure shows what say gives in a warning box, in the program's language, and writes it to
// the log, whose own texts are always in English.
func showFailure(lg *applog.Log, say func(t lang.Texts) string) {
	lg.Printf("failed: %s", say(lang.English))
	messageBox(say(texts()), true)
}

// clipText is what "Copy recent log lines" puts on the clipboard.
func clipText(version, winVersion, recent string) string {
	return title + " " + version + " on Windows " + winVersion + "\n" + recent
}

func winVersion() string {
	major, minor, build := windows.RtlGetNtVersionNumbers()
	return fmt.Sprintf("%d.%d.%d", major, minor, build)
}

func copyLog(lg *applog.Log) {
	if err := copyText(clipText(version, winVersion(), lg.Recent(200))); err != nil {
		reason := strings.TrimSuffix(err.Error(), ".") // Windows texts end in a full stop already
		showFailure(lg, func(t lang.Texts) string { return fmt.Sprintf(t.NotCopied, reason, lg.Path()) })
		return
	}
	messageBox(texts().LogCopied, false)
}

func open(target string) { shellOpen(target, "") }

// shellOpen starts file (a program, folder or URL) with params. The error says only whether
// it could be started.
func shellOpen(file, params string) error {
	f, _ := windows.UTF16PtrFromString(file)
	op, _ := windows.UTF16PtrFromString("open")
	var p *uint16
	if params != "" {
		p, _ = windows.UTF16PtrFromString(params)
	}
	return windows.ShellExecute(0, op, f, p, nil, windows.SW_SHOWNORMAL)
}

// explorerTarget is what to start to show the log: Explorer with the file selected, or
// the log's folder when there is no file yet.
func explorerTarget(logPath string, exists bool) (file, params string) {
	if exists {
		return "explorer.exe", `/select,"` + logPath + `"`
	}
	return filepath.Dir(logPath), ""
}

func showLog(lg *applog.Log) {
	_, err := os.Stat(lg.Path())
	if err := shellOpen(explorerTarget(lg.Path(), err == nil)); err != nil {
		reason := strings.TrimSuffix(winReason(err).Error(), ".")
		showFailure(lg, func(t lang.Texts) string { return fmt.Sprintf(t.NoExplorer, reason, lg.Path()) })
		return
	}
	lg.Printf("log shown in Explorer")
}

func gameLine(t lang.Texts, running bool, err error) string {
	switch {
	case err != nil:
		return t.GameUnknown
	case running:
		return t.GameRunning
	}
	return t.GameClosed
}

// keepLineText is the menu's line for the minutes of driving kept: it opens the window that sets them.
func keepLineText(t lang.Texts, minutes int) string {
	return fmt.Sprintf(t.DrivingKept, minutes)
}

// keeper is what the "Driving kept" line needs: the recorder, the folder of the settings file
// and the settings at start (all of them, so saving one keeps the others).
type keeper struct {
	rec *telemetry.Recorder
	dir string
	set settings.Settings
}

// failureReason is the underlying cause of err for a failure box, in plain words: the innermost
// of the wrapped errors (no paths, no step), without its final full stop. The log gets the whole
// error.
func failureReason(err error) string {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	return strings.TrimSuffix(winReason(err).Error(), ".") // Windows texts end in a full stop already
}

// saveFailure is the text shown when the minutes setting cannot be saved.
func saveFailure(t lang.Texts, err error, minutes int) string {
	return fmt.Sprintf(t.MinutesNotSaved, failureReason(err), minutes)
}

// runsSaveFailure is the text shown when the runs folder setting cannot be saved.
func runsSaveFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.RunsNotSaved, failureReason(err))
}

// langSaveFailure is the text shown when the language setting cannot be saved.
func langSaveFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.LanguageNotSaved, failureReason(err))
}

// mcpSaveFailure is the text shown when the MCP setting cannot be saved.
func mcpSaveFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.MCPNotSaved, failureReason(err))
}

// mcpNext is the value a click on the MCP line saves: the opposite of the mark.
func mcpNext(shown bool) bool { return !shown }

// mcpOutcome is what a click on the MCP line does once the value was saved or not.
type mcpOutcome struct {
	mark  bool   // the mark the line shows afterwards
	saved bool   // the setting changed
	log   string // the log line (the whole error when not saved)
	box   bool   // show MCPNotSaved
}

// mcpClick decides the outcome of a click: shown is the mark before it, next the value that was
// tried (mcpNext(shown)), err the result of saving it. Not saved: the mark stays as it was.
func mcpClick(shown, next bool, err error) mcpOutcome {
	if err != nil {
		return mcpOutcome{mark: shown, log: fmt.Sprintf("settings: could not save: %v", err), box: true}
	}
	if next {
		return mcpOutcome{mark: true, saved: true, log: "MCP: on"}
	}
	return mcpOutcome{mark: false, saved: true, log: "MCP: off"}
}

// howToFailure is the text shown when the instructions cannot be written or opened.
func howToFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.HowToNotOpened, failureReason(err))
}

// howToLog is the log line for that failure: the cause only, never a path (the exe's, or the
// user folder in the file's).
func howToLog(err error) string {
	return "instructions: could not open them: " + failureReason(err)
}

// startFailure is the text shown when the start with Windows setting cannot be changed or read.
func startFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.StartNotChanged, failureReason(err))
}

// startCheck is the outcome of one periodic read of the start with Windows setting.
type startCheck struct {
	mark    bool // the mark the line shows after the read
	change  bool // mark differs from what the line showed
	logErr  bool // the read failed and the read before it did not: log it, once
	failing bool // the read failed; give it to the next call
}

// checkStart decides the start with Windows mark after a periodic read, so the mark follows
// Windows (the Startup apps list included) while the program runs. shown is what the line
// shows, failing whether the read before failed, on and err the answer of this read. A failed
// read leaves the mark as it is and is logged only when the read before did not fail.
func checkStart(shown, failing, on bool, err error) startCheck {
	if err != nil {
		return startCheck{mark: shown, logErr: !failing, failing: true}
	}
	return startCheck{mark: on, change: on != shown}
}

// pickFailure is the text shown when the folder picker cannot be opened.
func pickFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.PickerNotOpened, failureReason(err))
}

// openRunsFailure is the text shown when the runs folder cannot be made to open it.
func openRunsFailure(t lang.Texts, err error) string {
	return fmt.Sprintf(t.RunsNotOpened, failureReason(err))
}

// sameDir reports whether a and b name the same folder, as Windows compares names: without
// letter case, and with a final backslash or a "." making no difference.
func sameDir(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// storedRunsDir is the runsDir to save for the chosen folder: "" when it is the default
// folder def, so the setting follows the default if it moves.
func storedRunsDir(chosen, def string) string {
	if def != "" && sameDir(chosen, def) {
		return ""
	}
	return chosen
}

// runsLines is what the runs folder lines need: the folder (nil: the lines are disabled) and
// the default folder ("" when it is not known).
type runsLines struct {
	folder *runs.Folder
	def    string
}

// runTray shows the icon and blocks until Quit. onQuit runs once, before the icon goes.
func runTray(ctx context.Context, backupDir string, lg *applog.Log, keep keeper, rl runsLines, onQuit func()) {
	systray.Run(func() {
		systray.SetIcon(appicon.ICO)
		systray.SetTooltip(title)

		header := systray.AddMenuItem(title+" "+version, "")
		header.Disable()
		running, runningErr := game.Running()
		status := systray.AddMenuItem(gameLine(texts(), running, runningErr), "")
		status.Disable()
		keepLine := systray.AddMenuItem(keepLineText(texts(), keep.set.KeepMinutes), "")
		exe, exeErr := os.Executable()
		startOn, startFailing := false, false
		if exeErr == nil {
			var err error
			if startOn, err = autostart.Default().Enabled(exe); err != nil {
				lg.Printf("start with Windows: could not read it: %v", err)
				startFailing = true
			}
		}
		startLine := systray.AddMenuItemCheckbox(texts().StartWithWin, "", startOn)
		mcpLine := systray.AddMenuItemCheckbox(texts().EnableMCP, "", keep.set.MCP)
		howLine := systray.AddMenuItem(texts().HowToLine, "")
		langs := addLanguages(ctx, keep.set.Language)
		site := systray.AddMenuItem(texts().OpenSite, "")
		backups := systray.AddMenuItem(texts().OpenBackups, "")
		runsLine := systray.AddMenuItem(texts().SelectRuns, "")
		openRuns := systray.AddMenuItem(texts().OpenRuns, "")
		if rl.folder == nil {
			runsLine.Disable()
			openRuns.Disable()
		}
		copyLines := systray.AddMenuItem(texts().CopyLog, "")
		showFile := systray.AddMenuItem(texts().ShowLog, "")
		quit := systray.AddMenuItem(texts().Quit, "")

		// The window's goroutine hands an accepted value to the loop below, which alone changes
		// the length, the menu line and the file.
		window := &keepwindow.Window{Title: title, Icon: appicon.ICO, Log: lg.Printf}
		kept := make(chan int)
		minutes := keep.set.KeepMinutes

		// The same for the runs folder: the picker's goroutine hands the chosen folder to the loop.
		picker := &folderPicker{show: pickFolder}
		chosen := make(chan string)

		go func() {
			tick := time.NewTicker(2 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					running, err := game.Running()
					status.SetTitle(gameLine(texts(), running, err))
					if exeErr == nil {
						// The mark follows Windows: the program can be turned off in the Startup apps
						// list while it runs.
						on, err := autostart.Default().Enabled(exe)
						c := checkStart(startLine.Checked(), startFailing, on, err)
						startFailing = c.failing
						if c.logErr {
							lg.Printf("start with Windows: could not read it: %v", err)
						}
						if c.change && c.mark {
							startLine.Check()
						} else if c.change {
							startLine.Uncheck()
						}
					}
				case <-keepLine.ClickedCh:
					window.Show(texts(), minutes, func(value int, ok bool, err error) {
						if err != nil {
							lg.Printf("keep window: could not show it: %v", err)
							return
						}
						if ok {
							select {
							case kept <- value:
							case <-ctx.Done():
							}
						}
					})
				case n := <-kept:
					if n == minutes {
						break
					}
					lg.Printf("keep minutes: %d -> %d", minutes, n)
					keep.rec.SetKeepMinutes(n)
					minutes = n
					keep.set.KeepMinutes = n
					keepLine.SetTitle(keepLineText(texts(), n))
					if err := settings.Save(keep.dir, keep.set); err != nil {
						// The log gets the whole error (which file, which step); the box only the cause.
						// The box waits for OK; the menu keeps working.
						lg.Printf("settings: could not save: %v", err)
						go showFailure(lg, func(t lang.Texts) string { return saveFailure(t, err, n) })
					}
				case <-startLine.ClickedCh:
					err := exeErr
					if err == nil {
						err = autostart.Default().Set(exe, !startLine.Checked())
					}
					var now bool
					if err == nil {
						now, err = autostart.Default().Enabled(exe)
					}
					if err != nil {
						lg.Printf("start with Windows: %v", err)
						go showFailure(lg, func(t lang.Texts) string { return startFailure(t, err) })
						break
					}
					startFailing = false // a later failing tick is logged again
					if now {
						startLine.Check()
						lg.Printf("start with Windows: on")
					} else {
						startLine.Uncheck()
						lg.Printf("start with Windows: off")
					}
				case <-mcpLine.ClickedCh:
					next := mcpNext(keep.set.MCP)
					try := keep.set
					try.MCP = next
					err := settings.Save(keep.dir, try)
					o := mcpClick(keep.set.MCP, next, err)
					if o.saved {
						keep.set = try
					}
					if o.mark {
						mcpLine.Check()
					} else {
						mcpLine.Uncheck()
					}
					lg.Printf("%s", o.log)
					if o.box {
						go showFailure(lg, func(t lang.Texts) string { return mcpSaveFailure(t, err) })
					}
				case <-howLine.ClickedCh:
					err := exeErr
					if err == nil {
						var path string
						if path, err = howto.Write(keep.dir, howto.Text(texts(), exe)); err == nil {
							err = shellOpen(path, "")
						}
					}
					if err != nil {
						lg.Printf("%s", howToLog(err))
						go showFailure(lg, func(t lang.Texts) string { return howToFailure(t, err) })
						break
					}
					lg.Printf("instructions: opened")
				case code := <-langs.clicked:
					if code == keep.set.Language {
						break
					}
					keep.set.Language = code
					setTexts(code)
					t := texts()
					running, err := game.Running()
					status.SetTitle(gameLine(t, running, err))
					keepLine.SetTitle(keepLineText(t, minutes))
					startLine.SetTitle(t.StartWithWin)
					mcpLine.SetTitle(t.EnableMCP)
					howLine.SetTitle(t.HowToLine)
					langs.show(t, code)
					site.SetTitle(t.OpenSite)
					backups.SetTitle(t.OpenBackups)
					runsLine.SetTitle(t.SelectRuns)
					openRuns.SetTitle(t.OpenRuns)
					copyLines.SetTitle(t.CopyLog)
					showFile.SetTitle(t.ShowLog)
					quit.SetTitle(t.Quit)
					lg.Printf("language: %s", langLogWord(code))
					if err := settings.Save(keep.dir, keep.set); err != nil {
						lg.Printf("settings: could not save: %v", err)
						go showFailure(lg, func(t lang.Texts) string { return langSaveFailure(t, err) })
					}
				case <-site.ClickedCh:
					open(bridge.SiteOrigin + "/")
				case <-backups.ClickedCh:
					os.MkdirAll(backupDir, 0o755)
					open(backupDir)
				case <-runsLine.ClickedCh:
					if rl.folder == nil {
						break
					}
					picker.pick(texts().ChooseRuns, rl.folder.Dir(), func(dir string, ok bool, err error) {
						if err != nil {
							lg.Printf("runs folder: could not open the picker: %v", err)
							showFailure(lg, func(t lang.Texts) string { return pickFailure(t, err) }) // on the picker's goroutine: the menu keeps working
							return
						}
						if ok {
							select {
							case chosen <- dir:
							case <-ctx.Done():
							}
						}
					})
				case dir := <-chosen:
					old := rl.folder.Dir()
					if sameDir(dir, old) {
						break
					}
					rl.folder.SetDir(dir)
					lg.Printf("runs folder: changed") // never the path: it can hold the user name
					if err := rl.folder.Make(); err != nil {
						lg.Printf("runs folder: could not make it: %s", failureReason(err))
					}
					keep.set.RunsDir = storedRunsDir(dir, rl.def)
					if err := settings.Save(keep.dir, keep.set); err != nil {
						lg.Printf("settings: could not save: %v", err)
						go showFailure(lg, func(t lang.Texts) string { return runsSaveFailure(t, err) })
					}
				case <-openRuns.ClickedCh:
					if rl.folder == nil {
						break
					}
					if err := rl.folder.Make(); err != nil {
						lg.Printf("runs folder: could not make it: %s", failureReason(err))
						go showFailure(lg, func(t lang.Texts) string { return openRunsFailure(t, err) }) // the box waits for OK; the menu keeps working
						break
					}
					open(rl.folder.Dir())
				case <-copyLines.ClickedCh:
					go copyLog(lg) // its message box waits for OK; the menu keeps working
				case <-showFile.ClickedCh:
					go showLog(lg)
				case <-quit.ClickedCh:
					lg.Printf("quit")
					window.Close()
					onQuit()
					systray.Quit()
					return
				}
			}
		}()
	}, nil)
}
