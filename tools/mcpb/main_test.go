package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/appicon"
)

// root is the repository's top folder, seen from this package's folder.
const root = "../.."

func inputs(t *testing.T) Inputs {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return Inputs{
		Exe:     []byte("MZ not a real exe, but bytes \x00\x01\x02 that must stay as they are\r\n"),
		License: read(LicenseName),
		Third:   read(ThirdName),
		Icon:    IconPNG(appicon.ICO),
		Version: "1.2.3",
	}
}

func build(t *testing.T, in Inputs) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := Build(&b, in); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func entries(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

func TestTheEntries(t *testing.T) {
	in := inputs(t)
	data := build(t, in)
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		if strings.Contains(f.Name, `\`) || strings.HasPrefix(f.Name, "/") {
			t.Errorf("the entry %q is not a path with /", f.Name)
		}
	}
	want := []string{"manifest.json", "server/acr-setup-studio-companion.exe", "LICENSE", "THIRD-PARTY-LICENSES.txt", "icon.png"}
	if !slices.Equal(names, want) {
		t.Fatalf("entries %v, want %v", names, want)
	}
	got := entries(t, data)
	if !bytes.Equal(got[ExeName], in.Exe) {
		t.Error("the exe's bytes changed")
	}
	if !bytes.Equal(got[LicenseName], in.License) || !bytes.Equal(got[ThirdName], in.Third) {
		t.Error("a licence file changed")
	}
	if !bytes.HasPrefix(got[IconName], []byte("\x89PNG\r\n\x1a\n")) {
		t.Error("icon.png is not a PNG")
	}
}

func TestTheIconComesFromTheProgramsOwn(t *testing.T) {
	if png := IconPNG(appicon.ICO); png == nil {
		t.Fatal("no PNG found in the program's icon")
	}
	for _, bad := range [][]byte{nil, {1, 2, 3}, bytes.Repeat([]byte{0}, 30), append([]byte{0, 0, 1, 0, 1, 0}, bytes.Repeat([]byte{0xff}, 16)...)} {
		if IconPNG(bad) != nil {
			t.Errorf("an icon from %v", bad)
		}
	}
	in := inputs(t)
	in.Icon = nil
	got := entries(t, build(t, in))
	if _, has := got[IconName]; has || strings.Contains(string(got[ManifestName]), `"icon"`) {
		t.Error("an icon entry without an icon")
	}
}

func TestTheManifest(t *testing.T) {
	got := entries(t, build(t, inputs(t)))[ManifestName]
	if !bytes.HasSuffix(got, []byte("}\n")) {
		t.Error("no line end at the end")
	}
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{
		"manifest_version": "0.3",
		"name":             "acr-setup-studio",
		"display_name":     "ACR Setup Studio",
		"version":          "1.2.3",
		"description":      "Answers questions about your saved Assetto Corsa Rally runs. Needs the companion app, with Enable MCP checked in its menu.",
		"homepage":         "https://acr-setup-studio.fredmayor.me",
		"license":          "AGPL-3.0",
		"icon":             "icon.png",
		"tools_generated":  true,
	} {
		if m[k] != want {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
	if a := m["author"].(map[string]any); a["name"] != "fredmayor88" {
		t.Errorf("author %v", a)
	}
	if r := m["repository"].(map[string]any); r["type"] != "git" || r["url"] != "https://github.com/fredmayor88/acr-setup-studio-companion" {
		t.Errorf("repository %v", r)
	}
	s := m["server"].(map[string]any)
	cfg := s["mcp_config"].(map[string]any)
	if s["type"] != "binary" || s["entry_point"] != "server/acr-setup-studio-companion.exe" ||
		cfg["command"] != "${__dirname}/server/acr-setup-studio-companion.exe" || !slices.Equal(anyStrings(cfg["args"]), []string{"--mcp"}) {
		t.Errorf("server %v", s)
	}
	if c := m["compatibility"].(map[string]any); !slices.Equal(anyStrings(c["platforms"]), []string{"win32"}) {
		t.Errorf("compatibility %v", c)
	}
	// the entry point is an entry of the bundle, and the licence is what the LICENSE file says
	if _, ok := entries(t, build(t, inputs(t)))[s["entry_point"].(string)]; !ok {
		t.Error("the entry point is not in the bundle")
	}
	if !strings.Contains(string(inputs(t).License), "GNU AFFERO GENERAL PUBLIC LICENSE") {
		t.Error("LICENSE is not the AGPL: change the manifest's license")
	}
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestTheSameInputGivesTheSameBytes(t *testing.T) {
	in := inputs(t)
	if !bytes.Equal(build(t, in), build(t, in)) {
		t.Error("two builds differ")
	}
	in2 := inputs(t)
	in2.Version = "1.2.4"
	if bytes.Equal(build(t, in), build(t, in2)) {
		t.Error("another version gives the same bytes")
	}
}

func TestAnEmptyOrMalformedVersionIsRefused(t *testing.T) {
	for _, v := range []string{"", " ", "1", "1.2", "v1.2.3", "1.2.3.4", "01.2.3", "1.2.x", "1.2.3 ", "1.2.3-", "1.2.3+a b", "../1.2.3"} {
		in := inputs(t)
		in.Version = v
		var b bytes.Buffer
		if err := Build(&b, in); err == nil || b.Len() != 0 {
			t.Errorf("version %q: error %v, %d bytes written", v, err, b.Len())
		}
	}
	for _, v := range []string{"0.8.0", "10.20.30", "1.2.3-test1"} {
		in := inputs(t)
		in.Version = v
		if err := Build(io.Discard, in); err != nil {
			t.Errorf("version %q: %v", v, err)
		}
	}
}

func TestAnEmptyExeIsRefused(t *testing.T) {
	in := inputs(t)
	in.Exe = nil
	if err := Build(io.Discard, in); err == nil {
		t.Error("an empty exe was accepted")
	}
}

func TestRunWritesTheFileAndRefusesBadArguments(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "x.exe")
	if err := os.WriteFile(exe, []byte("MZ bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "x.mcpb")
	if err := run([]string{"-exe", exe, "-version", "1.2.3", "-out", out, "-root", root}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := entries(t, b)[ExeName]; string(got) != "MZ bytes" {
		t.Errorf("the exe in the bundle: %q", got)
	}
	bad := filepath.Join(dir, "bad.mcpb")
	for _, args := range [][]string{
		{"-exe", exe, "-version", "", "-out", bad, "-root", root},
		{"-exe", exe, "-version", "1.2", "-out", bad, "-root", root},
		{"-exe", filepath.Join(dir, "missing.exe"), "-version", "1.2.3", "-out", bad, "-root", root},
		{"-version", "1.2.3", "-out", bad},
	} {
		if err := run(args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	if _, err := os.Stat(bad); err == nil {
		t.Error("a file was written for bad arguments")
	}
}
