package main

import (
	"embed"
	"io/fs"
)

// siteEmbed holds the site's files that the run analysis reads, from the submodule site/ (a clone needs
// `git submodule update --init`): the JavaScript modules that js/analysis/tools.js imports, the cars' data in
// setups-data, and their engine and gearing data in data/ (served by the analysis's host functions carData, setups and
// cars). Nothing reads the site's page code. site_test.go checks that every import of an embedded module is embedded,
// and, once the submodule holds js/analysis/tools.js, that the modules are exactly what it imports.
//
//go:embed site/js/i18n.js
//go:embed site/js/setups/derived.js site/js/setups/kinematics.js site/js/setups/model.js site/js/setups/replay.js
//go:embed site/js/setups/runfile.js site/js/setups/runsetup.js site/js/setups/savefile.js site/js/setups/telemetry.js
//go:embed site/setups-data/*.json site/data/*.json
var siteEmbed embed.FS

// siteFiles is the embedded site, rooted at the site: a module's name is "js/setups/runfile.js".
func siteFiles() fs.FS {
	files, err := fs.Sub(siteEmbed, "site")
	if err != nil {
		panic(err) // "site" is a valid name: fs.Sub cannot fail for it
	}
	return files
}
