package usecase

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"grates/internal/domain"
)

// Глубина истории на странице теста.
const (
	HistoryPerKey     = 30
	recentFailuresMax = 20
)

// GetTestHistory — сценарий просмотра истории теста.
type GetTestHistory struct {
	tests TestReader
}

// NewGetTestHistory создаёт сценарий просмотра истории теста.
func NewGetTestHistory(tests TestReader) *GetTestHistory {
	return &GetTestHistory{tests: tests}
}

// TestHistory — история теста, разбитая по ключам истории.
type TestHistory struct {
	Test   domain.Test
	Series []HistorySeries
	// RecentFailures — последние падения на всех платформах, новые первыми.
	RecentFailures []HistoryEntry
}

// HistorySeries — результаты теста для одного сочетания
// (ветка, платформа, конфигурация), от старых сборок к новым.
type HistorySeries struct {
	Branch   string
	Platform string
	Config   string
	Entries  []HistoryEntry
	Passed   int
	Failed   int
}

// Execute возвращает историю теста или ошибку domain.ErrNotFound.
func (uc *GetTestHistory) Execute(ctx context.Context, id int64) (TestHistory, error) {
	t, err := uc.tests.GetTest(ctx, id)
	if err != nil {
		return TestHistory{}, fmt.Errorf("тест %d: %w", id, err)
	}
	entries, err := uc.tests.TestHistory(ctx, id, HistoryPerKey)
	if err != nil {
		return TestHistory{}, fmt.Errorf("история теста %d: %w", id, err)
	}

	return TestHistory{
		Test:           t,
		Series:         groupSeries(entries),
		RecentFailures: recentFailures(entries),
	}, nil
}

// groupSeries раскладывает записи по ключам истории. Порядок записей
// внутри серии сохраняется (хранилище отдаёт их от старых к новым).
func groupSeries(entries []HistoryEntry) []HistorySeries {
	type key struct{ branch, platform, config string }
	index := map[key]int{}
	var series []HistorySeries

	for _, e := range entries {
		k := key{e.Branch, e.Platform, e.Config}
		i, ok := index[k]
		if !ok {
			i = len(series)
			index[k] = i
			series = append(series, HistorySeries{Branch: e.Branch, Platform: e.Platform, Config: e.Config})
		}
		s := &series[i]
		s.Entries = append(s.Entries, e)
		switch e.Status {
		case domain.StatusPassed:
			s.Passed++
		case domain.StatusFailed:
			s.Failed++
		}
	}

	slices.SortFunc(series, func(a, b HistorySeries) int {
		return cmp.Or(cmp.Compare(a.Branch, b.Branch), cmp.Compare(a.Platform, b.Platform), cmp.Compare(a.Config, b.Config))
	})
	return series
}

func recentFailures(entries []HistoryEntry) []HistoryEntry {
	var failed []HistoryEntry
	for _, e := range entries {
		if e.Status == domain.StatusFailed {
			failed = append(failed, e)
		}
	}
	slices.SortStableFunc(failed, func(a, b HistoryEntry) int {
		return cmp.Or(cmp.Compare(b.BuildNumber, a.BuildNumber), cmp.Compare(a.Platform, b.Platform))
	})
	if len(failed) > recentFailuresMax {
		failed = failed[:recentFailuresMax]
	}
	return failed
}
