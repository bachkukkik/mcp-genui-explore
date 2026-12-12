// The four small HTML pages the browser surfaces need: sign-in, OAuth
// consent, Slack link confirmation and a message. Each is a section — the
// frame in layout.go makes it a document — and html/template escapes every
// interpolated value, so a client name or email cannot inject markup.
package main

import "html/template"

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

// The chrome each page hands the layout: its document title and the nav key
// to mark current. None of these four is a nav destination, so the key is
// empty and no link is highlighted.

func (loginData) chrome() (string, string) { return "Sign in", "" }

func (consentData) chrome() (string, string) { return "Authorize", "" }

func (linkData) chrome() (string, string) { return "Link Slack", "" }

func (d messageData) chrome() (string, string) { return d.Title, "" }

var (
	loginTemplate = template.Must(template.New("login").Parse(
		`<section class="card">
<h1>Sign in</h1>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/login">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="hidden" name="next" value="{{.Next}}">
<label>Email <input type="email" name="email" required
 autocomplete="username"></label>
<label>Password <input type="password" name="password" required
 autocomplete="current-password"></label>
<button type="submit">Sign in</button>
</form>
</section>`))

	consentTemplate = template.Must(template.New("consent").Parse(
		`<section class="card">
<h1>Authorize</h1>
<p><strong>{{.Client}}</strong> asks to use the GenUI card.</p>
<p>Signed in as {{.Email}}.</p>
<form method="post" action="/oauth/authorize">
{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">
{{end}}<button type="submit" name="decision" value="allow">Allow</button>
<button type="submit" name="decision" value="deny">Deny</button>
</form>
</section>`))

	linkTemplate = template.Must(template.New("link").Parse(
		`<section class="card">
<h1>Link Slack account</h1>
<p>Bind Slack identity <code>{{.Subject}}</code> to {{.Email}}?</p>
<form method="post" action="/link">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="hidden" name="nonce" value="{{.Nonce}}">
<button type="submit">Link account</button>
</form>
</section>`))

	messageTemplate = template.Must(template.New("message").Parse(
		`<section class="card">
<h1>{{.Title}}</h1>
<p>{{.Body}}</p>
{{if .Href}}<p><a href="{{.Href}}">{{.LinkText}}</a></p>{{end}}
</section>`))
)
