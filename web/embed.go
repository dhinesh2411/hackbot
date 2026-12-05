// Package web exposes the built Next.js static export.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:out
var dist embed.FS

// Dist returns the static export root.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "out")
	if err != nil {
		panic(err) // impossible with the embed pattern
	}
	return sub
}
