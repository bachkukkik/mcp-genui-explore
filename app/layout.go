// The one page frame every server-rendered surface wears: the product mark,
// the nav, the theme switch and the body each page fills. Colours, radius,
// fonts and shadows come from the custom properties in /theme.css only, so
// the brand is defined once (PRD 14) and no Go file carries a colour
// literal that could drift from theme/tokens.json.
package main

import (
	"bytes"
	"html/template"
	"log"
	"net/http"
)

// pageData is what one page hands the frame. Content is markup a section
// template already rendered: html/template built it from escaped values, so
// inserting it as-is cannot smuggle in a caller's string.
type pageData struct {
	Title   string
	Nav     string
	Content template.HTML
}

// chromed is a page payload that names its own document title and the nav
// key to mark current. Each page's data type implements it beside the
// template it fills, so a new page cannot quietly forget its chrome.
type chromed interface {
	chrome() (title, nav string)
}

// layoutStyle is the frame's stylesheet. Every value is a custom property
// declared by /theme.css — no colour literal lives here.
const layoutStyle = `<style>
*,*::before,*::after{box-sizing:border-box}
body{margin:0;background:var(--background);color:var(--foreground);
 font-family:var(--font-sans);font-size:16px;line-height:1.55}
header.site{display:flex;align-items:center;gap:1rem;flex-wrap:wrap;
 padding:.85rem 1.25rem;background:var(--card);color:var(--card-foreground);
 border-bottom:1px solid var(--border)}
.mark{font-weight:600;letter-spacing:-.02em;text-decoration:none;
 color:var(--foreground)}
nav.links{display:flex;gap:.15rem;margin-left:auto;flex-wrap:wrap}
nav.links a{padding:.35rem .6rem;border-radius:var(--radius);
 text-decoration:none;color:var(--muted-foreground);font-size:.9rem}
nav.links a:hover{background:var(--muted);color:var(--foreground)}
nav.links a[aria-current]{background:var(--accent);
 color:var(--accent-foreground)}
button.toggle{font:inherit;font-size:.85rem;padding:.35rem .7rem;
 border:1px solid var(--border);border-radius:var(--radius);
 background:var(--secondary);color:var(--secondary-foreground);
 cursor:pointer}
main{max-width:56rem;margin:0 auto;padding:2rem 1.25rem 4rem}
h1{font-size:1.6rem;margin:0 0 1rem}
h2{font-size:1.15rem;margin:2rem 0 .5rem}
a{color:var(--primary)}
label{display:block;margin:.75rem 0}
input,select{display:block;width:100%;padding:.45rem .55rem;
 margin-top:.25rem;font:inherit;color:var(--foreground);
 background:var(--background);border:1px solid var(--input);
 border-radius:var(--radius)}
input:focus,select:focus,button:focus{outline:2px solid var(--ring);
 outline-offset:1px}
input[type=checkbox]{display:inline-block;width:auto;margin:0 .3rem 0 0}
label.box{display:inline-block;margin:.25rem 1rem .25rem 0}
button{margin:.6rem .5rem 0 0;padding:.5rem 1rem;font:inherit;border:0;
 border-radius:var(--radius);background:var(--primary);
 color:var(--primary-foreground);cursor:pointer}
button.quiet{background:var(--muted);color:var(--foreground)}
.error{color:var(--destructive)}
.card{max-width:34rem;padding:1.5rem;background:var(--card);
 color:var(--card-foreground);border:1px solid var(--border);
 border-radius:var(--radius);box-shadow:var(--shadow-sm)}
table{width:100%;border-collapse:collapse}
td,th{padding:.55rem .4rem;border-bottom:1px solid var(--border);
 text-align:left;vertical-align:top}
td.m{white-space:nowrap;font-weight:600}
td.p{font-family:var(--font-mono);white-space:nowrap}
th{color:var(--muted-foreground);font-size:.75rem;text-transform:uppercase}
small{color:var(--muted-foreground)}
code{font-family:var(--font-mono);font-size:.9em;background:var(--muted);
 padding:.1rem .3rem;border-radius:var(--radius)}
form.search{margin:0 0 1rem}
form.inline{margin:.35rem 0}
a.roles{display:inline-block;text-decoration:none;
 color:var(--foreground)}
a.roles:hover small{color:var(--primary)}
[data-live-pending]{opacity:.5}
</style>`

