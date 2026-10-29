package web

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
)

// View-модели содержат уже готовые к выводу строки и URL:
// шаблоны ничего не вычисляют и не форматируют.

const dateLayout = "02.01.2006 15:04"

// layout — общие данные для шапки страницы.
type layout struct {
	Title string
	// Nav — активный пункт меню.
	Nav    string
	Crumbs []crumb
}

// crumb — элемент «хлебных крошек»; у последнего URL пустой.
type crumb struct {
	Label string
	URL   string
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

type statusView struct {
	Class string
	Label string
	Icon  string
}

func newStatusView(s domain.Status) statusView {
	switch s {
	case domain.StatusPassed:
		return statusView{Class: "passed", Label: "Пройден", Icon: "✓"}
	case domain.StatusFailed:
		return statusView{Class: "failed", Label: "Провален", Icon: "✗"}
	case domain.StatusSkipped:
		return statusView{Class: "skipped", Label: "Пропущен", Icon: "–"}
	default:
		return statusView{Class: "unknown", Label: string(s), Icon: "?"}
	}
}

// summaryView — сводка и ширины сегментов полоски (в процентах).
type summaryView struct {
	Total, Passed, Failed, Skipped int
	PassedPct, FailedPct           int
	SkippedPct                     int
}

func newSummaryView(s domain.Summary) summaryView {
	v := summaryView{Total: s.Total, Passed: s.Passed, Failed: s.Failed, Skipped: s.Skipped}
	if s.Total > 0 {
		v.FailedPct = pct(s.Failed, s.Total)
		v.SkippedPct = pct(s.Skipped, s.Total)
		// Остаток отдаём пройденным, чтобы сумма всегда была 100 %.
		v.PassedPct = 100 - v.FailedPct - v.SkippedPct
	}
	return v
}

// pct округляет долю вверх, чтобы единичное падение было видно на полоске.
func pct(part, total int) int {
	if part == 0 {
		return 0
	}
	return max(1, (part*100+total-1)/total)
}

func buildURL(id int64) string { return "/builds/" + strconv.FormatInt(id, 10) }
func runURL(id int64) string   { return "/runs/" + strconv.FormatInt(id, 10) }
func testURL(id int64) string  { return "/tests/" + strconv.FormatInt(id, 10) }

func buildLabel(b domain.Build) string {
	return fmt.Sprintf("%s · %s · #%d", b.Project, b.Branch, b.Number)
}

// formatMs выводит длительность по-человечески: «850 мс», «4,2 с», «1 мин 05 с».
func formatMs(ms *int) string {
	if ms == nil {
		return "—"
	}
	return formatDuration(time.Duration(*ms) * time.Millisecond)
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%d мс", d.Milliseconds())
	case d < time.Minute:
		return strings.Replace(fmt.Sprintf("%.1f с", d.Seconds()), ".", ",", 1)
	case d < time.Hour:
		return fmt.Sprintf("%d мин %02d с", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%d ч %02d мин", int(d.Hours()), int(d.Minutes())%60)
	}
}

func formatSpan(start, end *time.Time) string {
	if start == nil || end == nil {
		return "—"
	}
	return formatDuration(end.Sub(*start))
}

func formatTime(t *time.Time, loc *time.Location) string {
	if t == nil {
		return "—"
	}
	return t.In(loc).Format(dateLayout)
}

// ---- Список сборок ----

type buildsPage struct {
	layout
	Builds     []buildRow
	Total      int
	Project    string
	Branch     string
	Filtered   bool
	Projects   []option
	Branches   []option
	Pagination pagination
}

type option struct {
	Value    string
	Selected bool
}

type pagination struct {
	Page, PageCount int
	PrevURL         string
	NextURL         string
}

// buildRow — строка таблицы сборок.
type buildRow struct {
	URL       string
	Number    int
	Project   string
	Branch    string
	CreatedAt string
	Platforms string
	Passed    int
	Total     int
	Verdict   verdictView
}

func options(values []string, selected string) []option {
	opts := make([]option, len(values))
	for i, v := range values {
		opts[i] = option{Value: v, Selected: v == selected}
	}
	return opts
}

// listURL строит ссылку на список с сохранением фильтров.
func listURL(f usecase.BuildFilter, page int) string {
	q := url.Values{}
	if f.Project != "" {
		q.Set("project", f.Project)
	}
	if f.Branch != "" {
		q.Set("branch", f.Branch)
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if len(q) == 0 {
		return "/builds"
	}
	return "/builds?" + q.Encode()
}

func newBuildsPage(p usecase.BuildsPage, f usecase.BuildFilter, loc *time.Location) buildsPage {
	rows := make([]buildRow, len(p.Items))
	for i, it := range p.Items {
		rows[i] = buildRow{
			URL:       buildURL(it.Build.ID),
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

	pg := pagination{Page: p.Page, PageCount: p.PageCount}
	if p.Page > 1 {
		pg.PrevURL = listURL(f, p.Page-1)
	}
	if p.Page < p.PageCount {
		pg.NextURL = listURL(f, p.Page+1)
	}

	return buildsPage{
		layout:     layout{Title: "Сборки", Nav: "builds"},
		Builds:     rows,
		Total:      p.Total,
		Project:    f.Project,
		Branch:     f.Branch,
		Filtered:   f.Project != "" || f.Branch != "",
		Projects:   options(p.Projects, f.Project),
		Branches:   options(p.Branches, f.Branch),
		Pagination: pg,
	}
}

// ---- Сборка ----

type buildPage struct {
	layout
	Number    int
	Project   string
	Branch    string
	CreatedAt string
	Summary   summaryView
	Verdict   verdictView
	Runs      []runCard
	Failed    []failedRow
}

type runCard struct {
	URL      string
	Platform string
	Config   string
	Duration string
	Summary  summaryView
	Verdict  verdictView
}

type failedRow struct {
	TestURL  string
	Test     string
	RunURL   string
	Platform string
	Config   string
	Duration string
	Error    string
}

func newBuildPage(d usecase.BuildDetails, loc *time.Location) buildPage {
	runs := make([]runCard, len(d.Runs))
	for i, r := range d.Runs {
		runs[i] = runCard{
			URL:      runURL(r.ID),
			Platform: r.Platform,
			Config:   r.Config,
			Duration: formatSpan(r.StartedAt, r.FinishedAt),
			Summary:  newSummaryView(r.Summary),
			Verdict:  newVerdictView(r.Verdict),
		}
	}
	failed := make([]failedRow, len(d.Failed))
	for i, f := range d.Failed {
		failed[i] = failedRow{
			TestURL:  testURL(f.TestID),
			Test:     f.Test,
			RunURL:   runURL(f.RunID),
			Platform: f.Platform,
			Config:   f.Config,
			Duration: formatMs(f.DurationMs),
			Error:    f.Error,
		}
	}

	b := d.Build
	return buildPage{
		layout: layout{
			Title:  fmt.Sprintf("Сборка #%d · %s/%s", b.Number, b.Project, b.Branch),
			Nav:    "builds",
			Crumbs: []crumb{{Label: "Сборки", URL: "/builds"}, {Label: buildLabel(b)}},
		},
		Number:    b.Number,
		Project:   b.Project,
		Branch:    b.Branch,
		CreatedAt: b.CreatedAt.In(loc).Format(dateLayout),
		Summary:   newSummaryView(d.Summary),
		Verdict:   newVerdictView(d.Verdict),
		Runs:      runs,
		Failed:    failed,
	}
}

// ---- Прогон ----

type runPage struct {
	layout
	BuildURL   string
	Number     int
	Project    string
	Branch     string
	Platform   string
	Config     string
	StartedAt  string
	FinishedAt string
	ReceivedAt string
	Duration   string
	Summary    summaryView
	Verdict    verdictView
	Tabs       []tab
	Results    []resultRow
	// Filtered — показана только часть результатов.
	Filtered bool
}

type tab struct {
	Label  string
	Count  int
	URL    string
	Active bool
}

type resultRow struct {
	TestURL  string
	Test     string
	Status   statusView
	Duration string
	Error    string
}

func newRunPage(d usecase.RunDetails, loc *time.Location) runPage {
	r, b := d.Run, d.Build
	base := runURL(r.ID)
	tabs := []tab{
		{Label: "Все", Count: r.Summary.Total, URL: base, Active: d.Status == ""},
		{Label: "Провалены", Count: r.Summary.Failed, URL: base + "?status=failed", Active: d.Status == domain.StatusFailed},
		{Label: "Пропущены", Count: r.Summary.Skipped, URL: base + "?status=skipped", Active: d.Status == domain.StatusSkipped},
		{Label: "Пройдены", Count: r.Summary.Passed, URL: base + "?status=passed", Active: d.Status == domain.StatusPassed},
	}

	results := make([]resultRow, len(d.Results))
	for i, res := range d.Results {
		results[i] = resultRow{
			TestURL:  testURL(res.TestID),
			Test:     res.Test,
			Status:   newStatusView(res.Status),
			Duration: formatMs(res.DurationMs),
			Error:    res.Error,
		}
	}

	return runPage{
		layout: layout{
			Title: fmt.Sprintf("Прогон %s · %s · #%d", r.Platform, r.Config, b.Number),
			Nav:   "builds",
			Crumbs: []crumb{
				{Label: "Сборки", URL: "/builds"},
				{Label: buildLabel(b), URL: buildURL(b.ID)},
				{Label: r.Platform + " · " + r.Config},
			},
		},
		BuildURL:   buildURL(b.ID),
		Number:     b.Number,
		Project:    b.Project,
		Branch:     b.Branch,
		Platform:   r.Platform,
		Config:     r.Config,
		StartedAt:  formatTime(r.StartedAt, loc),
		FinishedAt: formatTime(r.FinishedAt, loc),
		ReceivedAt: r.ReceivedAt.In(loc).Format(dateLayout),
		Duration:   formatSpan(r.StartedAt, r.FinishedAt),
		Summary:    newSummaryView(r.Summary),
		Verdict:    newVerdictView(r.Verdict),
		Tabs:       tabs,
		Results:    results,
		Filtered:   d.Status != "",
	}
}

// ---- История теста ----

type testPage struct {
	layout
	Name     string
	Project  string
	Series   []seriesView
	Failures []failureRow
	Depth    int
}

type seriesView struct {
	Branch   string
	Platform string
	Config   string
	Cells    []historyCell
	Passed   int
	Failed   int
	Last     statusView
}

type historyCell struct {
	URL    string
	Status statusView
	Title  string
}

type failureRow struct {
	BuildURL    string
	BuildNumber int
	RunURL      string
	Platform    string
	Config      string
	Branch      string
	Error       string
}

func newTestPage(h usecase.TestHistory) testPage {
	series := make([]seriesView, len(h.Series))
	for i, s := range h.Series {
		cells := make([]historyCell, len(s.Entries))
		for j, e := range s.Entries {
			st := newStatusView(e.Status)
			cells[j] = historyCell{
				URL:    buildURL(e.BuildID),
				Status: st,
				Title:  fmt.Sprintf("Сборка #%d · %s", e.BuildNumber, st.Label),
			}
		}
		sv := seriesView{Branch: s.Branch, Platform: s.Platform, Config: s.Config, Cells: cells, Passed: s.Passed, Failed: s.Failed}
		if n := len(s.Entries); n > 0 {
			sv.Last = newStatusView(s.Entries[n-1].Status)
		}
		series[i] = sv
	}

	failures := make([]failureRow, len(h.RecentFailures))
	for i, f := range h.RecentFailures {
		failures[i] = failureRow{
			BuildURL:    buildURL(f.BuildID),
			BuildNumber: f.BuildNumber,
			RunURL:      runURL(f.RunID),
			Platform:    f.Platform,
			Config:      f.Config,
			Branch:      f.Branch,
			Error:       f.Error,
		}
	}

	return testPage{
		layout: layout{
			Title:  h.Test.Name,
			Nav:    "builds",
			Crumbs: []crumb{{Label: "Сборки", URL: "/builds"}, {Label: "Тест " + h.Test.Name}},
		},
		Name:     h.Test.Name,
		Project:  h.Test.Project,
		Series:   series,
		Failures: failures,
		Depth:    usecase.HistoryPerKey,
	}
}

// ---- Ошибки ----

type errorPage struct {
	layout
	Code    int
	Message string
}
