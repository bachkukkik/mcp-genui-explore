// Write the self-contained Swagger UI page the binary serves at /api.
//
// swagger-ui-dist ships the UI as a stylesheet, a JS bundle and an index.html
// that loads both from sibling URLs. This repo allows neither a CDN nor a
// third-party bundle in git, and /api is the only route that may answer, so
// the two files are folded into one HTML document here. The Dockerfile's `ui`
// stage runs this and copies dist/swagger.html over app/swaggerui.html, where
// go:embed picks it up — the generated page never enters the tree.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const src = join(here, "node_modules", "swagger-ui-dist");
const dist = join(here, "dist");

// A closing tag inside inlined text would end its element early and leave the
// rest of the document as markup. `<\/` is the same character pair to the CSS
// and JS parsers, so escaping the sequence changes nothing they see. The
// pinned release contains neither sequence; a future one must not be able to
// corrupt the page silently.
function inline(raw, closer) {
  return raw.split(closer).join("<\\/" + closer.slice(2));
}

const css = inline(readFileSync(join(src, "swagger-ui.css"), "utf8"), "</style");
const js = inline(
  readFileSync(join(src, "swagger-ui-bundle.js"), "utf8"),
  "</script",
);

// The wrapper is deliberately the smallest document that works: one title, the
// container Swagger UI mounts into, and an initialiser that reads the document
// the Go table already generates. The comment is the marker tests look for.
const page = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>HTTP API</title>
    <!-- swagger-ui-bundle and swagger-ui.css, inlined from swagger-ui-dist -->
    <style>
${css}
    </style>
  </head>
  <body>
    <div id="swagger-ui"></div>
    <script>
${js}
    </script>
    <script>
      window.ui = SwaggerUIBundle({
        url: "/api/openapi.json",
        dom_id: "#swagger-ui",
        deepLinking: true,
        presets: [SwaggerUIBundle.presets.apis],
      });
    </script>
  </body>
</html>
`;

mkdirSync(dist, { recursive: true });
const out = join(dist, "swagger.html");
writeFileSync(out, page);
console.log(`wrote ${out} (${Buffer.byteLength(page)} bytes)`);
