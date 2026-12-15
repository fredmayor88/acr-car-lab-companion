//go:build windows

// Command keepwindow shows only the window where the player sets how many minutes of driving the
// companion app keeps, for checks of the window without the app. It prints "ok <n>" or "cancel"
// on standard output when the window closes.
//
// Usage: keepwindow [start [language]]
//
// start is the value in the box when the window opens (default 25), language the code of the
// texts' language (default en).
package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/appicon"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/keepwindow"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
	"github.com/fredmayor88/acr-setup-studio-companion/internal/telemetry"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	start, code := telemetry.DefaultKeepMinutes, ""
	switch len(args) {
	case 0:
	case 1, 2:
		n, err := strconv.Atoi(args[0])
		if len(args) == 2 {
			code = args[1]
		}
		if err != nil || code != "" && !lang.Known(code) {
			fmt.Fprintln(os.Stderr, "usage: keepwindow [start [language]]")
			return 2
		}
		start = n
	default:
		fmt.Fprintln(os.Stderr, "usage: keepwindow [start [language]]")
		return 2
	}

	type result struct {
		value int
		ok    bool
		err   error
	}
	done := make(chan result, 1)
	w := &keepwindow.Window{
		Title: "ACR Setup Studio Companion",
		Icon:  appicon.ICO,
		Log:   func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) },
	}
	w.Show(lang.Pick(code, nil).Texts, start, func(value int, ok bool, err error) { done <- result{value, ok, err} })
	r := <-done
	switch {
	case r.err != nil:
		fmt.Fprintln(os.Stderr, "could not show the window:", r.err)
		return 1
	case r.ok:
		fmt.Printf("ok %d\n", r.value)
	default:
		fmt.Println("cancel")
	}
	return 0
}
