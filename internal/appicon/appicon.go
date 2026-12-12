// Package appicon holds the program's icon, for the tray and for the program's windows.
package appicon

import _ "embed"

// ICO is the icon as an .ico file.
//
//go:embed icon.ico
var ICO []byte
