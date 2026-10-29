package usecase

import (
	"context"
	"fmt"

	"grates/internal/domain"
)

// GetBuild — сценарий просмотра одной сборки.
type GetBuild struct {
	builds BuildReader
}

// NewGetBuild создаёт сценарий просмотра сборки.
func NewGetBuild(builds BuildReader) *GetBuild {
	return &GetBuild{builds: builds}
}

// BuildDetails — сборка с прогонами и упавшими тестами.
type BuildDetails struct {
	Build   domain.Build
	Summary domain.Summary
	Verdict domain.Verdict
	Runs    []domain.Run
	Failed  []FailedResult
}

// Execute возвращает сборку или ошибку, распознаваемую как domain.ErrNotFound.
func (uc *GetBuild) Execute(ctx context.Context, id int64) (BuildDetails, error) {
	b, err := uc.builds.GetBuild(ctx, id)
	if err != nil {
		return BuildDetails{}, fmt.Errorf("сборка %d: %w", id, err)
	}
	runs, err := uc.builds.ListRuns(ctx, id)
	if err != nil {
		return BuildDetails{}, fmt.Errorf("прогоны сборки %d: %w", id, err)
	}
	failed, err := uc.builds.ListFailedResults(ctx, id)
	if err != nil {
		return BuildDetails{}, fmt.Errorf("упавшие тесты сборки %d: %w", id, err)
	}

	var sum domain.Summary
	for _, r := range runs {
		sum.Total += r.Summary.Total
		sum.Passed += r.Summary.Passed
		sum.Failed += r.Summary.Failed
		sum.Skipped += r.Summary.Skipped
	}

	return BuildDetails{
		Build:   b,
		Summary: sum,
		Verdict: domain.SimpleVerdict(sum),
		Runs:    runs,
		Failed:  failed,
	}, nil
}
