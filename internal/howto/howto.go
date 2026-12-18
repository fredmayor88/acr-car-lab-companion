// Package howto makes the short instructions for connecting the program to an AI program, and
// writes them to a text file that opens in the player's text editor. It makes no Windows calls.
package howto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fredmayor88/acr-setup-studio-companion/internal/lang"
)

// FileName is the instructions' file in the program's folder; the same in every language.
const FileName = "How to connect the MCP.txt"

// ReleasesURL is the page of the latest release, where acr-setup-studio-companion.mcpb is.
const ReleasesURL = "https://github.com/fredmayor88/acr-setup-studio-companion/releases/latest"

// jsonString is s as a JSON string with its quotes. Characters such as & < > stay readable.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil { // a string always encodes
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Text is the instructions in the language of t, for the program at exe (os.Executable()). Lines
// end with "\n"; Write makes them Windows line ends.
func Text(t lang.Texts, exe string) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	line(t.HowToTitle)
	line("")
	line("1. " + fmt.Sprintf(t.HowToTurnOn, t.EnableMCP))
	line("2. " + t.HowToAdd)
	line("3. " + t.HowToRestart)
	line("4. " + t.HowToAsk)
	line("")
	line(t.HowToPrompt1)
	line("")
	line(t.HowToPrompt2)
	line("")
	line("ChatGPT desktop app")
	line(t.HowToChatGPT)
	line(t.HowToChatGPTFields)
	line("Name: acr-setup-studio")
	line("Command to launch: " + exe)
	line("Arguments: --mcp")
	line("")
	line("Claude Desktop")
	line(t.HowToClaudeFileShort)
	line(ReleasesURL)
	line(t.HowToClaudeFileInstall)
	line(t.HowToClaudeFileCopy)
	line(t.HowToClaudeDesktop)
	line(t.HowToClaudeDesktopFile)
	line("{")
	line(`  "mcpServers": {`)
	line(`    "acr-setup-studio": {`)
	line(`      "command": ` + jsonString(exe) + `,`)
	line(`      "args": ["--mcp"]`)
	line("    }")
	line("  }")
	line("}")
	line(t.HowToClaudeDesktopNote)
	line(t.HowToClaudeFileOne)
	line("")
	line("Claude Code")
	line(t.HowToClaudeCode)
	line(`claude mcp add --scope user acr-setup-studio -- "` + exe + `" --mcp`)
	line("")
	line(t.HowToOther)
	line(t.HowToOtherText)
	line("")
	line(t.HowToGood)
	line(t.HowToGood1)
	line(t.HowToGood2)
	line(t.HowToGoodSave)
	line(t.HowToGood3)
	line(t.HowToGood4)
	return b.String()
}

// Write writes text to FileName in dir, replacing an older file: UTF-8 with a BOM and Windows line
// ends, so Notepad shows every language. It gives the file's path.
func Write(dir, text string) (string, error) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	path := filepath.Join(dir, FileName)
	return path, os.WriteFile(path, append([]byte("\xef\xbb\xbf"), text...), 0o644)
}
