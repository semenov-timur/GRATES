package usecase

import (
	"context"
	"fmt"

	"grates/internal/domain"
)

// BuildsPageSize — сколько сборок на одной странице списка.
const BuildsPageSize = 20

// ListBuilds — сценарий просмотра списка сборок.
type ListBuilds struct {
	builds BuildReader
}

// NewListBuilds создаёт сценарий просмотра списка сборок.
func NewListBuilds(builds BuildReader) *ListBuilds {
	return &ListBuilds{builds: builds}
}

// BuildsQuery — параметры списка: фильтр и номер страницы (с 1).
type BuildsQuery struct {
	Filter BuildFilter
	Page   int
}

// BuildsPage — одна страница списка сборок.
type BuildsPage struct {
	Items []BuildOverview
	// Page — фактический номер страницы после приведения к допустимому диапазону.
	Page      int
	PageCount int
	Total     int
	// Projects и Branches — значения для фильтров.
	Projects []string
	Branches []string
}

// Execute возвращает страницу сборок с вердиктом по каждой.
func (uc *ListBuilds) Execute(ctx context.Context, q BuildsQuery) (BuildsPage, error) {
	total, err := uc.builds.CountBuilds(ctx, q.Filter)
	if err != nil {
		return BuildsPage{}, fmt.Errorf("подсчёт сборок: %w", err)
	}

	pageCount := (total + BuildsPageSize - 1) / BuildsPageSize
	// Номер из URL может быть любым: «?page=999» показывает последнюю страницу.
	page := min(max(q.Page, 1), max(pageCount, 1))

	items, err := uc.builds.ListBuilds(ctx, q.Filter, BuildsPageSize, (page-1)*BuildsPageSize)
	if err != nil {
		return BuildsPage{}, fmt.Errorf("список сборок: %w", err)
	}
	// Вердикт считает домен, а не SQL: правило должно быть в одном месте.
	// Упрощённый вердикт по общей сводке равен худшему из вердиктов прогонов.
	for i := range items {
		items[i].Verdict = domain.SimpleVerdict(items[i].Summary)
	}

	projects, branches, err := uc.builds.BuildFacets(ctx)
	if err != nil {
		return BuildsPage{}, fmt.Errorf("значения фильтров: %w", err)
	}

	return BuildsPage{
		Items:     items,
		Page:      page,
		PageCount: pageCount,
		Total:     total,
		Projects:  projects,
		Branches:  branches,
	}, nil
}
