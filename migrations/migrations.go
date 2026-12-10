// Package migrations — SQL migratsiyalar (golang-migrate), binarga qóşilgan.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
