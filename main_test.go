//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		args    []string
		dev, ok bool
	}{
		{nil, false, true},
		{[]string{"--dev"}, true, true},
		{[]string{"-dev"}, true, true},
		{[]string{"--dev=false"}, false, false},
		{[]string{"-h"}, false, false},
		{[]string{"--help"}, false, false},
		{[]string{"--nope"}, false, false},
		{[]string{"dev"}, false, false},
		{[]string{"--dev", "--dev"}, false, false},
		{[]string{"--dev", "x"}, false, false},
	}
	for _, c := range cases {
		dev, ok := parseArgs(c.args)
		if dev != c.dev || ok != c.ok {
			t.Errorf("parseArgs(%q) = %v, %v; want %v, %v", c.args, dev, ok, c.dev, c.ok)
		}
	}
}

func TestUnknownOptionText(t *testing.T) {
	got := unknownOption([]string{"--dev", "x"})
	want := `ACR Car Lab Companion did not start: it does not know the option "--dev x". The only option is --dev.`
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestClipText(t *testing.T) {
	recent := "2026-12-07 09:05:03 started version=0.2.0 port=48620 dev=false\n2026-12-07 09:05:04 quit\n"
	got := clipText("0.2.0", "10.0.26200", recent)
	want := "ACR Car Lab Companion 0.2.0 on Windows 10.0.26200\n" + recent
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if !strings.HasSuffix(clipText("dev", "10.0.1", ""), "Windows 10.0.1\n") {
		t.Fatal("no lines: the header must still end in a newline")
	}
}
