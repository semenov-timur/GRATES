// Package usecase содержит сценарии работы сервиса и порты — интерфейсы,
// через которые сценарии обращаются к хранилищу. Реализации портов живут
// во внешнем слое (adapter/postgres), поэтому сценарии не знают про SQL.
package usecase

import (
	"context"

	"grates/internal/domain"
)

// ReportStore сохраняет принятые отчёты.
type ReportStore interface {
	// SaveRun в одной транзакции находит или создаёт сборку и тесты,
	// сохраняет прогон и все результаты. Если прогон с тем же
	// (build, platform, config) уже есть — возвращает *domain.RunExistsError.
	SaveRun(ctx context.Context, rep domain.Report, a domain.RunAnalysis) (domain.SavedRun, error)
}

// BuildReader читает сборки для страниц интерфейса.
type BuildReader interface {
	// ListBuilds возвращает до limit сборок, новые (по номеру) первыми,
	// со сводкой по всем их прогонам.
	ListBuilds(ctx context.Context, limit int) ([]BuildOverview, error)
}

// BuildOverview — сборка со сводкой по всем её прогонам.
type BuildOverview struct {
	Build     domain.Build
	Platforms []string
	Summary   domain.Summary
	Verdict   domain.Verdict
}
