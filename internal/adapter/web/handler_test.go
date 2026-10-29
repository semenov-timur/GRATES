package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
	assets "grates/web"
)

var t0 = time.Date(2026, 10, 28, 23, 42, 0, 0, time.UTC)

func ms(v int) *int { return &v }

// fakes — заглушки всех сценариев; err, если задан, возвращает каждая.
type fakes struct {
	page      usecase.BuildsPage
	gotQuery  usecase.BuildsQuery
	build     usecase.BuildDetails
	run       usecase.RunDetails
	gotStatus domain.Status
	history   usecase.TestHistory
	flaky     []usecase.FlakyTest
	matrix    usecase.PlatformMatrix
	gotOnly   bool
	err       error
}

type (
	listFn    func(context.Context, usecase.BuildsQuery) (usecase.BuildsPage, error)
	buildFn   func(context.Context, int64) (usecase.BuildDetails, error)
	runFn     func(context.Context, int64, domain.Status) (usecase.RunDetails, error)
	historyFn func(context.Context, int64) (usecase.TestHistory, error)
	flakyFn   func(context.Context) ([]usecase.FlakyTest, error)
	matrixFn  func(context.Context, int64, bool) (usecase.PlatformMatrix, error)
)

func (f matrixFn) Execute(ctx context.Context, id int64, only bool) (usecase.PlatformMatrix, error) {
	return f(ctx, id, only)
}

func (f flakyFn) Execute(ctx context.Context) ([]usecase.FlakyTest, error) { return f(ctx) }

func (f listFn) Execute(ctx context.Context, q usecase.BuildsQuery) (usecase.BuildsPage, error) {
	return f(ctx, q)
}
func (f buildFn) Execute(ctx context.Context, id int64) (usecase.BuildDetails, error) {
	return f(ctx, id)
}
func (f runFn) Execute(ctx context.Context, id int64, s domain.Status) (usecase.RunDetails, error) {
	return f(ctx, id, s)
}
func (f historyFn) Execute(ctx context.Context, id int64) (usecase.TestHistory, error) {
	return f(ctx, id)
}

func (f *fakes) useCases() UseCases {
	return UseCases{
		ListBuilds: listFn(func(_ context.Context, q usecase.BuildsQuery) (usecase.BuildsPage, error) {
			f.gotQuery = q
			return f.page, f.err
		}),
		GetBuild: buildFn(func(context.Context, int64) (usecase.BuildDetails, error) { return f.build, f.err }),
		GetRun: runFn(func(_ context.Context, _ int64, s domain.Status) (usecase.RunDetails, error) {
			f.gotStatus = s
			return f.run, f.err
		}),
		GetTestHistory: historyFn(func(context.Context, int64) (usecase.TestHistory, error) { return f.history, f.err }),
		ListFlaky:      flakyFn(func(context.Context) ([]usecase.FlakyTest, error) { return f.flaky, f.err }),
		GetMatrix: matrixFn(func(_ context.Context, _ int64, only bool) (usecase.PlatformMatrix, error) {
			f.gotOnly = only
			return f.matrix, f.err
		}),
	}
}

func newMux(t *testing.T, f *fakes) *http.ServeMux {
	t.Helper()
	h, err := NewHandler(assets.Assets, f.useCases(), domain.DefaultAnalysisConfig(), time.UTC, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func get(t *testing.T, mux http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

func assertContains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Errorf("на странице нет %q", w)
		}
	}
}

var build20 = domain.Build{ID: 7, Project: "SpaceRacer", Branch: "main", Number: 20, CreatedAt: t0}

func TestBuildsPage(t *testing.T) {
	f := &fakes{page: usecase.BuildsPage{
		Items: []usecase.BuildOverview{{
			Build:     build20,
			Platforms: []string{"PC", "PS5"},
			Summary:   domain.Summary{Total: 4, Passed: 2, Failed: 1, Skipped: 1},
			Verdict:   domain.VerdictRed,
		}},
		Page: 2, PageCount: 3, Total: 45,
		Projects: []string{"Dungeon", "SpaceRacer"},
		Branches: []string{"main"},
	}}

	code, body := get(t, newMux(t, f), "/builds?project=SpaceRacer&page=2")

	if code != http.StatusOK {
		t.Fatalf("код = %d", code)
	}
	if f.gotQuery.Filter.Project != "SpaceRacer" || f.gotQuery.Page != 2 {
		t.Errorf("в сценарий передано %+v", f.gotQuery)
	}
	assertContains(t, body,
		`href="/builds/7"`, "#20", "PC, PS5", "2/4", "28.10.2026 23:42", "badge-red", "Красная",
		`<option value="SpaceRacer" selected>`, // выбранный фильтр сохраняется
		`href="/builds?project=SpaceRacer"`, `href="/builds?page=3&amp;project=SpaceRacer"`,
		"Страница 2 из 3", "Найдено: 45", "Сбросить", `aria-current="page"`)
}

