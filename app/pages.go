// The four small HTML pages the browser surfaces need: login, consent, link
// confirmation and a message. html/template escapes every interpolated value,
// so a client name or email cannot inject markup.
package main

import (
	"html/template"
	"net/http"
)

type hiddenField struct {
	Name  string
	Value string
}

type consentData struct {
	Client string
	Email  string
	Fields []hiddenField
}

type loginData struct {
	Next  string
	CSRF  string
	Error string
}

type linkData struct {
	Email   string
	Subject string
	Nonce   string
	CSRF    string
}

type messageData struct {
	Title    string
	Body     string
	Href     string
	LinkText string
}

const pageStyle = `<style>
body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:3rem auto;padding:0 1rem}
label{display:block;margin:.75rem 0}
input{display:block;width:100%;padding:.4rem;box-sizing:border-box}
button{margin:.5rem .5rem 0 0;padding:.5rem 1rem}
.error{color:#a00}
</style>`

var (
	loginTemplate = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<title>Sign in — GenUI Explorer</title>` + pageStyle + `</head><body>
<h1>Sign in</h1>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/login">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="hidden" name="next" value="{{.Next}}">
<label>Email <input type="email" name="email" required autocomplete="username"></label>
<label>Password <input type="password" name="password" required autocomplete="current-password"></label>
<button type="submit">Sign in</button>
</form>
</body></html>`))

	consentTemplate = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<title>Authorize — GenUI Explorer</title>` + pageStyle + `</head><body>
<h1>Authorize</h1>
<p><strong>{{.Client}}</strong> asks to use the GenUI card.</p>
<p>Signed in as {{.Email}}.</p>
<form method="post" action="/oauth/authorize">
{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">
{{end}}<button type="submit" name="decision" value="allow">Allow</button>
<button type="submit" name="decision" value="deny">Deny</button>
</form>
</body></html>`))

	linkTemplate = template.Must(template.New("link").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<title>Link Slack — GenUI Explorer</title>` + pageStyle + `</head><body>
<h1>Link Slack account</h1>
<p>Bind Slack identity <code>{{.Subject}}</code> to {{.Email}}?</p>
<form method="post" action="/link">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="hidden" name="nonce" value="{{.Nonce}}">
<button type="submit">Link account</button>
</form>
</body></html>`))

	messageTemplate = template.Must(template.New("message").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<title>{{.Title}} — GenUI Explorer</title>` + pageStyle + `</head><body>
<h1>{{.Title}}</h1>
<p>{{.Body}}</p>
{{if .Href}}<p><a href="{{.Href}}">{{.LinkText}}</a></p>{{end}}
</body></html>`))
)

func renderPage(w http.ResponseWriter, status int, tmpl *template.Template, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = tmpl.Execute(w, data)
}

func renderMessage(w http.ResponseWriter, status int, title, body string) {
	renderPage(w, status, messageTemplate, messageData{Title: title, Body: body})
}
