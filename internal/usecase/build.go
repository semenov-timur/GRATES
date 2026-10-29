package usecase

import (
	"cmp"
	"context"
	"fmt"
	"slices"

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
	// Failed — упавшие тесты: сначала регрессии, затем продолжающие
	// падать, затем нестабильные; внутри группы — по имени.
	Failed []BuildResult
	// Fixed — тесты, исправленные в этой сборке.
	Fixed []BuildResult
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
	notable, err := uc.builds.ListNotableResults(ctx, id)
	if err != nil {
		return BuildDetails{}, fmt.Errorf("упавшие тесты сборки %d: %w", id, err)
	}

	var (
		sum      domain.Summary
		verdicts = make([]domain.Verdict, len(runs))
	)
	for i, r := range runs {
		sum.Total += r.Summary.Total
		sum.Passed += r.Summary.Passed
		sum.Failed += r.Summary.Failed
		sum.Skipped += r.Summary.Skipped
		verdicts[i] = r.Verdict
	}

	d := BuildDetails{
		Build:   b,
		Summary: sum,
		Verdict: domain.ComputeBuildVerdict(verdicts),
		Runs:    runs,
	}
	for _, r := range notable {
		if r.Status == domain.StatusFailed {
			d.Failed = append(d.Failed, r)
		} else {
			d.Fixed = append(d.Fixed, r)
		}
	}
	// Самое важное — сверху: новые поломки, потом старые, потом «мигающие».
	slices.SortStableFunc(d.Failed, func(a, b BuildResult) int {
		return cmp.Compare(failedOrder(a.Classification), failedOrder(b.Classification))
	})
	return d, nil
}

func failedOrder(c domain.Classification) int {
	switch c {
	case domain.ClassRegression:
		return 0
	case domain.ClassStillFailing:
		return 1
	case domain.ClassFlaky:
		return 2
	default:
		return 3
	}
}