// baseLayout is the document every server page is wrapped in: doctype, the
// charset and viewport, the stylesheet link, the header and nav, the body,
// and the theme switch's click handler. The first script is inline and in
// head on purpose — it has to set data-theme before first paint, or a
// viewer who chose dark sees a white flash. It also toggles the "dark"
// class, because tokens.css scopes its dark values to that class as well as
// to the prefers-color-scheme query.
var baseLayout = template.Must(template.New("layout").Parse(
	`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} — GenUI Explorer</title>
<link rel="stylesheet" href="/theme.css">
<script>
try{var t=localStorage.getItem("genui-theme"),d=document.documentElement;
if(t==="light"||t==="dark"){d.dataset.theme=t;
d.classList.toggle("dark",t==="dark")}
}catch(e){}
</script>
` + layoutStyle + `
</head>
<body>
<header class="site">
<a class="mark" href="/">GenUI Explorer</a>
<nav class="links">
<a href="/"{{if eq .Nav "home"}} aria-current="page"{{end}}>Home</a>
<a href="/gallery"{{if eq .Nav "gallery"}}
 aria-current="page"{{end}}>Gallery</a>
<a href="/admin"{{if eq .Nav "admin"}} aria-current="page"{{end}}>Admin</a>
<a href="/api"{{if eq .Nav "api"}} aria-current="page"{{end}}>API</a>
</nav>
<button id="theme-toggle" class="toggle" type="button">Theme: system</button>
</header>
<main>
{{.Content}}
</main>
<script src="` + livePath + `" defer></script>
<script>
(function(){var o=["system","light","dark"],
b=document.getElementById("theme-toggle");
function mode(){try{var v=localStorage.getItem("genui-theme");
if(v==="light"||v==="dark")return v}catch(e){}return "system"}
function apply(v){var d=document.documentElement;
if(v==="system"){delete d.dataset.theme;d.classList.remove("dark");return}
d.dataset.theme=v;d.classList.toggle("dark",v==="dark")}
function paint(v){b.textContent="Theme: "+v}
if(!b)return;paint(mode());
b.addEventListener("click",function(){var n=o[(o.indexOf(mode())+1)%3];
try{localStorage.setItem("genui-theme",n)}catch(e){}apply(n);paint(n)})})();
</script>
</body>
</html>
`))

// markup renders one named template into a buffer. A template error is a
// programming mistake, not a request outcome, so it is logged and the frame
// still answers; the response is never a half-written document.
func markup(tmpl *template.Template, name string, data any) template.HTML {
	var body bytes.Buffer
	if err := tmpl.ExecuteTemplate(&body, name, data); err != nil {
		log.Printf("layout: render %s: %v", name, err)
		return ""
	}
	return template.HTML(body.String())
}

// renderLayout writes the frame at one status. Every server page goes
// through it, which is what keeps the nav, the stylesheet and the theme
// switch identical on all of them.
func renderLayout(w http.ResponseWriter, status int, data pageData) {
	if data.Title == "" {
		data.Title = "GenUI Explorer"
	}
	var body bytes.Buffer
	if err := baseLayout.Execute(&body, data); err != nil {
		log.Printf("layout: frame: %v", err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}

// renderNamed writes one fragment and no frame: the response the two
// htmx-inspired patterns swap into the page. Same headers, no document.
func renderNamed(w http.ResponseWriter, status int, tmpl *template.Template,
	name string, data any) {

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = tmpl.ExecuteTemplate(w, name, data)
}

// renderPage is the thin wrapper the existing call sites keep using: it
// runs the section template, then wraps the result in the shared frame. The
// page's own data type names the title and the active nav key.
func renderPage(w http.ResponseWriter, status int, tmpl *template.Template,
	data any) {

	title, nav := "", ""
	if payload, ok := data.(chromed); ok {
		title, nav = payload.chrome()
	}
	renderLayout(w, status, pageData{
		Title:   title,
		Nav:     nav,
		Content: markup(tmpl, tmpl.Name(), data),
	})
}

// renderMessage is the message page: a title, a sentence and an optional
// link, wearing the same frame as everything else.
func renderMessage(w http.ResponseWriter, status int, title, body string) {
	renderLayout(w, status, pageData{
		Title: title,
		Content: markup(messageTemplate, messageTemplate.Name(),
			messageData{Title: title, Body: body}),
	})
}
