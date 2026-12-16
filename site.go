package main

import (
	"embed"
	"io/fs"
)

// siteEmbed holds the site's files that the run analysis uses, from the submodule site/ (a clone needs
// `git submodule update --init`): its JavaScript modules, the cars' setup data and the engine and gearing data.
//
//go:embed site/js site/setups-data site/data
var siteEmbed embed.FS

// siteFiles is the embedded site, rooted at the site: a module's name is "js/setups/runfile.js".
func siteFiles() fs.FS {
	files, err := fs.Sub(siteEmbed, "site")
	if err != nil {
		panic(err) // "site" is a valid name: fs.Sub cannot fail for it
	}
	return files
}
