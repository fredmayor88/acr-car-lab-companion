//go:build windows

package main

import (
	"context"
	_ "embed"
	"os"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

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
func runTray(ctx context.Context, backupDir string, onQuit func()) {
	systray.Run(func() {
		systray.SetIcon(iconData)
		systray.SetTooltip(title)

		header := systray.AddMenuItem(title+" "+version, "")
		header.Disable()
		status := systray.AddMenuItem(gameLine(game.Running()), "")
		status.Disable()
		site := systray.AddMenuItem("Open ACR Car Lab", "")
		backups := systray.AddMenuItem("Open the backups folder", "")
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
				case <-quit.ClickedCh:
					onQuit()
					systray.Quit()
					return
				}
			}
		}()
	}, nil)
}
