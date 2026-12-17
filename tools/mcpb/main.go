// Command mcpb writes acr-setup-studio-companion.mcpb: the one-click install file of Claude Desktop (an MCP bundle,
// manifest_version 0.3, see https://github.com/modelcontextprotocol/mcpb/blob/main/MANIFEST.md). The file is a zip
// with manifest.json at its top, the program's exe in server/, the licence files and the program's icon.
//
// Usage, in the repository's top folder: go run ./tools/mcpb -exe <exe> -version <x.y.z> -out <file>
//
// The same input gives the same bytes: the entries are in a fixed order, with a fixed time.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/appicon"
)

// Names inside the bundle.
const (
	ManifestName = "manifest.json"
	ExeName      = "server/acr-setup-studio-companion.exe"
	IconName     = "icon.png"
	LicenseName  = "LICENSE"
	ThirdName    = "THIRD-PARTY-LICENSES.txt"
)

// Description is the extension's description in Claude's list.
const Description = "Answers questions about your saved Assetto Corsa Rally runs. Needs the companion app, with Enable MCP checked in its menu."

// versionForm is a version as the release's tag gives it, without the "v": x.y.z, and optionally a pre-release part.
var versionForm = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z][0-9A-Za-z.-]*)?$`)

// fixedTime is the time of every entry: the earliest a zip can hold.
var fixedTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// Manifest is manifest.json. Its tools are not listed: tools_generated tells Claude to ask the server, which has its
// own list (the spec allows this, and it cannot go out of date).
type Manifest struct {
	ManifestVersion string        `json:"manifest_version"`
	Name            string        `json:"name"`
	DisplayName     string        `json:"display_name"`
	Version         string        `json:"version"`
	Description     string        `json:"description"`
	Author          Author        `json:"author"`
	Icon            string        `json:"icon,omitempty"`
	Homepage        string        `json:"homepage"`
	Repository      Repository    `json:"repository"`
	License         string        `json:"license"`
	Server          Server        `json:"server"`
	ToolsGenerated  bool          `json:"tools_generated"`
	Compatibility   Compatibility `json:"compatibility"`
}

type Author struct {
	Name string `json:"name"`
}

type Repository struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type Server struct {
	Type       string    `json:"type"`
	EntryPoint string    `json:"entry_point"`
	MCPConfig  MCPConfig `json:"mcp_config"`
}

type MCPConfig struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type Compatibility struct {
	Platforms []string `json:"platforms"`
}

// NewManifest is the manifest for version, with the icon entry when hasIcon.
func NewManifest(version string, hasIcon bool) (Manifest, error) {
	if !versionForm.MatchString(version) {
		return Manifest{}, fmt.Errorf("the version %q is not of the form x.y.z", version)
	}
	m := Manifest{
		ManifestVersion: "0.3",
		Name:            "acr-setup-studio",
		DisplayName:     "ACR Setup Studio",
		Version:         version,
		Description:     Description,
		Author:          Author{Name: "fredmayor88"},
		Homepage:        "https://acr-setup-studio.fredmayor.me",
		Repository:      Repository{Type: "git", URL: "https://github.com/fredmayor88/acr-setup-studio-companion"},
		License:         "AGPL-3.0",
		Server: Server{
			Type:       "binary",
			EntryPoint: ExeName,
			MCPConfig:  MCPConfig{Command: "${__dirname}/" + ExeName, Args: []string{"--mcp"}},
		},
		ToolsGenerated: true,
		Compatibility:  Compatibility{Platforms: []string{"win32"}},
	}
	if hasIcon {
		m.Icon = IconName
	}
	return m, nil
}

// manifestJSON is m as the file: indented, characters such as & kept readable, a line end at the end.
func manifestJSON(m Manifest) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// IconPNG gives the PNG inside an .ico file (the largest one), or nil when there is none: the icon of the bundle is
// the program's own, without any new dependency.
func IconPNG(ico []byte) []byte {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:2]) != 0 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(ico[4:6]))
	var best []byte
	bestSide := -1
	for i := 0; i < n; i++ {
		e := 6 + 16*i
		if e+16 > len(ico) {
			break
		}
		side := int(ico[e])
		if side == 0 {
			side = 256
		}
		size := int(binary.LittleEndian.Uint32(ico[e+8:]))
		off := int(binary.LittleEndian.Uint32(ico[e+12:]))
		if off < 0 || size < 0 || off+size > len(ico) || size < 8 {
			continue
		}
		data := ico[off : off+size]
		if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) || side <= bestSide {
			continue
		}
		best, bestSide = data, side
	}
	return best
}

// Inputs of Build.
type Inputs struct {
	Exe, License, Third []byte
	Icon                []byte // the PNG; nil: no icon
	Version             string
}

// Build writes the bundle to w.
func Build(w io.Writer, in Inputs) error {
	if len(in.Exe) == 0 {
		return errors.New("the exe is empty")
	}
	m, err := NewManifest(in.Version, len(in.Icon) > 0)
	if err != nil {
		return err
	}
	manifest, err := manifestJSON(m)
	if err != nil {
		return err
	}
	files := []struct {
		name string
		data []byte
	}{
		{ManifestName, manifest},
		{ExeName, in.Exe},
		{LicenseName, in.License},
		{ThirdName, in.Third},
	}
	if len(in.Icon) > 0 {
		files = append(files, struct {
			name string
			data []byte
		}{IconName, in.Icon})
	}
	zw := zip.NewWriter(w)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: fixedTime}
		h.SetMode(0o644)
		fw, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := fw.Write(f.data); err != nil {
			return err
		}
	}
	return zw.Close()
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "mcpb:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("mcpb", flag.ContinueOnError)
	exe := fs.String("exe", "", "the program's exe to put in the bundle")
	version := fs.String("version", "", "the version, x.y.z")
	out := fs.String("out", "", "the bundle to write")
	root := fs.String("root", ".", "the repository's top folder, for the licence files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *exe == "" || *version == "" || *out == "" {
		return errors.New("usage: go run ./tools/mcpb -exe <exe> -version <x.y.z> -out <file>")
	}
	if !versionForm.MatchString(*version) {
		return fmt.Errorf("the version %q is not of the form x.y.z", *version)
	}
	in := Inputs{Version: *version, Icon: IconPNG(appicon.ICO)}
	var err error
	for _, f := range []struct {
		dst  *[]byte
		path string
	}{{&in.Exe, *exe}, {&in.License, filepath.Join(*root, LicenseName)}, {&in.Third, filepath.Join(*root, ThirdName)}} {
		if *f.dst, err = os.ReadFile(f.path); err != nil {
			return err
		}
	}
	var b bytes.Buffer
	if err := Build(&b, in); err != nil {
		return err
	}
	return os.WriteFile(*out, b.Bytes(), 0o644)
}
