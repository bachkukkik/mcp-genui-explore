// The fragment-swap script the console loads. htmx is recorded in this repo
// as inspiration only (kb/raw/htmx-patterns.md): its minified bundle is
// about 48 KB against a 20 KB per-file cap, so the two adopted patterns are
// reproduced natively at the same wire contract — HX-Request in, an HTML
// fragment out — with no third-party code, build step or CDN.
package main

import (
	_ "embed"
	"net/http"

	"github.com/pocketbase/pocketbase/core"
)

// liveJS is served byte for byte; the embed is why the image needs no asset
// directory beside it.
//
//go:embed live.js
var liveJS []byte

// livePath is where a page looks for the script.
const livePath = "/vendor/genui-live.js"

// liveType is the one content type served for it.
const liveType = "application/javascript; charset=utf-8"

// RegisterAdminLive mounts the fragment-swap script on the app router. It
// takes the serve event so a harness can mount it without admin.register.
func RegisterAdminLive(se *core.ServeEvent) {
	se.Router.GET(livePath, func(re *core.RequestEvent) error {
		// Immutable for five minutes: a container restart is one away from
		// fresh, and it is small enough to revalidate cheaply.
		re.Response.Header().Set("Cache-Control", "public, max-age=300")
		return re.Blob(http.StatusOK, liveType, liveJS)
	})
}
