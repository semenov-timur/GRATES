package usecase

import (
	"context"
	"fmt"

	"grates/internal/domain"
)

// buildsPageSize — сколько сборок показывать в списке, пока нет пагинации.
const buildsPageSize = 50

// ListBuilds — сценарий просмотра списка сборок.
type ListBuilds struct {
	builds BuildReader
}

// NewListBuilds создаёт сценарий просмотра списка сборок.
func NewListBuilds(builds BuildReader) *ListBuilds {
	return &ListBuilds{builds: builds}
}

// Execute возвращает последние сборки с вердиктом по каждой.
func (uc *ListBuilds) Execute(ctx context.Context) ([]BuildOverview, error) {
	items, err := uc.builds.ListBuilds(ctx, buildsPageSize)
	if err != nil {
		return nil, fmt.Errorf("список сборок: %w", err)
	}
	// Вердикт считает домен, а не SQL: правило должно быть в одном месте.
	// Упрощённый вердикт по общей сводке равен худшему из вердиктов прогонов.
	for i := range items {
		items[i].Verdict = domain.SimpleVerdict(items[i].Summary)
	}
	return items, nil
}
