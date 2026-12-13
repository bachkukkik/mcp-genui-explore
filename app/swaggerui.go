// The Swagger UI page /api answers with. It is generated at image build time
// by ui/swagger.mjs from swagger-ui-dist — one self-contained document, so no
// asset route and no CDN is added — and the tracked app/swaggerui.html beside
// this file is only a placeholder for `go build` runs outside the Dockerfile.
package main

import _ "embed"

//go:embed swaggerui.html
var swaggerPage []byte

// swaggerUIPage is the page the HTML branch of /api writes, byte for byte.
// The JSON branch never touches it, so a client that asks for
// application/json still gets the endpoint table.
func swaggerUIPage() []byte {
	return swaggerPage
}
