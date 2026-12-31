package server

import (
	"io/fs"
	"strings"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
)

// brandImages are drawn in the colours of the petrol theme. The app draws the
// same shapes itself, but the server's own pages and the browser tab load them
// as files, which a style sheet cannot reach.
var brandImages = []string{"favicon.svg", "cover.svg", "cover-broken.svg"}

// brandColors are, for each theme, the badge and the two ends of the engraving,
// as in ui/public/palettes.css.
var brandColors = map[string][3]string{
	config.DefaultPalette: {"#0a5560", "#ff9d85", "#86d3ce"},
	"cobalt":              {"#2138ad", "#ffd45c", "#9db4ff"},
	"oxblood":             {"#7a1b38", "#ffb3a7", "#e9c9ff"},
	"graphite":            {"#1c2324", "#f4f1ea", "#93a5a5"},
}

// themedImages returns the brand images in the colours of a theme.
func themedImages(fsys fs.FS, theme string) map[string][]byte {
	images := map[string][]byte{}
	colors, known := brandColors[theme]
	if !known || theme == config.DefaultPalette {
		return images
	}
	pairs := []string{}
	for i, color := range brandColors[config.DefaultPalette] {
		pairs = append(pairs, color, colors[i])
	}
	replacer := strings.NewReplacer(pairs...)
	for _, name := range brandImages {
		if content, err := fs.ReadFile(fsys, name); err == nil {
			images[name] = []byte(replacer.Replace(string(content)))
		}
	}
	return images
}
