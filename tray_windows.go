//go:build windows

package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-car-lab-companion/internal/applog"
	"github.com/fredmayor88/acr-car-lab-companion/internal/bridge"
	"github.com/fredmayor88/acr-car-lab-companion/internal/game"
)

//go:embed icon.ico
var iconData []byte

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

// runTray shows the icon and blocks until Quit. onQuit runs once, before the icon goes.
func runTray(ctx context.Context, backupDir string, lg *applog.Log, onQuit func()) {
	systray.Run(func() {
		systray.SetIcon(iconData)
		systray.SetTooltip(title)

		header := systray.AddMenuItem(title+" "+version, "")
		header.Disable()
		status := systray.AddMenuItem(gameLine(game.Running()), "")
		status.Disable()
		site := systray.AddMenuItem("Open ACR Car Lab", "")
		backups := systray.AddMenuItem("Open the backups folder", "")
		copyLines := systray.AddMenuItem("Copy recent log lines", "")
		showFile := systray.AddMenuItem("Show the log file in Explorer", "")
		quit := systray.AddMenuItem("Quit", "")

		go func() {
			tick := time.NewTicker(2 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					status.SetTitle(gameLine(game.Running()))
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
					onQuit()
					systray.Quit()
					return
				}
			}
		}()
	}, nil)
}
