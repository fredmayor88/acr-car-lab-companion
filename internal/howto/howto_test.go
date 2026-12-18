package howto

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
)

const wantEnglish = `How to connect ACR Setup Studio Companion to your AI program

1. Turn on "Enable MCP" in the companion's tray menu.
2. Add the companion to your AI program, as below.
3. Close the AI program completely and start it again.
4. Ask it about your saved runs. For example:

Use acr-setup-studio. Look at my newest saved run. Where did the wheels lock or spin, and where did the suspension hit its stops?

Use acr-setup-studio. Compare my two newest runs on the same stage. Where was I faster, and what did I do differently there?

ChatGPT desktop app
Settings > Plugins (under Integrations) > Add > MCP server.
Choose STDIO, fill in these fields and save:
Name: acr-setup-studio
Command to launch: C:\Program Files\ACR\acr-setup-studio-companion.exe
Arguments: --mcp

Claude Desktop
The short way: download acr-setup-studio-companion.mcpb from the page of the latest release:
https://github.com/fredmayor88/acr-setup-studio-companion/releases/latest
In Claude: Settings > Desktop app > Extensions > Manage > Advanced settings > Install Extension…, then choose the file.
The file holds its own copy of the companion. When you install a new version of the companion, install the new file too.
The other way: Settings > Desktop app > Extensions > Edit config. In some versions: Settings > Developer > Edit config.
This shows the file claude_desktop_config.json. Close Claude, open the file in Notepad and put this in it:
{
  "mcpServers": {
    "acr-setup-studio": {
      "command": "C:\\Program Files\\ACR\\acr-setup-studio-companion.exe",
      "args": ["--mcp"]
    }
  }
}
If the file already has other content, keep it and add only the "mcpServers" part. If it already has "mcpServers", add only the "acr-setup-studio" part to it.
Use only one of the two ways.

Claude Code
Run this in a terminal:
claude mcp add --scope user acr-setup-studio -- "C:\Program Files\ACR\acr-setup-studio-companion.exe" --mcp

Other programs
Any program that can start a local MCP server (STDIO) works, with the same command and argument.

Good to know
The AI program reads only runs you saved.
What it reads goes to the company behind the AI program.
It can save a setup into the game when you ask it to. The game must be closed. The companion keeps a backup first.
If you move the companion to another folder, do step 2 again.
Close the AI program before you replace the companion with a new version.
`

func TestEnglishText(t *testing.T) {
	got := Text(lang.English, `C:\Program Files\ACR\acr-setup-studio-companion.exe`)
	if got != wantEnglish {
		t.Fatalf("got:\n%s\nwant:\n%s", got, wantEnglish)
	}
}

func TestJSONBlockGivesBackThePath(t *testing.T) {
	block := regexp.MustCompile(`(?s)\n(\{\n.*?\n\})\n`)
	for _, exe := range []string{
		`C:\Program Files\ACR\x.exe`,
		`C:\Games & more\Ünï\x.exe`,
		`C:\a "quoted" <dir>\x.exe`,
	} {
		for _, l := range lang.All() {
			text := Text(l.Texts, exe)
			m := block.FindStringSubmatch(text)
			if m == nil {
				t.Fatalf("%s: no JSON block in %q", l.Code, text)
			}
			var cfg struct {
				McpServers map[string]struct {
					Command string
					Args    []string
				}
			}
			if err := json.Unmarshal([]byte(m[1]), &cfg); err != nil {
				t.Fatalf("%s %q: %v\n%s", l.Code, exe, err, m[1])
			}
			s := cfg.McpServers["acr-setup-studio"]
			if s.Command != exe || len(s.Args) != 1 || s.Args[0] != "--mcp" {
				t.Errorf("%s: got %+v for %q", l.Code, s, exe)
			}
			if strings.Contains(text, `\u00`) {
				t.Errorf("%s: an escaped character in %q", l.Code, text)
			}
		}
	}
	if !strings.Contains(Text(lang.English, `C:\Games & more\Ünï\x.exe`), `"C:\\Games & more\\Ünï\\x.exe"`) {
		t.Error("the path is not kept readable")
	}
}

