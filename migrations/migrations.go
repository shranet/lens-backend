// Package migrations — SQL migratsiyalar (golang-migrate), binarga qöşilgan.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
