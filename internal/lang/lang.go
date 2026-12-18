// Package lang holds the program's texts in each of its languages, and picks the language. It
// makes no Windows calls.
//
// The languages, their codes, their names and their order are those of the website (LANGS in its
// js/i18n.js). The log is not translated: it is always in English.
package lang

import "strings"

// Lang is one language: its code (the website's), its name in the language itself, its texts.
type Lang struct {
	Code  string
	Name  string
	Texts Texts
}

// Texts are the texts a player reads. A comment names what a text's %s and %d stand for; every
// translation has them in that order.
type Texts struct {
	// The tray menu.
	GameUnknown   string
	GameRunning   string
	GameClosed    string
	DrivingKept   string // minutes
	StartWithWin  string
	EnableMCP     string
	Language      string
	SystemDefault string
	OpenSite      string
	OpenBackups   string
	SelectRuns    string
	OpenRuns      string
	CopyLog       string
	ShowLog       string
	Quit          string

	// The window of the minutes kept.
	KeepLabel string
	KeepNote1 string
	KeepNote2 string
	OK        string
	Cancel    string

	// The folder picker's title.
	ChooseRuns string

	// Boxes.
	AlreadyRunning string // the program's name
	LogCopied      string
	Help           string

	// Warning boxes. A reason is the error's own text: Windows' (in the language Windows gives it), or
	// in a few rare cases the program's, in English.
	UnrecognizedOne  string // the option
	UnrecognizedMore string // the options
	NotStarted       string // the reason
	NoSaveFolder     string // the reason
	NoBackupsFolder  string // the reason
	PortsInUse       string // the program's name, three port numbers
	NotCopied        string // the reason, the log file's path
	NoExplorer       string // the reason, the log file's path
	MinutesNotSaved  string // the reason, the minutes
	RunsNotSaved     string // the reason
	LanguageNotSaved string // the reason
	MCPNotSaved      string // the reason
	StartNotChanged  string // the reason
	PickerNotOpened  string // the reason
	RunsNotOpened    string // the reason

	// The instructions file (internal/howto): each sentence is one text.
	HowToLine              string // the tray line
	HowToNotOpened         string // the reason
	HowToTitle             string
	HowToTurnOn            string // the checkbox's name (EnableMCP)
	HowToAdd               string
	HowToRestart           string
	HowToAsk               string
	HowToPrompt1           string // an example question, in the language
	HowToPrompt2           string // an example question, in the language
	HowToChatGPT           string
	HowToChatGPTFields     string
	HowToClaudeDesktop     string
	HowToClaudeDesktopFile string
	HowToClaudeDesktopNote string
	HowToClaudeFileShort   string
	HowToClaudeFileInstall string
	HowToClaudeFileCopy    string
	HowToClaudeFileOne     string
	HowToClaudeCode        string
	HowToOther             string
	HowToOtherText         string
	HowToGood              string
	HowToGood1             string
	HowToGood2             string
	HowToGoodSave          string
	HowToGood3             string
	HowToGood4             string
}

// All are the languages, English first, in the order of the menu.
func All() []Lang {
	return []Lang{
		{"en", "English", English},
		{"es", "Español", spanish},
		{"ja", "日本語", japanese},
		{"fr", "Français", french},
		{"de", "Deutsch", german},
		{"it", "Italiano", italian},
		{"zh", "简体中文", chinese},
	}
}

// Known reports whether code is one of the languages' codes.
func Known(code string) bool {
	for _, l := range All() {
		if l.Code == code {
			return true
		}
	}
	return false
}

// Pick gives the language to use: the chosen one, or for "" the first of the system's languages
// that the program has, or English. Only the part of a system language before the "-" counts, so
// any Chinese gets Simplified Chinese, as on the website.
func Pick(chosen string, system []string) Lang {
	all := All()
	for _, code := range append([]string{chosen}, system...) {
		code, _, _ = strings.Cut(code, "-")
		for _, l := range all {
			if strings.EqualFold(l.Code, code) {
				return l
			}
		}
	}
	return all[0]
}
