package server

import (
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
)

func luminance(t *testing.T, color string) float64 {
	t.Helper()
	value, err := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 32)
	if err != nil || len(color) != 7 {
		t.Fatalf("not a #rrggbb colour: %q", color)
	}
	channel := func(shift int) float64 {
		c := float64(value>>shift&0xff) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(16) + 0.7152*channel(8) + 0.0722*channel(0)
}

// Every theme needs its colours in three places, readable in both modes.
func TestThemesAreCompleteAndReadable(t *testing.T) {
	source, err := os.ReadFile("../../ui/public/palettes.css")
	if err != nil {
		t.Fatal(err)
	}
	swatches, err := os.ReadFile("../../ui/src/lib/palettes.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(brandColors) != len(config.Palettes) {
		t.Error("brandColors and config.Palettes list different themes")
	}
	property := regexp.MustCompile(`(--[\w-]+): (?:light-dark\((#\w+), (#\w+)\)|(#\w+));`)
	// The neutral colours of ui/src/styles/index.css: surface, canvas, muted text.
	neutrals := [2]map[string]string{
		{"surface": "#ffffff", "canvas": "#f3f7f6", "muted": "#4a6165", "on-cover": "#f3faf9"},
		{"surface": "#142124", "canvas": "#0e181a", "muted": "#a3b7b9", "on-cover": "#f3faf9"},
	}
	for _, theme := range config.Palettes {
		if !strings.Contains(string(swatches), `"`+theme+`"`) {
			t.Errorf("%s is missing from palettes.ts", theme)
		}
		if theme == config.DefaultPalette {
			continue
		}
		_, block, found := strings.Cut(string(source), fmt.Sprintf("html:root[data-palette=%q] {", theme))
		if !found {
			t.Errorf("%s is missing from palettes.css", theme)
			continue
		}
		block, _, _ = strings.Cut(block, "}")
		for mode, name := range []string{"light", "dark"} {
			colors := map[string]string{}
			for key, value := range neutrals[mode] {
				colors[key] = value
			}
			for _, m := range property.FindAllStringSubmatch(block, -1) {
				colors[strings.TrimPrefix(m[1], "--")] = m[4] + m[2+mode]
			}
			if brand := brandColors[theme]; brand != [3]string{colors["badge"], colors["engrave-1"], colors["engrave-2"]} {
				t.Errorf("%s: theme.go has %v, unlike palettes.css", theme, brand)
			}
			for _, pair := range []struct {
				text, on string
				least    float64
			}{
				{"accent", "surface", 4.5}, {"accent", "canvas", 4.5}, {"accent", "field", 4.5}, {"on-accent", "accent", 4.5}, {"on-accent", "accent-strong", 4.5},
				{"muted", "field", 4.5}, {"on-cover", "cover", 4.5}, {"on-cover-muted", "cover", 4.5}, {"on-cover", "cover-strong", 4.5},
				{"mark", "surface", 3}, {"mark", "canvas", 3}, {"mark", "field", 3}, {"engrave-1", "cover", 3},
			} {
				a, b := luminance(t, colors[pair.text]), luminance(t, colors[pair.on])
				if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < pair.least {
					t.Errorf("%s, %s: %s on %s has contrast %.2f, needs %.1f", theme, name, pair.text, pair.on, ratio, pair.least)
				}
			}
		}
	}
}

func TestThemeColoursTheAppAndItsImages(t *testing.T) {
	files := fstest.MapFS{"index.html": {Data: []byte(`<html data-palette="__THEME__">`)}}
	for _, name := range brandImages {
		content, err := os.ReadFile("../../ui/public/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: content}
	}
	get := func(theme, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		newSPAHandler(fs.FS(files), config.UIConfig{Theme: theme}).ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		return res
	}
	petrol := brandColors[config.DefaultPalette]
	for _, theme := range config.Palettes {
		if body := get(theme, "/login").Body.String(); body != `<html data-palette="`+theme+`">` {
			t.Errorf("%s: %s", theme, body)
		}
		for _, name := range brandImages {
			res := get(theme, "/"+name)
			body := res.Body.String()
			if !strings.HasPrefix(res.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(body, brandColors[theme][1]) {
				t.Errorf("%s: %s has the wrong type or colours", theme, name)
			}
			if theme != config.DefaultPalette && slices.ContainsFunc(petrol[:], func(color string) bool { return strings.Contains(body, color) }) {
				t.Errorf("%s: %s keeps a petrol colour", theme, name)
			}
		}
	}
}
