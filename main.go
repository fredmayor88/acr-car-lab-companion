//go:build windows

// Command acr-car-lab-companion lets the ACR Car Lab web page read and write the game's setups save file.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-car-lab-companion/internal/bridge"
	"github.com/fredmayor88/acr-car-lab-companion/internal/game"
)

var version = "dev"

const title = "ACR Car Lab Companion"

func main() {
	dev := flag.Bool("dev", false, "also answer pages served from localhost")
	flag.Parse()

	name, _ := windows.UTF16PtrFromString(`Local\acr-car-lab-companion`)
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			messageBox(title+" is already running. Its icon is next to the clock. If you do not see it, click the small arrow (^) next to the clock.", false)
			os.Exit(0)
		}
		messageBox("Could not start: "+err.Error(), true)
		os.Exit(1)
	}
	defer windows.CloseHandle(mutex)

	saveDir, err := game.SaveDir()
	if err != nil {
		messageBox("Could not find the game's save folder: " + err.Error(), true)
		os.Exit(1)
	}
	backupDir, err := game.BackupDir()
	if err != nil {
		messageBox("Could not find the backups folder: " + err.Error(), true)
		os.Exit(1)
	}

	ln, port := listen()
	if ln == nil {
		messageBox(fmt.Sprintf("%s could not start: ports %d, %d and %d are all in use.",
			title, bridge.Ports[0], bridge.Ports[1], bridge.Ports[2]), true)
		os.Exit(1)
	}

	handler := bridge.NewHandler(bridge.Config{
		Store:       &bridge.Store{SaveDir: saveDir, BackupDir: backupDir, Now: time.Now},
		Version:     version,
		Port:        port,
		Dev:         *dev,
		GameRunning: game.Running,
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(ln)

	ctx, stop := context.WithCancel(context.Background())
	runTray(ctx, backupDir, func() {
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	})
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
