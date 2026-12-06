// Package web embeds the built Svelte single-page app into the Go binary so the
// production image is one distroless container with no asset sidecar.
//
// The directory is the same one Bun/Vite writes to (`web/dist`). `make web`
// builds it; the committed .gitkeep keeps `go build ./...` working on a fresh
// clone before that step, where the server answers a plain "frontend not built"
// instead of panicking.
package web

import "embed"

// Dist holds the built frontend: index.html, sw.js, the manifest, icons, and
// Vite's content-hashed assets.
//
//go:embed all:dist
var Dist embed.FS
