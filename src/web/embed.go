// Package web contains the built user interface.
package web

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed locales/*.json
var locales embed.FS

//go:embed all:dist
var dist embed.FS

// Languages returns the languages there is a translation for, in alphabetical order.
func Languages() []string {
	entries, err := locales.ReadDir("locales")
	if err != nil {
		panic(err)
	}
	var languages []string
	for _, entry := range entries {
		languages = append(languages, strings.TrimSuffix(entry.Name(), ".json"))
	}
	return languages
}

// Files returns the output of "npm run build".
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return files
}
