# One image, two builds: the UI bundle (Node) and the Go binary (PocketBase as a
# library). The final stage is scratch — no shell, no libc, no package manager.
# syntax=docker/dockerfile:1
# Image tag (IMAGE_NAME) and binary name (BINARY_NAME) are conventions declared
# in template.json and applied by scripts/init-template.sh. This file is not in
# that manifest, so a rename leaves the build below untouched.

FROM node:26-alpine AS ui
WORKDIR /ui
COPY ui/package.json ./
# No lockfile in the tree: every dependency is pinned exactly in package.json,
# and a 58 KB lock would break the repo's 20 KB/file gate (scripts/audit-size.py).
RUN npm install --include=dev --no-audit --no-fund
COPY ui/ ./
RUN npm run build
# The Swagger UI page /api serves: swagger-ui-dist's stylesheet and bundle
# folded into one HTML file under dist/ (nothing generated is committed). The
# Go build stage copies it over the tracked placeholder in app/.
RUN npm run swagger

FROM golang:1.27-alpine AS build
# Outbound TLS needs a trust store. The final stage is scratch and ships none,
# so the bundle is produced here and copied across (see the scratch stage).
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY app/go.mod app/go.sum ./
RUN go mod download
COPY app/ ./
# go:embed picks these up; the tracked placeholders in app/ are only for
# `go build` runs outside this file.
COPY --from=ui /ui/dist/index.html ./web/index.html
COPY --from=ui /ui/dist/swagger.html ./swaggerui.html
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/genui .
# Directories the scratch stage cannot create: PB's data dir and a
# world-writable /tmp (SQLite temp files), copied with ownership intact.
RUN mkdir -p /out/pb_data /out/tmp \
 && chown -R 65532:65532 /out/pb_data \
 && chmod 1777 /out/tmp

FROM scratch
# The trust store: without it every outbound HTTPS call (Slack's response_url)
# dies with x509: certificate signed by unknown authority.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build --chown=65532:65532 /out/pb_data /pb_data
COPY --from=build /out/tmp /tmp
COPY --from=build /out/genui /genui
USER 65532:65532
EXPOSE 8090
VOLUME ["/pb_data"]
# `genui healthcheck` probes /health from inside, so no curl/wget is needed.
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD ["/genui", "healthcheck"]
ENTRYPOINT ["/genui"]
CMD ["serve", "--http=0.0.0.0:8090", "--dir=/pb_data"]
