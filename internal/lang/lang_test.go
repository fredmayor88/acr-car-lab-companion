package lang

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The website's languages: LANGS in its js/i18n.js. A language added there is added here too.
func TestTheLanguagesAreTheWebsites(t *testing.T) {
	var got [][2]string
	for _, l := range All() {
		got = append(got, [2]string{l.Code, l.Name})
	}
	want := [][2]string{{"en", "English"}, {"es", "Español"}, {"ja", "日本語"}, {"fr", "Français"},
		{"de", "Deutsch"}, {"it", "Italiano"}, {"zh", "简体中文"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("languages %v, want %v", got, want)
	}
}

// each calls f with every text of every language: its field, the English and the translation.
func each(t *testing.T, f func(code, field, en, text string)) {
	t.Helper()
	en := reflect.ValueOf(English)
	for _, l := range All() {
		v := reflect.ValueOf(l.Texts)
		for i := range v.NumField() {
			f(l.Code, v.Type().Field(i).Name, en.Field(i).String(), v.Field(i).String())
		}
	}
}

func TestEveryLanguageHasEveryText(t *testing.T) {
	// the words a language may write as English does
	same := map[string]bool{"OK": true}
	each(t, func(code, field, en, text string) {
		if strings.TrimSpace(text) == "" || text != strings.TrimSpace(text) {
			t.Errorf("%s %s = %q", code, field, text)
		}
		if code != "en" && text == en && !same[field] {
			t.Errorf("%s %s is the English: %q", code, field, text)
		}
	})
}

// The values go in by their order, so a translation has the English's %s and %d in its order.
func TestEveryTextTakesTheSameValues(t *testing.T) {
	verb := regexp.MustCompile(`%.`)
	each(t, func(code, field, en, text string) {
		if got, want := verb.FindAllString(text, -1), verb.FindAllString(en, -1); !slices.Equal(got, want) {
			t.Errorf("%s %s takes %v, the English %v: %q", code, field, got, want, text)
		}
	})
}

// What a translation must hold as the English has it: the limits, the program's options and file,
// the lines of the help, the dots of a line that opens something.
func TestEveryTextHoldsTheEnglishsFixedParts(t *testing.T) {
	fixed := regexp.MustCompile(`15|60|--dev|--help|--mcp|MCP|localhost|acr-setup-studio-companion\.exe|Windows|ACR Setup Studio|\^`)
	each(t, func(code, field, en, text string) {
		for _, part := range fixed.FindAllString(en, -1) {
			if !strings.Contains(text, part) {
				t.Errorf("%s %s has no %q: %q", code, field, part, text)
			}
		}
		if strings.Count(text, "\n") != strings.Count(en, "\n") {
			t.Errorf("%s %s: %d line breaks, the English has %d", code, field, strings.Count(text, "\n"), strings.Count(en, "\n"))
		}
		if strings.HasSuffix(en, "…") != strings.HasSuffix(text, "…") {
			t.Errorf("%s %s: %q for %q", code, field, text, en)
		}
		if strings.Contains(text, "&") { // Windows underlines the letter after it in a menu
			t.Errorf("%s %s has a &: %q", code, field, text)
		}
	})
}

func TestKnown(t *testing.T) {
	for _, l := range All() {
		if !Known(l.Code) {
			t.Errorf("Known(%q) = false", l.Code)
		}
	}
	for _, code := range []string{"", "pt", "EN", "de-DE", "English"} {
		if Known(code) {
			t.Errorf("Known(%q) = true", code)
		}
	}
}

func TestPick(t *testing.T) {
	for _, c := range []struct {
		chosen string
		system []string
		want   string
	}{
		{"", nil, "en"},
		{"", []string{"en-US"}, "en"},
		{"", []string{"de-DE"}, "de"},
		{"", []string{"DE-at", "fr-FR"}, "de"},
		{"", []string{"pt-BR", "es-MX", "en-US"}, "es"}, // the first one the program has
		{"", []string{"pl-PL"}, "en"},
		{"", []string{"pl-PL", "en-GB", "de-DE"}, "en"},
		{"", []string{"zh-Hans-CN"}, "zh"},
		{"", []string{"zh-TW"}, "zh"},
		{"", []string{"ja"}, "ja"},
		{"", []string{"", "-"}, "en"},
		{"fr", []string{"de-DE"}, "fr"}, // the chosen one wins
		{"en", []string{"de-DE"}, "en"},
		{"pt", []string{"de-DE"}, "de"}, // one the program does not have: the system's
	} {
		if got := Pick(c.chosen, c.system); got.Code != c.want {
			t.Errorf("Pick(%q, %q) = %s, want %s", c.chosen, c.system, got.Code, c.want)
		}
	}
}

// In French an ordinary space never stands before : ; ? ! or just inside « and ». Every text of the
// French set is checked (none holds a command, a path or an option line).
func TestFrenchUsesNoBreakSpaces(t *testing.T) {
	bad := regexp.MustCompile(`[ ][:;?!»]|«[ ]`)
	each(t, func(code, field, en, text string) {
		if code == "fr" && bad.MatchString(text) {
			t.Errorf("fr %s has an ordinary space where U+00A0 belongs: %q", field, text)
		}
	})
}
