// Package migrations встраивает SQL-миграции в бинарник, чтобы сервис
// мог применить их при старте без доступа к исходникам.
package migrations

import "embed"

// FS — SQL-файлы миграций в формате goose.
//
//go:embed *.sql
var FS embed.FS
