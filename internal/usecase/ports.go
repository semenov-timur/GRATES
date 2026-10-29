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

// HistoryReader читает историю результатов для анализа нового отчёта.
type HistoryReader interface {
	// PreviousStatuses — до limit последних статусов passed/failed каждого
	// теста из tests с тем же ключом истории в сборках с номером меньше
	// buildNumber, от старых к новым. Тесты без истории в ответ не попадают.
	PreviousStatuses(ctx context.Context, key domain.RunKey, buildNumber, limit int,
		tests []string) (map[string][]domain.Status, error)
}

// FlakyReader читает недавнюю историю всех тестов для поиска нестабильных.
type FlakyReader interface {
	// RecentStatuses — до perKey последних результатов passed/failed каждого
	// теста по каждому ключу истории, сгруппированные по тесту и ключу,
	// внутри группы — от старых сборок к новым.
	RecentStatuses(ctx context.Context, perKey int) ([]StatusPoint, error)
}

// BuildReader читает сборки. Методы, ищущие запись по id, возвращают
// domain.ErrNotFound, если её нет.
type BuildReader interface {
	// ListBuilds возвращает сборки по фильтру, новые (по номеру) первыми,
	// со сводкой по всем их прогонам.
	ListBuilds(ctx context.Context, f BuildFilter, limit, offset int) ([]BuildOverview, error)
	// CountBuilds — сколько сборок подходит под фильтр (для пагинации).
	CountBuilds(ctx context.Context, f BuildFilter) (int, error)
	// BuildFacets — все проекты и ветки, для которых есть сборки.
	BuildFacets(ctx context.Context) (projects, branches []string, err error)
	GetBuild(ctx context.Context, id int64) (domain.Build, error)
	// ListRuns — прогоны сборки по платформам и конфигурациям.
	ListRuns(ctx context.Context, buildID int64) ([]domain.Run, error)
	// ListNotableResults — упавшие и исправленные тесты во всех прогонах сборки.
	ListNotableResults(ctx context.Context, buildID int64) ([]BuildResult, error)
	// ListBuildResults — все результаты всех прогонов сборки,
	// по имени теста, затем по платформе и конфигурации.
	ListBuildResults(ctx context.Context, buildID int64) ([]BuildResult, error)
}

// RunReader читает прогоны и их результаты.
type RunReader interface {
	// GetRun возвращает прогон вместе с его сборкой.
	GetRun(ctx context.Context, id int64) (domain.Run, domain.Build, error)
	// ListRunResults — результаты прогона; status == "" — все статусы.
	// Упавшие идут первыми, внутри статуса — по имени теста.
	ListRunResults(ctx context.Context, runID int64, status domain.Status) ([]ResultRow, error)
}

// TestReader читает тесты и их историю.
type TestReader interface {
	GetTest(ctx context.Context, id int64) (domain.Test, error)
	// TestHistory — до perKey последних результатов теста для каждого
	// сочетания (ветка, платформа, конфигурация), от старых сборок к новым.
	TestHistory(ctx context.Context, testID int64, perKey int) ([]HistoryEntry, error)
}

// BuildFilter — условия отбора сборок; пустое поле — без ограничения.
type BuildFilter struct {
	Project string
	Branch  string
}

// BuildOverview — сборка со сводкой по всем её прогонам.
type BuildOverview struct {
	Build       domain.Build
	Platforms   []string
	Summary     domain.Summary
	RunVerdicts []domain.Verdict
	// Verdict вычисляет сценарий по RunVerdicts.
	Verdict domain.Verdict
}

// ResultRow — результат теста в прогоне вместе с id теста (для ссылок).
type ResultRow struct {
	TestID     int64
	Test       string
	Status     domain.Status
	DurationMs *int
	Error      string
	// Classification пуста для результатов, принятых до появления анализа.
	Classification domain.Classification
}

// BuildResult — результат теста в одном из прогонов сборки.
type BuildResult struct {
	ResultRow
	RunID    int64
	Platform string
	Config   string
}

// HistoryEntry — результат теста в одной из сборок.
type HistoryEntry struct {
	BuildID        int64
	BuildNumber    int
	Branch         string
	RunID          int64
	Platform       string
	Config         string
	Status         domain.Status
	DurationMs     *int
	Error          string
	Classification domain.Classification
}

// StatusPoint — статус теста в одной сборке по одному ключу истории.
type StatusPoint struct {
	TestID      int64
	Test        string
	Project     string
	Branch      string
	Platform    string
	Config      string
	BuildID     int64
	BuildNumber int
	Status      domain.Status
}
