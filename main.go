//go:build windows

// Command acr-car-lab-companion lets the ACR Car Lab web page read and write the game's setups save file.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-car-lab-companion/internal/applog"
	"github.com/fredmayor88/acr-car-lab-companion/internal/bridge"
	"github.com/fredmayor88/acr-car-lab-companion/internal/game"
)

var version = "dev"

const title = "ACR Car Lab Companion"

func main() {
	appDir, _ := game.AppDir() // on error "": the log does not open, and BackupDir below reports it
	lg := applog.Open(appDir, time.Now, hidden())
	defer lg.Close()

	name, _ := windows.UTF16PtrFromString(`Local\acr-car-lab-companion`)
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			lg.Printf("second start: already running")
			messageBox(title+" is already running. Its icon is next to the clock. If you do not see it, click the small arrow (^) next to the clock.", false)
			os.Exit(0)
		}
		fail(lg, "Could not start: "+err.Error(), 1)
	}
	defer windows.CloseHandle(mutex)

	dev, ok := parseArgs(os.Args[1:])
	if !ok {
		fail(lg, unknownOption(os.Args[1:]), 2)
	}

	saveDir, err := game.SaveDir()
	if err != nil {
		fail(lg, "Could not find the game's save folder: "+err.Error(), 1)
	}
	backupDir, err := game.BackupDir()
	if err != nil {
		fail(lg, "Could not find the backups folder: "+err.Error(), 1)
	}

	ln, port := listen()
	if ln == nil {
		fail(lg, fmt.Sprintf("%s could not start: ports %d, %d and %d are all in use.",
			title, bridge.Ports[0], bridge.Ports[1], bridge.Ports[2]), 1)
	}
	lg.Printf("started version=%s port=%d dev=%t", version, port, dev)
	lg.Printf("save folder: %s", saveDir)
	lg.Printf("backups folder: %s", backupDir)

	handler := bridge.NewHandler(bridge.Config{
		Store:       &bridge.Store{SaveDir: saveDir, BackupDir: backupDir, Now: time.Now},
		Version:     version,
		Port:        port,
		Dev:         dev,
		GameRunning: game.Running,
		Log:         lg.Printf,
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(ln)

	ctx, stop := context.WithCancel(context.Background())
	runTray(ctx, backupDir, lg, func() {
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	})
}

// parseArgs accepts no arguments, or exactly one: --dev or -dev.
func parseArgs(args []string) (dev bool, ok bool) {
	switch {
	case len(args) == 0:
		return false, true
	case len(args) == 1 && (args[0] == "--dev" || args[0] == "-dev"):
		return true, true
	}
	return false, false
}

func unknownOption(args []string) string {
	return fmt.Sprintf(`%s did not start: it does not know the option "%s". The only option is --dev.`,
		title, strings.Join(args, " "))
}

// hidden maps the user's own folders to their variable names, so the log carries no user name.
func hidden() map[string]string {
	hide := map[string]string{}
	for _, v := range []string{"LOCALAPPDATA", "USERPROFILE"} {
		if dir := os.Getenv(v); dir != "" {
			hide[dir] = "%" + v + "%"
		}
	}
	return hide
}

// fail shows and logs text, then exits with code.
func fail(lg *applog.Log, text string, code int) {
	showFailure(lg, text)
	os.Exit(code)
}

// listen binds the first free port of bridge.Ports on 127.0.0.1, or returns nil.
func listen() (net.Listener, int) {
	for _, port := range bridge.Ports {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			return ln, port
		}
	}
	return nil, 0
}
