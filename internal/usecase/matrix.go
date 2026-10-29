package usecase

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"grates/internal/domain"
)

// GetPlatformMatrix — сценарий матрицы «тест × платформа» для сборки.
type GetPlatformMatrix struct {
	builds BuildReader
}

// NewGetPlatformMatrix создаёт сценарий матрицы платформ.
func NewGetPlatformMatrix(builds BuildReader) *GetPlatformMatrix {
	return &GetPlatformMatrix{builds: builds}
}

// PlatformMatrix — результаты сборки, разложенные по тестам и прогонам.
type PlatformMatrix struct {
	Build   domain.Build
	Columns []domain.Run
	// Rows — тесты; при onlyDiff — только различающиеся.
	Rows []MatrixRow
	// TotalTests и DiffTests считаются по всем тестам, независимо от фильтра.
	TotalTests int
	DiffTests  int
	OnlyDiff   bool
}

// MatrixRow — один тест во всех прогонах сборки.
type MatrixRow struct {
	TestID int64
	Test   string
	// Cells[i] относится к Columns[i].
	Cells []MatrixCell
	// Differs — тест где-то прошёл, а где-то упал (domain.PlatformsDiffer).
	Differs bool
	Failed  int
}

// MatrixCell — результат теста в одном прогоне; Present == false — тест
// в этом прогоне не запускался.
type MatrixCell struct {
	Present bool
	BuildResult
}

// Execute строит матрицу. Сверху — тесты, результат которых различается
// между платформами, затем падающие везде, затем остальные; внутри групп — по имени.
func (uc *GetPlatformMatrix) Execute(ctx context.Context, buildID int64, onlyDiff bool) (PlatformMatrix, error) {
	b, err := uc.builds.GetBuild(ctx, buildID)
	if err != nil {
		return PlatformMatrix{}, fmt.Errorf("сборка %d: %w", buildID, err)
	}
	runs, err := uc.builds.ListRuns(ctx, buildID)
	if err != nil {
		return PlatformMatrix{}, fmt.Errorf("прогоны сборки %d: %w", buildID, err)
	}
	results, err := uc.builds.ListBuildResults(ctx, buildID)
	if err != nil {
		return PlatformMatrix{}, fmt.Errorf("результаты сборки %d: %w", buildID, err)
	}

	column := make(map[int64]int, len(runs))
	for i, r := range runs {
		column[r.ID] = i
	}

	var rows []MatrixRow
	rowOf := map[int64]int{}
	for _, res := range results {
		i, ok := rowOf[res.TestID]
		if !ok {
			i = len(rows)
			rowOf[res.TestID] = i
			rows = append(rows, MatrixRow{TestID: res.TestID, Test: res.Test, Cells: make([]MatrixCell, len(runs))})
		}
		if c, ok := column[res.RunID]; ok {
			rows[i].Cells[c] = MatrixCell{Present: true, BuildResult: res}
		}
	}

	m := PlatformMatrix{Build: b, Columns: runs, TotalTests: len(rows), OnlyDiff: onlyDiff}
	for i := range rows {
		statuses := make([]domain.Status, 0, len(runs))
		for _, c := range rows[i].Cells {
			if c.Present {
				statuses = append(statuses, c.Status)
				if c.Status == domain.StatusFailed {
					rows[i].Failed++
				}
			}
		}
		rows[i].Differs = domain.PlatformsDiffer(statuses)
		if rows[i].Differs {
			m.DiffTests++
		}
	}

	slices.SortStableFunc(rows, func(a, b MatrixRow) int {
		return cmp.Or(cmp.Compare(rowGroup(a), rowGroup(b)), cmp.Compare(a.Test, b.Test))
	})
	if onlyDiff {
		rows = slices.DeleteFunc(rows, func(r MatrixRow) bool { return !r.Differs })
	}
	m.Rows = rows
	return m, nil
}

func rowGroup(r MatrixRow) int {
	switch {
	case r.Differs:
		return 0
	case r.Failed > 0:
		return 1
	default:
		return 2
	}
}
