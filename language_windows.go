//go:build windows

package main

import (
	"context"
	"sync/atomic"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
)

// inUse are the texts of the language in use: set at start, and by the menu's Language list.
var inUse atomic.Pointer[lang.Texts]

// texts are the texts of the language in use. Safe to call from any goroutine.
func texts() lang.Texts {
	if t := inUse.Load(); t != nil {
		return *t
	}
	return lang.English
}

// setTexts puts the language chosen in force: a code of lang.All, or "" for the system's.
func setTexts(chosen string) {
	t := lang.Pick(chosen, systemLanguages()).Texts
	inUse.Store(&t)
}

// systemLanguages are the display languages of Windows for this user, the preferred one first;
// none when Windows does not say.
func systemLanguages() []string {
	l, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return l
}

// langLogWord is the language setting for the log: the language in use, and whether it is the
// system's.
func langLogWord(chosen string) string {
	word := lang.Pick(chosen, systemLanguages()).Code
	if chosen == "" {
		word += "(system)"
	}
	return word
}

// languages is the menu's Language line and the list it opens: the system's language, then every
// language of the program under its own name, with a check mark on the one chosen.
type languages struct {
	line    *systray.MenuItem
	items   map[string]*systray.MenuItem // by code; "" is the system's
	clicked chan string                  // the code of each clicked line
}

// addLanguages adds the line and its list to the menu, with chosen checked. The clicks stop when
// ctx ends.
func addLanguages(ctx context.Context, chosen string) languages {
	l := languages{
		line:    systray.AddMenuItem(texts().Language, ""),
		items:   map[string]*systray.MenuItem{},
		clicked: make(chan string),
	}
	add := func(code, name string) {
		item := l.line.AddSubMenuItemCheckbox(name, "", code == chosen)
		l.items[code] = item
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-item.ClickedCh:
					select {
					case l.clicked <- code:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	add("", texts().SystemDefault)
	for _, one := range lang.All() {
		add(one.Code, one.Name)
	}
	return l
}

// show writes the line and the list in t's language, with chosen checked.
func (l languages) show(t lang.Texts, chosen string) {
	l.line.SetTitle(t.Language)
	l.items[""].SetTitle(t.SystemDefault)
	for code, item := range l.items {
		if code == chosen {
			item.Check()
		} else {
			item.Uncheck()
		}
	}
}
