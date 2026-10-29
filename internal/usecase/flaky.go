package usecase

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"grates/internal/domain"
)

// ListFlaky — сценарий поиска нестабильных тестов.
type ListFlaky struct {
	reader FlakyReader
	cfg    domain.AnalysisConfig
}

// NewListFlaky создаёт сценарий поиска нестабильных тестов.
func NewListFlaky(reader FlakyReader, cfg domain.AnalysisConfig) *ListFlaky {
	return &ListFlaky{reader: reader, cfg: cfg}
}

// FlakyTest — тест, нестабильный по одному ключу истории.
type FlakyTest struct {
	TestID   int64
	Test     string
	Project  string
	Branch   string
	Platform string
	Config   string
	Score    float64
	Flips    int
	// Points — последние результаты, от старых сборок к новым.
	Points []StatusPoint
}

// Execute возвращает тесты, которые нестабильны прямо сейчас: признак
// flaky выполнен для их последних HistoryWindow+1 результатов — то же
// окно, по которому классифицируется новый результат. Самые «мигающие» — первыми.
func (uc *ListFlaky) Execute(ctx context.Context) ([]FlakyTest, error) {
	points, err := uc.reader.RecentStatuses(ctx, uc.cfg.HistoryWindow+1)
	if err != nil {
		return nil, fmt.Errorf("недавняя история: %w", err)
	}

	var flaky []FlakyTest
	for _, group := range groupPoints(points) {
		statuses := make([]domain.Status, len(group))
		for i, p := range group {
			statuses[i] = p.Status
		}
		if !domain.IsFlaky(statuses, uc.cfg) {
			continue
		}
		first := group[0]
		flaky = append(flaky, FlakyTest{
			TestID: first.TestID, Test: first.Test, Project: first.Project,
			Branch: first.Branch, Platform: first.Platform, Config: first.Config,
			Score:  domain.FlakyScore(statuses),
			Flips:  domain.Flips(statuses),
			Points: group,
		})
	}

	slices.SortStableFunc(flaky, func(a, b FlakyTest) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Test, b.Test), cmp.Compare(a.Platform, b.Platform))
	})
	return flaky, nil
}

// groupPoints режет упорядоченный поток точек на группы «тест + ключ истории».
func groupPoints(points []StatusPoint) [][]StatusPoint {
	var groups [][]StatusPoint
	for i, p := range points {
		if i == 0 || !sameSeries(points[i-1], p) {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], p)
	}
	return groups
}

func sameSeries(a, b StatusPoint) bool {
	return a.TestID == b.TestID && a.Branch == b.Branch && a.Platform == b.Platform && a.Config == b.Config
}
