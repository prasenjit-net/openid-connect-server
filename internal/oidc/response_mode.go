package oidc

import (
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
)

const responseModeFormPost = "form_post"

// The page's policy allows this script by its hash, which an inline event
// handler such as onload could not use.
const formPostScript = `document.forms[0].submit()`

var formPostPage = template.Must(template.New("form_post").Parse(`<!doctype html><html><head><meta charset="utf-8"><title>Continue</title></head><body><form method="post" action="{{.Action}}">{{range .Values}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit">Continue</button></form><script>` + formPostScript + `</script></body></html>`))

// There is deliberately no form-action. Browsers also apply it to redirects that
// follow the submission, so it would block an application whose callback sends
// the user on to another origin.
var formPostPolicy = func() string {
	sum := sha256.Sum256([]byte(formPostScript))
	return "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; frame-ancestors 'none'"
}()

func validCodeResponseMode(mode string) bool {
	return mode == "" || mode == "query" || mode == responseModeFormPost
}

func (s *Service) writeFormPost(w http.ResponseWriter, r *http.Request, action string, responseURL string) {
	u, err := url.Parse(responseURL)
	if err != nil {
		s.writeAuthorizeErrorPage(w, r, "Unable to deliver the authorization response.")
		return
	}
	actionURL, err := url.Parse(action)
	if err != nil {
		s.writeAuthorizeErrorPage(w, r, "Unable to deliver the authorization response.")
		return
	}
	values := u.Query()
	for name := range actionURL.Query() {
		values.Del(name)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", formPostPolicy)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = formPostPage.Execute(w, struct {
		Action string
		Values []struct{ Name, Value string }
	}{action, valuesForForm(values)})
}

func valuesForForm(values url.Values) []struct{ Name, Value string } {
	out := []struct{ Name, Value string }{}
	for name, values := range values {
		for _, value := range values {
			out = append(out, struct{ Name, Value string }{name, value})
		}
	}
	return out
}