func TestBuildsPageEscapesHTML(t *testing.T) {
	b := build20
	b.Project = "<script>alert(1)</script>"
	f := &fakes{page: usecase.BuildsPage{Items: []usecase.BuildOverview{{Build: b}}, Page: 1, PageCount: 1}}

	_, body := get(t, newMux(t, f), "/builds")

	if strings.Contains(body, "<script>alert(1)") {
		t.Error("пользовательские данные не экранированы")
	}
}

func TestBuildsPageEmpty(t *testing.T) {
	_, body := get(t, newMux(t, &fakes{page: usecase.BuildsPage{Page: 1}}), "/builds")
	assertContains(t, body, "Сборок пока нет")

	_, body = get(t, newMux(t, &fakes{page: usecase.BuildsPage{Page: 1}}), "/builds?branch=nope")
	assertContains(t, body, "По выбранным фильтрам сборок нет")
}

func TestBuildPage(t *testing.T) {
	f := &fakes{build: usecase.BuildDetails{
		Build:   build20,
		Summary: domain.Summary{Total: 80, Passed: 77, Failed: 3},
		Verdict: domain.VerdictRed,
		Runs: []domain.Run{
			{ID: 101, Platform: "PC", Config: "Development", StartedAt: &t0, FinishedAt: ptr(t0.Add(95 * time.Second)),
				Summary: domain.Summary{Total: 40, Passed: 40}, Verdict: domain.VerdictGreen},
			{ID: 102, Platform: "Switch", Config: "Development",
				Summary: domain.Summary{Total: 40, Passed: 37, Failed: 3}, Verdict: domain.VerdictRed},
		},
		Failed: []usecase.BuildResult{{
			ResultRow: usecase.ResultRow{TestID: 55, Test: "Save.LoadAfterSave", Status: domain.StatusFailed, DurationMs: ms(8300),
				Error: "инвентарь пуст", Classification: domain.ClassRegression},
			RunID: 102, Platform: "Switch", Config: "Development",
		}},
		Fixed: []usecase.BuildResult{{
			ResultRow: usecase.ResultRow{TestID: 56, Test: "Shop.BuyItem", Status: domain.StatusPassed, Classification: domain.ClassFixed},
			RunID:     101, Platform: "PC", Config: "Development",
		}},
	}}

	code, body := get(t, newMux(t, f), "/builds/7")

	if code != http.StatusOK {
		t.Fatalf("код = %d", code)
	}
	assertContains(t, body,
		"Сборка #20", `href="/runs/101"`, `href="/runs/102"`, `href="/tests/55"`,
		"1 мин 35 с", "8,3 с", "инвентарь пуст", "card-green", "card-red",
		"tag-regression", "Регрессия", "Исправлены в этой сборке", `href="/tests/56"`, "tag-fixed",
		`href="/builds/7/matrix"`,
		`href="/builds">Сборки</a>`) // хлебные крошки ведут назад к списку
}

func ptr[T any](v T) *T { return &v }

func TestRunPage(t *testing.T) {
	f := &fakes{run: usecase.RunDetails{
		Build:  build20,
		Run:    domain.Run{ID: 102, Platform: "Switch", Config: "Development", ReceivedAt: t0, Summary: domain.Summary{Total: 3, Passed: 1, Failed: 1, Skipped: 1}, Verdict: domain.VerdictRed},
		Status: domain.StatusFailed,
		Results: []usecase.ResultRow{
			{TestID: 55, Test: "Save.LoadAfterSave", Status: domain.StatusFailed, DurationMs: ms(850), Error: "инвентарь пуст",
				Classification: domain.ClassStillFailing},
		},
	}}

	code, body := get(t, newMux(t, f), "/runs/102?status=failed")

	if code != http.StatusOK || f.gotStatus != domain.StatusFailed {
		t.Fatalf("код = %d, статус фильтра %q", code, f.gotStatus)
	}
	assertContains(t, body,
		"Switch · Development", `href="/builds/7"`, `href="/tests/55"`, "850 мс", "status-failed", "Всё ещё падает",
		`href="/runs/102?status=failed" class="active"`, `href="/runs/102?status=passed"`)
}

