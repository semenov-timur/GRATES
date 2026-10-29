package usecase

import (
	"context"
	"fmt"

	"grates/internal/domain"
)

// GetRun — сценарий просмотра прогона.
type GetRun struct {
	runs RunReader
}

// NewGetRun создаёт сценарий просмотра прогона.
func NewGetRun(runs RunReader) *GetRun {
	return &GetRun{runs: runs}
}

// RunDetails — прогон, его сборка и результаты.
type RunDetails struct {
	Build   domain.Build
	Run     domain.Run
	Status  domain.Status
	Results []ResultRow
}

// Execute возвращает прогон с результатами, отфильтрованными по статусу.
// Недопустимый статус фильтра трактуется как «все»: это параметр URL,
// и опечатка в нём не повод показывать ошибку.
func (uc *GetRun) Execute(ctx context.Context, id int64, status domain.Status) (RunDetails, error) {
	if !status.Valid() {
		status = ""
	}
	run, build, err := uc.runs.GetRun(ctx, id)
	if err != nil {
		return RunDetails{}, fmt.Errorf("прогон %d: %w", id, err)
	}
	results, err := uc.runs.ListRunResults(ctx, id, status)
	if err != nil {
		return RunDetails{}, fmt.Errorf("результаты прогона %d: %w", id, err)
	}
	return RunDetails{Build: build, Run: run, Status: status, Results: results}, nil
}