func TestEveryLanguageHasTheSameLines(t *testing.T) {
	exe := `C:\X\y.exe`
	count := strings.Count(Text(lang.English, exe), "\n")
	for _, l := range lang.All() {
		text := Text(l.Texts, exe)
		if strings.Count(text, "\n") != count || strings.Contains(text, "%") {
			t.Errorf("%s: %d lines or a %% left in it", l.Code, strings.Count(text, "\n"))
		}
		for _, keep := range []string{"acr-setup-studio", "--mcp", exe, "STDIO", l.Texts.EnableMCP} {
			if !strings.Contains(text, keep) {
				t.Errorf("%s: no %q", l.Code, keep)
			}
		}
	}
}

// The Claude Desktop part opens with the install file, then the config file as the other way; Claude's own menu names
// stay English in every language.
func TestInstallFileComesFirstInEveryLanguage(t *testing.T) {
	exe := `C:\X\y.exe`
	for _, l := range lang.All() {
		text := Text(l.Texts, exe)
		_, part, ok := strings.Cut(text, "\nClaude Desktop\n")
		if !ok {
			t.Fatalf("%s: no Claude Desktop part", l.Code)
		}
		part, _, _ = strings.Cut(part, "\nClaude Code\n")
		lines := strings.Split(part, "\n")
		if len(lines) < 7 {
			t.Fatalf("%s: %d lines in the part", l.Code, len(lines))
		}
		want := []string{
			l.Texts.HowToClaudeFileShort, ReleasesURL, l.Texts.HowToClaudeFileInstall, l.Texts.HowToClaudeFileCopy,
			l.Texts.HowToClaudeDesktop, l.Texts.HowToClaudeDesktopFile,
		}
		if !slices.Equal(lines[:6], want) {
			t.Errorf("%s: the part opens with %q", l.Code, lines[:6])
		}
		if lines[len(lines)-2] != l.Texts.HowToClaudeFileOne {
			t.Errorf("%s: the part does not end with the one-way line: %q", l.Code, lines[len(lines)-2])
		}
		for _, keep := range []string{"acr-setup-studio-companion.mcpb"} {
			if !strings.Contains(l.Texts.HowToClaudeFileShort, keep) {
				t.Errorf("%s: no %q in the short way", l.Code, keep)
			}
		}
		for _, keep := range []string{"Settings > Desktop app > Extensions > Manage > Advanced settings > Install Extension…"} {
			if !strings.Contains(l.Texts.HowToClaudeFileInstall, keep) {
				t.Errorf("%s: no %q", l.Code, keep)
			}
		}
		for _, keep := range []string{"Settings > Desktop app > Extensions > Edit config", "Settings > Developer > Edit config"} {
			if !strings.Contains(l.Texts.HowToClaudeDesktop, keep) {
				t.Errorf("%s: no %q", l.Code, keep)
			}
		}
	}
}

func TestWriteBOMAndCRLFAndReplacesTheOldFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("old text that is much longer than the new one, to prove it is replaced"), 0o644); err != nil {
		t.Fatal(err)
	}
	path, err := Write(dir, "a\nb\n")
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "How to connect the MCP.txt") {
		t.Fatalf("path %q", path)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "\xef\xbb\xbfa\r\nb\r\n" {
		t.Fatalf("file %q", b)
	}
	// Text that already has CRLF does not get a second CR.
	if _, err := Write(dir, "a\r\nb\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "\xef\xbb\xbfa\r\nb\r\n" {
		t.Fatalf("file %q", b)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("%d files in the folder", len(entries))
	}
}

func TestWriteFailure(t *testing.T) {
	if _, err := Write(filepath.Join(t.TempDir(), "missing"), "x"); err == nil {
		t.Fatal("want an error when the folder is missing")
	}
}