func TestTestPage(t *testing.T) {
	f := &fakes{history: usecase.TestHistory{
		Test: domain.Test{ID: 55, Project: "SpaceRacer", Name: "Save.LoadAfterSave"},
		Series: []usecase.HistorySeries{{
			Branch: "main", Platform: "Switch", Config: "Development", Passed: 1, Failed: 1,
			Entries: []usecase.HistoryEntry{
				{BuildID: 6, BuildNumber: 11, Status: domain.StatusPassed},
				{BuildID: 7, BuildNumber: 12, Status: domain.StatusFailed, RunID: 102, Classification: domain.ClassRegression},
			},
		}},
		RecentFailures: []usecase.HistoryEntry{{BuildID: 7, BuildNumber: 12, RunID: 102, Platform: "Switch", Error: "инвентарь пуст"}},
	}}

	code, body := get(t, newMux(t, f), "/tests/55")

	if code != http.StatusOK {
		t.Fatalf("код = %d", code)
	}
	assertContains(t, body,
		"Save.LoadAfterSave", `class="cell cell-passed" href="/builds/6"`, `class="cell cell-failed" href="/builds/7"`,
		"Сборка #12 · Провален · Регрессия", `href="/runs/102"`, "инвентарь пуст")
}

func TestNotFoundAndErrors(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		err      error
		wantCode int
		wantText string
	}{
		{"неизвестный путь", "/nope", nil, http.StatusNotFound, "Страница не найдена"},
		{"нечисловой id сборки", "/builds/abc", nil, http.StatusNotFound, "Страница не найдена"},
		{"отрицательный id", "/runs/-1", nil, http.StatusNotFound, "Страница не найдена"},
		{"сборки нет", "/builds/999", fmt.Errorf("сборка: %w", domain.ErrNotFound), http.StatusNotFound, "Страница не найдена"},
		{"прогона нет", "/runs/999", domain.ErrNotFound, http.StatusNotFound, "Страница не найдена"},
		{"теста нет", "/tests/999", domain.ErrNotFound, http.StatusNotFound, "Страница не найдена"},
		{"матрицы нет", "/builds/999/matrix", domain.ErrNotFound, http.StatusNotFound, "Страница не найдена"},
		{"нечисловой id матрицы", "/builds/x/matrix", nil, http.StatusNotFound, "Страница не найдена"},
		{"ошибка БД", "/builds/1", errors.New("db down"), http.StatusInternalServerError, "Ошибка сервера"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, body := get(t, newMux(t, &fakes{err: tt.err}), tt.path)
			if code != tt.wantCode {
				t.Errorf("код = %d, want %d", code, tt.wantCode)
			}
			assertContains(t, body, tt.wantText, `href="/builds"`)
			if strings.Contains(body, "db down") {
				t.Error("текст внутренней ошибки попал на страницу")
			}
		})
	}
}

