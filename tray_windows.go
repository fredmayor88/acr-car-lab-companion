//go:build windows

package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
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

func open(target string) {
	t, _ := windows.UTF16PtrFromString(target)
	op, _ := windows.UTF16PtrFromString("open")
	windows.ShellExecute(0, op, t, nil, nil, windows.SW_SHOWNORMAL)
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
