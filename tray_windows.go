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

	"github.com/fredmayor88/acr-car-lab-companion/internal/appicon"
	"github.com/fredmayor88/acr-car-lab-companion/internal/applog"
	"github.com/fredmayor88/acr-car-lab-companion/internal/autostart"
	"github.com/fredmayor88/acr-car-lab-companion/internal/bridge"
	"github.com/fredmayor88/acr-car-lab-companion/internal/game"
	"github.com/fredmayor88/acr-car-lab-companion/internal/keepwindow"
	"github.com/fredmayor88/acr-car-lab-companion/internal/settings"
	"github.com/fredmayor88/acr-car-lab-companion/internal/telemetry"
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

// showFailure shows text in a warning box and writes it to the log.
func showFailure(lg *applog.Log, text string) {
	lg.Printf("failed: %s", text)
	messageBox(text, true)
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
		showFailure(lg, fmt.Sprintf("Could not copy the log: %s. The log file is %s.", reason, lg.Path()))
		return
	}
	messageBox("The recent log lines are copied. Paste them into your message.", false)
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
		showFailure(lg, fmt.Sprintf("Could not open Explorer: %s. The log file is %s.", reason, lg.Path()))
		return
	}
	lg.Printf("log shown in Explorer")
}

func gameLine(running bool, err error) string {
	switch {
	case err != nil:
		return "Game: unknown"
	case running:
		return "Game: running"
	}
	return "Game: closed"
}

// keeper is what the "Driving kept" line needs: the recorder, the folder of the settings file
// and the settings at start (all of them, so saving one keeps the others).
type keeper struct {
	rec *telemetry.Recorder
	dir string
	set settings.Settings
}

// saveFailure is the text shown when the setting cannot be saved. It gives only the underlying
// cause, in plain words: the innermost of the wrapped errors (no paths, no step); the log gets
// the whole error.
func saveFailure(err error, minutes int) string {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	reason := strings.TrimSuffix(winReason(err).Error(), ".") // Windows texts end in a full stop already
	return fmt.Sprintf("Could not save the setting: %s. The program keeps %d minutes of driving until it is closed.", reason, minutes)
}

// startFailure is the text shown when the start with Windows setting cannot be changed or
// read: the innermost cause, in plain words, as saveFailure gives it.
func startFailure(err error) string {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	reason := strings.TrimSuffix(winReason(err).Error(), ".") // Windows texts end in a full stop already
	return fmt.Sprintf("Could not change the start with Windows setting: %s.", reason)
}

// runTray shows the icon and blocks until Quit. onQuit runs once, before the icon goes.
func runTray(ctx context.Context, backupDir string, lg *applog.Log, keep keeper, onQuit func()) {
	systray.Run(func() {
		systray.SetIcon(appicon.ICO)
		systray.SetTooltip(title)

		header := systray.AddMenuItem(title+" "+version, "")
		header.Disable()
		status := systray.AddMenuItem(gameLine(game.Running()), "")
		status.Disable()
		keepLine := systray.AddMenuItem(keepwindow.MenuLine(keep.set.KeepMinutes), "")
		exe, exeErr := os.Executable()
		startOn := false
		if exeErr == nil {
			var err error
			if startOn, err = autostart.Default().Enabled(exe); err != nil {
				lg.Printf("start with Windows: could not read it: %v", err)
			}
		}
		startLine := systray.AddMenuItemCheckbox("Start with Windows", "", startOn)
		site := systray.AddMenuItem("Open ACR Car Lab", "")
		backups := systray.AddMenuItem("Open the backups folder", "")
		copyLines := systray.AddMenuItem("Copy recent log lines", "")
		showFile := systray.AddMenuItem("Show the log file in Explorer", "")
		quit := systray.AddMenuItem("Quit", "")

		// The window's goroutine hands an accepted value to the loop below, which alone changes
		// the length, the menu line and the file.
		window := &keepwindow.Window{Title: title, Icon: appicon.ICO, Log: lg.Printf}
		kept := make(chan int)
		minutes := keep.set.KeepMinutes

		go func() {
			tick := time.NewTicker(2 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					status.SetTitle(gameLine(game.Running()))
				case <-keepLine.ClickedCh:
					window.Show(minutes, func(value int, ok bool, err error) {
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
					keepLine.SetTitle(keepwindow.MenuLine(n))
					if err := settings.Save(keep.dir, keep.set); err != nil {
						// The log gets the whole error (which file, which step); the box only the cause.
						// The box waits for OK; the menu keeps working.
						lg.Printf("settings: could not save: %v", err)
						go showFailure(lg, saveFailure(err, n))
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
						go showFailure(lg, startFailure(err))
						break
					}
					if now {
						startLine.Check()
						lg.Printf("start with Windows: on")
					} else {
						startLine.Uncheck()
						lg.Printf("start with Windows: off")
					}
				case <-site.ClickedCh:
					open(bridge.SiteOrigin + "/")
				case <-backups.ClickedCh:
					os.MkdirAll(backupDir, 0o755)
					open(backupDir)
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
