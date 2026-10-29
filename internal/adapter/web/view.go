package web

import (
	"strings"
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
)

const dateLayout = "02.01.2006 15:04"

// layout — общие данные для шапки страницы.
type layout struct {
	Title string
	// Nav — активный пункт меню.
	Nav string
}

type buildsPage struct {
	layout
	Builds []buildRow
}

// buildRow — строка таблицы сборок, уже готовая к выводу:
// шаблон ничего не вычисляет и не форматирует.
type buildRow struct {
	Number    int
	Project   string
	Branch    string
	CreatedAt string
	Platforms string
	Passed    int
	Total     int
	Verdict   verdictView
}

type verdictView struct {
	// Class — суффикс CSS-класса цвета, Label — тот же вердикт текстом,
	// чтобы цвет не был единственным носителем смысла.
	Class string
	Label string
}

func newVerdictView(v domain.Verdict) verdictView {
	switch v {
	case domain.VerdictGreen:
		return verdictView{Class: "green", Label: "Зелёная"}
	case domain.VerdictYellow:
		return verdictView{Class: "yellow", Label: "Жёлтая"}
	case domain.VerdictRed:
		return verdictView{Class: "red", Label: "Красная"}
	default:
		return verdictView{Class: "unknown", Label: "—"}
	}
}

func newBuildsPage(items []usecase.BuildOverview, loc *time.Location) buildsPage {
	rows := make([]buildRow, len(items))
	for i, it := range items {
		rows[i] = buildRow{
			Number:    it.Build.Number,
			Project:   it.Build.Project,
			Branch:    it.Build.Branch,
			CreatedAt: it.Build.CreatedAt.In(loc).Format(dateLayout),
			Platforms: strings.Join(it.Platforms, ", "),
			Passed:    it.Summary.Passed,
			Total:     it.Summary.Total,
			Verdict:   newVerdictView(it.Verdict),
		}
	}
	return buildsPage{layout: layout{Title: "Сборки", Nav: "builds"}, Builds: rows}
}
