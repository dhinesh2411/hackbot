// Package db exposes the embedded SQL migration set.
package db

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the migrations filesystem rooted at migrations/.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err) // impossible: the embed pattern guarantees the directory
	}
	return sub
}
