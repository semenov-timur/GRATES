// Package web встраивает в бинарник HTML-шаблоны и статику, чтобы сервис
// не зависел от рабочего каталога и запускался из Docker-образа без исходников.
package web

import "embed"

// Assets — каталоги templates/ и static/.
//
//go:embed templates static
var Assets embed.FS
