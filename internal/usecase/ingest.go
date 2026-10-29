package usecase

import (
	"context"
	"fmt"

	"grates/internal/domain"
)

// IngestReport — сценарий приёма отчёта о прогоне от CI.
type IngestReport struct {
	store   ReportStore
	history HistoryReader
	cfg     domain.AnalysisConfig
}

// NewIngestReport создаёт сценарий приёма отчёта.
func NewIngestReport(store ReportStore, history HistoryReader, cfg domain.AnalysisConfig) *IngestReport {
	return &IngestReport{store: store, history: history, cfg: cfg}
}

// IngestResult — то, что CI получает в ответ на отчёт.
type IngestResult struct {
	RunID    int64
	BuildID  int64
	Analysis domain.RunAnalysis
}

// Execute проверяет отчёт, классифицирует результаты по истории,
// считает вердикт прогона и сохраняет всё вместе.
// Некорректный отчёт отклоняется с *domain.ValidationError до обращения к БД.
func (uc *IngestReport) Execute(ctx context.Context, rep domain.Report) (IngestResult, error) {
	if err := rep.Validate(); err != nil {
		return IngestResult{}, err
	}
	rep = rep.Normalized()

	names := make([]string, len(rep.Results))
	for i, r := range rep.Results {
		names[i] = r.Test
	}
	// История берётся только из уже принятых сборок с меньшим номером:
	// если отчёт по #25 придёт раньше, чем по #24, классификация #25
	// посчитается без #24. Известное ограничение (docs/decisions.md).
	history, err := uc.history.PreviousStatuses(ctx, rep.Key(), rep.BuildNumber, uc.cfg.HistoryWindow, names)
	if err != nil {
		return IngestResult{}, fmt.Errorf("чтение истории: %w", err)
	}

	analysis := domain.Analyze(rep, history, uc.cfg)

	saved, err := uc.store.SaveRun(ctx, rep, analysis)
	if err != nil {
		return IngestResult{}, fmt.Errorf("сохранение прогона: %w", err)
	}

	return IngestResult{RunID: saved.RunID, BuildID: saved.BuildID, Analysis: analysis}, nil
}
