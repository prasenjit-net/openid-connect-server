package oidc

import (
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

var (
	//go:embed pages/page.html
	pageSource string
	//go:embed pages/style.css
	pageStyle []byte

	pageTemplate = template.Must(template.New("page").Parse(pageSource))
)

// page is a page this server renders itself, because it must work before, or
// without, the React app.
type page struct {
	Title string
	// Lead is the line above the app name on the cover.
	Lead    string
	AppName string
	Theme   string
	Broken  bool
	Text    []string
	Apps    []pageApp
	// Problem is a technical reason, for the developer of the calling app.
	Problem   string
	RequestID string
	// Action, when set, asks for confirmation and posts the decision there.
	Action string
	CSRF   string
	Frames []string
	Return string
}

// pageApp is an app and how its sign-out goes. Tone is a class of the style sheet.
type pageApp struct{ Name, State, Tone string }

func (s *Service) renderPage(w http.ResponseWriter, status int, p page) {
	p.AppName = s.Config.AppName
	p.Theme = s.Config.Theme
	if p.AppName == "" {
		p.AppName = "this server"
	}
	frames, action := "'none'", "'none'"
	if origins := frameOrigins(p.Frames); len(origins) > 0 {
		frames = strings.Join(origins, " ")
	}
	if p.Action != "" {
		action = "'self'"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; form-action "+action+"; frame-src "+frames+"; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = pageTemplate.Execute(w, p)
}

func frameOrigins(frames []string) []string {
	origins := []string{}
	for _, raw := range frames {
		if u, err := url.Parse(raw); err == nil {
			origins = append(origins, u.Scheme+"://"+u.Host)
		}
	}
	return origins
}

// PageStyleHandler serves the style sheet of the pages above. The Content
// Security Policy allows no inline styles.
func (s *Service) PageStyleHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(pageStyle)
}
