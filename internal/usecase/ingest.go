package usecase

import (
	"context"
	"fmt"

	"grates/internal/domain"
)

// IngestReport — сценарий приёма отчёта о прогоне от CI.
type IngestReport struct {
	store ReportStore
}

// NewIngestReport создаёт сценарий приёма отчёта.
func NewIngestReport(store ReportStore) *IngestReport {
	return &IngestReport{store: store}
}

// IngestResult — то, что CI получает в ответ на отчёт.
type IngestResult struct {
	RunID   int64
	BuildID int64
	Summary domain.Summary
	Verdict domain.Verdict
}

// Execute проверяет отчёт, считает сводку и вердикт прогона и сохраняет его.
// Некорректный отчёт отклоняется с *domain.ValidationError до обращения к БД.
func (uc *IngestReport) Execute(ctx context.Context, rep domain.Report) (IngestResult, error) {
	if err := rep.Validate(); err != nil {
		return IngestResult{}, err
	}
	rep = rep.Normalized()

	summary := domain.Summarize(rep.Results)
	analysis := domain.RunAnalysis{
		Summary: summary,
		Verdict: domain.SimpleVerdict(summary),
	}

	saved, err := uc.store.SaveRun(ctx, rep, analysis)
	if err != nil {
		return IngestResult{}, fmt.Errorf("сохранение прогона: %w", err)
	}

	return IngestResult{
		RunID:   saved.RunID,
		BuildID: saved.BuildID,
		Summary: analysis.Summary,
		Verdict: analysis.Verdict,
	}, nil
}
