package main

import (
	"embed"
	"io/fs"
)

// siteEmbed holds the site's files that the run analysis reads, from the submodule site/ (a clone needs
// `git submodule update --init`): the JavaScript modules that js/analysis/tools.js imports (its static import closure,
// 44 modules), the cars' data in setups-data, and their engine and gearing data in data/ (served by the analysis's host
// functions cars and carData). Nothing else of the site's page code. site_test.go checks that the modules are exactly
// what tools.js imports.
//
//go:embed site/js/analysis/*.js site/js/analysis/groups/*.js
//go:embed site/js/i18n.js site/js/gearSync.js site/js/gearing.js site/js/state.js site/js/svg.js site/js/charts/ladder.js
//go:embed site/js/setups/derived.js site/js/setups/given.js site/js/setups/hits.js site/js/setups/kinematics.js
//go:embed site/js/setups/model.js
//go:embed site/js/setups/replay.js site/js/setups/ride.js site/js/setups/runfile.js site/js/setups/runsetup.js
//go:embed site/js/setups/savefile.js site/js/setups/telemetry.js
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