func TestRootRedirectAndStatic(t *testing.T) {
	mux := newMux(t, &fakes{})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/builds" {
		t.Errorf("/ → %d %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/style.css", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("style.css → %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestFormatDuration(t *testing.T) {
	tests := map[time.Duration]string{
		850 * time.Millisecond:                "850 мс",
		4200 * time.Millisecond:               "4,2 с",
		65 * time.Second:                      "1 мин 05 с",
		2*time.Hour + 3*time.Minute:           "2 ч 03 мин",
		59*time.Second + 990*time.Millisecond: "60,0 с",
	}
	for d, want := range tests {
		if got := formatDuration(d); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSummaryViewPercentages(t *testing.T) {
	v := newSummaryView(domain.Summary{Total: 1000, Passed: 998, Failed: 1, Skipped: 1})
	if v.FailedPct != 1 || v.SkippedPct != 1 || v.PassedPct != 98 {
		t.Errorf("проценты %+v: одиночное падение должно быть видно, сумма — 100", v)
	}
	if z := newSummaryView(domain.Summary{}); z.PassedPct+z.FailedPct+z.SkippedPct != 0 {
		t.Errorf("пустая сводка: %+v", z)
	}
}

func TestFlakyPage(t *testing.T) {
	f := &fakes{flaky: []usecase.FlakyTest{{
		TestID: 9, Test: "Network.MatchmakingConnects", Project: "SpaceRacer", Branch: "main",
		Platform: "PS5", Config: "Development", Score: 0.6, Flips: 6,
		Points: []usecase.StatusPoint{
			{BuildID: 20, BuildNumber: 20, Status: domain.StatusFailed},
			{BuildID: 21, BuildNumber: 21, Status: domain.StatusPassed},
		},
	}}}

	code, body := get(t, newMux(t, f), "/flaky")

	if code != http.StatusOK {
		t.Fatalf("код = %d", code)
	}
	assertContains(t, body,
		`href="/tests/9"`, "Network.MatchmakingConnects", "PS5", "0,60", "width: 60%", "за 2 прогона, упал 1 раз",
		`class="cell cell-failed" href="/builds/20"`,
		`href="/flaky" class="active"`, // активный пункт меню
		"последних 11 результатов", "не меньше 5 прогонов", "не меньше 3 переключений")
}

func TestFlakyPageEmpty(t *testing.T) {
	_, body := get(t, newMux(t, &fakes{}), "/flaky")
	assertContains(t, body, "Нестабильных тестов нет")
}

func TestPlural(t *testing.T) {
	for n, want := range map[int]string{1: "раз", 2: "раза", 4: "раза", 5: "раз", 11: "раз", 12: "раз", 21: "раз", 22: "раза", 111: "раз"} {
		if got := plural(n, "раз", "раза", "раз"); got != want {
			t.Errorf("plural(%d) = %s, want %s", n, got, want)
		}
	}
	for n, want := range map[int]string{1: "прогон", 3: "прогона", 11: "прогонов", 21: "прогон"} {
		if got := plural(n, "прогон", "прогона", "прогонов"); got != want {
			t.Errorf("plural(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestMatrixPage(t *testing.T) {
	cell := func(runID int64, s domain.Status, c domain.Classification, errText string) usecase.MatrixCell {
		return usecase.MatrixCell{Present: true, BuildResult: usecase.BuildResult{
			ResultRow: usecase.ResultRow{Status: s, Classification: c, Error: errText}, RunID: runID}}
	}
	f := &fakes{matrix: usecase.PlatformMatrix{
		Build: build20,
		Columns: []domain.Run{
			{ID: 101, Platform: "PC", Config: "Development", Verdict: domain.VerdictGreen, Summary: domain.Summary{Total: 2, Passed: 2}},
			{ID: 102, Platform: "Switch", Config: "Development", Verdict: domain.VerdictRed, Summary: domain.Summary{Total: 2, Passed: 0, Failed: 1, Skipped: 1}},
		},
		Rows: []usecase.MatrixRow{
			{TestID: 55, Test: "Save.LoadAfterSave", Differs: true, Cells: []usecase.MatrixCell{
				cell(101, domain.StatusPassed, domain.ClassStable, ""),
				cell(102, domain.StatusFailed, domain.ClassRegression, "инвентарь пуст"),
			}},
			{TestID: 56, Test: "Online.Leaderboard", Cells: []usecase.MatrixCell{
				cell(101, domain.StatusPassed, domain.ClassStable, ""), {},
			}},
		},
		TotalTests: 2, DiffTests: 1,
	}}

	code, body := get(t, newMux(t, f), "/builds/7/matrix")

	if code != http.StatusOK || f.gotOnly {
		t.Fatalf("код = %d, onlyDiff = %v", code, f.gotOnly)
	}
	assertContains(t, body,
		"Матрица платформ", `href="/runs/101">PC</a>`, `href="/runs/102">Switch</a>`, // колонки ведут на прогоны
		`<tr class="row-diff">`, "≠ платформы", `href="/tests/55"`,
		"cell cell-passed", "cell cell-failed", "tag-regression",
		"Switch · Провален · Регрессия\nинвентарь пуст", // подсказка с текстом ошибки
		"тест не запускался",
		`href="/builds/7/matrix?only=diff"`, "Только различия",
		`href="/builds/7">SpaceRacer · main · #20</a>`) // крошки ведут на сборку

	get(t, newMux(t, f), "/builds/7/matrix?only=diff")
	if !f.gotOnly {
		t.Error("?only=diff не передан в сценарий")
	}
}

func TestMatrixPageNoDifferences(t *testing.T) {
	f := &fakes{matrix: usecase.PlatformMatrix{Build: build20, OnlyDiff: true, TotalTests: 3}}
	_, body := get(t, newMux(t, f), "/builds/7/matrix?only=diff")
	assertContains(t, body, "Все тесты ведут себя одинаково", `href="/builds/7/matrix"`)
}
