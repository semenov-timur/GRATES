package usecase

import (
	"context"
	"errors"
	"slices"
	"testing"

	"grates/internal/domain"
)

// fakeBuilds — BuildReader в памяти: total сборок, ListBuilds запоминает limit/offset.
type fakeBuilds struct {
	total             int
	gotLimit, gotOffs int
	runs              []domain.Run
	notable           []BuildResult
	all               []BuildResult
	err               error
}

func (f *fakeBuilds) ListBuilds(_ context.Context, _ BuildFilter, limit, offset int) ([]BuildOverview, error) {
	f.gotLimit, f.gotOffs = limit, offset
	return []BuildOverview{
		{RunVerdicts: []domain.Verdict{domain.VerdictGreen, domain.VerdictGreen}},
		{RunVerdicts: []domain.Verdict{domain.VerdictGreen, domain.VerdictYellow}},
		{RunVerdicts: []domain.Verdict{domain.VerdictYellow, domain.VerdictRed}},
	}, nil
}
func (f *fakeBuilds) CountBuilds(context.Context, BuildFilter) (int, error) { return f.total, nil }
func (f *fakeBuilds) BuildFacets(context.Context) ([]string, []string, error) {
	return []string{"SpaceRacer"}, []string{"main"}, nil
}
func (f *fakeBuilds) GetBuild(_ context.Context, id int64) (domain.Build, error) {
	if f.err != nil {
		return domain.Build{}, f.err
	}
	return domain.Build{ID: id}, nil
}
func (f *fakeBuilds) ListRuns(context.Context, int64) ([]domain.Run, error) { return f.runs, nil }
func (f *fakeBuilds) ListNotableResults(context.Context, int64) ([]BuildResult, error) {
	return f.notable, nil
}
func (f *fakeBuilds) ListBuildResults(context.Context, int64) ([]BuildResult, error) {
	return f.all, nil
}

func TestListBuildsPagination(t *testing.T) {
	tests := []struct {
		name                string
		total, page         int
		wantPage, wantPages int
		wantOffset          int
	}{
		{name: "первая страница", total: 45, page: 1, wantPage: 1, wantPages: 3, wantOffset: 0},
		{name: "последняя неполная", total: 45, page: 3, wantPage: 3, wantPages: 3, wantOffset: 40},
		{name: "номер больше числа страниц", total: 45, page: 99, wantPage: 3, wantPages: 3, wantOffset: 40},
		{name: "номер меньше 1", total: 45, page: -2, wantPage: 1, wantPages: 3, wantOffset: 0},
		{name: "ровно одна страница", total: 20, page: 2, wantPage: 1, wantPages: 1, wantOffset: 0},
		{name: "пусто", total: 0, page: 5, wantPage: 1, wantPages: 0, wantOffset: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeBuilds{total: tt.total}
			got, err := NewListBuilds(f).Execute(context.Background(), BuildsQuery{Page: tt.page})
			if err != nil {
				t.Fatal(err)
			}
			if got.Page != tt.wantPage || got.PageCount != tt.wantPages || f.gotOffs != tt.wantOffset || f.gotLimit != BuildsPageSize {
				t.Errorf("страница %d из %d, offset %d, limit %d", got.Page, got.PageCount, f.gotOffs, f.gotLimit)
			}
		})
	}
}

func TestListBuildsVerdicts(t *testing.T) {
	got, _ := NewListBuilds(&fakeBuilds{total: 2}).Execute(context.Background(), BuildsQuery{Page: 1})
	var v []domain.Verdict
	for _, it := range got.Items {
		v = append(v, it.Verdict)
	}
	// Вердикт сборки — худший из вердиктов её прогонов.
	if !slices.Equal(v, []domain.Verdict{domain.VerdictGreen, domain.VerdictYellow, domain.VerdictRed}) {
		t.Errorf("вердикты: %v", v)
	}
}

func TestGetBuildSummaryAndNotFound(t *testing.T) {
	res := func(name string, s domain.Status, c domain.Classification) BuildResult {
		return BuildResult{ResultRow: ResultRow{Test: name, Status: s, Classification: c}}
	}
	f := &fakeBuilds{
		runs: []domain.Run{
			{Platform: "PC", Summary: domain.Summary{Total: 3, Passed: 3}, Verdict: domain.VerdictGreen},
			{Platform: "PS5", Summary: domain.Summary{Total: 3, Passed: 1, Failed: 1, Skipped: 1}, Verdict: domain.VerdictYellow},
		},
		// Хранилище отдаёт по имени; сценарий должен поднять регрессии наверх.
		notable: []BuildResult{
			res("A.Flaky", domain.StatusFailed, domain.ClassFlaky),
			res("B.Fixed", domain.StatusPassed, domain.ClassFixed),
			res("C.Still", domain.StatusFailed, domain.ClassStillFailing),
			res("D.Regr", domain.StatusFailed, domain.ClassRegression),
		},
	}
	got, err := NewGetBuild(f).Execute(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if want := (domain.Summary{Total: 6, Passed: 4, Failed: 1, Skipped: 1}); got.Summary != want || got.Verdict != domain.VerdictYellow {
		t.Errorf("сводка %+v, вердикт %s", got.Summary, got.Verdict)
	}
	var failed []string
	for _, r := range got.Failed {
		failed = append(failed, r.Test)
	}
	if !slices.Equal(failed, []string{"D.Regr", "C.Still", "A.Flaky"}) || len(got.Fixed) != 1 || got.Fixed[0].Test != "B.Fixed" {
		t.Errorf("упавшие %v, исправленные %+v", failed, got.Fixed)
	}

	_, err = NewGetBuild(&fakeBuilds{err: domain.ErrNotFound}).Execute(context.Background(), 8)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ожидалась ErrNotFound, получено %v", err)
	}
}

type fakeRuns struct{ gotStatus domain.Status }

func (f *fakeRuns) GetRun(context.Context, int64) (domain.Run, domain.Build, error) {
	return domain.Run{}, domain.Build{}, nil
}
func (f *fakeRuns) ListRunResults(_ context.Context, _ int64, s domain.Status) ([]ResultRow, error) {
	f.gotStatus = s
	return nil, nil
}

func TestGetRunStatusFilter(t *testing.T) {
	for in, want := range map[domain.Status]domain.Status{
		"failed": domain.StatusFailed, "": "", "garbage": "",
	} {
		f := &fakeRuns{}
		got, err := NewGetRun(f).Execute(context.Background(), 1, in)
		if err != nil {
			t.Fatal(err)
		}
		if f.gotStatus != want || got.Status != want {
			t.Errorf("фильтр %q → %q, want %q", in, f.gotStatus, want)
		}
	}
}

type fakeTests struct{ entries []HistoryEntry }

func (f fakeTests) GetTest(_ context.Context, id int64) (domain.Test, error) {
	return domain.Test{ID: id, Name: "Save.LoadAfterSave"}, nil
}
func (f fakeTests) TestHistory(context.Context, int64, int) ([]HistoryEntry, error) {
	return f.entries, nil
}

func TestGetTestHistoryGroups(t *testing.T) {
	e := func(build int, platform string, s domain.Status) HistoryEntry {
		return HistoryEntry{BuildNumber: build, Branch: "main", Platform: platform, Config: "Development", Status: s}
	}
	f := fakeTests{entries: []HistoryEntry{
		e(1, "Switch", domain.StatusPassed), e(2, "Switch", domain.StatusFailed), e(3, "Switch", domain.StatusFailed),
		e(1, "PC", domain.StatusPassed), e(2, "PC", domain.StatusSkipped), e(3, "PC", domain.StatusPassed),
	}}

	got, err := NewGetTestHistory(f).Execute(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Series) != 2 || got.Series[0].Platform != "PC" || got.Series[1].Platform != "Switch" {
		t.Fatalf("серии: %+v", got.Series)
	}
	pc, sw := got.Series[0], got.Series[1]
	if pc.Passed != 2 || pc.Failed != 0 || len(pc.Entries) != 3 || sw.Passed != 1 || sw.Failed != 2 {
		t.Errorf("подсчёт: PC %d/%d, Switch %d/%d", pc.Passed, pc.Failed, sw.Passed, sw.Failed)
	}
	if sw.Entries[0].BuildNumber != 1 || sw.Entries[2].BuildNumber != 3 {
		t.Error("порядок внутри серии нарушен")
	}
	if len(got.RecentFailures) != 2 || got.RecentFailures[0].BuildNumber != 3 {
		t.Errorf("последние падения: %+v", got.RecentFailures)
	}
}

type fakeFlaky struct {
	points  []StatusPoint
	gotPerK int
}

func (f *fakeFlaky) RecentStatuses(_ context.Context, perKey int) ([]StatusPoint, error) {
	f.gotPerK = perKey
	return f.points, nil
}

func TestListFlaky(t *testing.T) {
	var points []StatusPoint
	add := func(id int64, name, platform, statuses string) {
		for i, ch := range statuses {
			st := domain.StatusPassed
			if ch == 'F' {
				st = domain.StatusFailed
			}
			points = append(points, StatusPoint{TestID: id, Test: name, Branch: "main", Platform: platform,
				Config: "Development", BuildNumber: i + 1, Status: st})
		}
	}
	add(1, "Network.Matchmaking", "PC", "PFPPFPFPPFP")  // 8 переключений из 10
	add(1, "Network.Matchmaking", "PS5", "PPPPPPPPFPF") // 3 из 10
	add(2, "Boot.MainMenu", "PC", "PPPPPPFPPPP")        // 2 — стабилен
	add(3, "Level2.Boss", "PC", "PPPPFFFFFFP")          // 2 — стабилен
	add(4, "New.Test", "PC", "PFPF")                    // мало прогонов

	f := &fakeFlaky{points: points}
	got, err := NewListFlaky(f, domain.DefaultAnalysisConfig()).Execute(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if f.gotPerK != 11 {
		t.Errorf("запрошено %d точек на ключ, want 11 (окно + текущий)", f.gotPerK)
	}
	if len(got) != 2 {
		t.Fatalf("нестабильных %d: %+v", len(got), got)
	}
	if got[0].Platform != "PC" || got[0].Flips != 8 || got[0].Score != 0.8 || len(got[0].Points) != 11 {
		t.Errorf("первый: %+v", got[0])
	}
	if got[1].Platform != "PS5" || got[1].Flips != 3 {
		t.Errorf("второй: %+v", got[1])
	}
}

func TestGetPlatformMatrix(t *testing.T) {
	r := func(testID int64, name string, runID int64, s domain.Status) BuildResult {
		return BuildResult{ResultRow: ResultRow{TestID: testID, Test: name, Status: s}, RunID: runID}
	}
	f := &fakeBuilds{
		runs: []domain.Run{{ID: 10, Platform: "PC"}, {ID: 11, Platform: "PS5"}, {ID: 12, Platform: "Switch"}},
		// Хранилище отдаёт по имени теста; у Shop.Online нет результата на Switch.
		all: []BuildResult{
			r(1, "Boot.Menu", 10, "passed"), r(1, "Boot.Menu", 11, "passed"), r(1, "Boot.Menu", 12, "passed"),
			r(2, "Level2.Boss", 10, "failed"), r(2, "Level2.Boss", 11, "failed"), r(2, "Level2.Boss", 12, "failed"),
			r(3, "Online.Board", 10, "passed"), r(3, "Online.Board", 11, "passed"), r(3, "Online.Board", 12, "skipped"),
			r(4, "Save.Load", 10, "passed"), r(4, "Save.Load", 11, "passed"), r(4, "Save.Load", 12, "failed"),
			r(5, "Shop.Online", 11, "passed"), r(5, "Shop.Online", 10, "failed"),
		},
	}

	m, err := NewGetPlatformMatrix(f).Execute(context.Background(), 1, false)
	if err != nil {
		t.Fatal(err)
	}

	var order []string
	for _, row := range m.Rows {
		order = append(order, row.Test)
	}
	// Различающиеся (по имени) → падающие везде → остальные.
	want := []string{"Save.Load", "Shop.Online", "Level2.Boss", "Boot.Menu", "Online.Board"}
	if !slices.Equal(order, want) {
		t.Errorf("порядок %v, want %v", order, want)
	}
	if m.TotalTests != 5 || m.DiffTests != 2 {
		t.Errorf("всего %d, различаются %d", m.TotalTests, m.DiffTests)
	}

	shop := m.Rows[1]
	// Ячейки выровнены по колонкам независимо от порядка во входных данных.
	if !shop.Cells[0].Present || shop.Cells[0].Status != "failed" || shop.Cells[1].Status != "passed" || shop.Cells[2].Present {
		t.Errorf("ячейки Shop.Online: %+v", shop.Cells)
	}
	if save := m.Rows[0]; !save.Differs || save.Failed != 1 || save.Cells[2].RunID != 12 {
		t.Errorf("Save.Load: %+v", save)
	}

	only, _ := NewGetPlatformMatrix(f).Execute(context.Background(), 1, true)
	if len(only.Rows) != 2 || only.TotalTests != 5 || !only.OnlyDiff {
		t.Errorf("только различия: %d строк, всего %d", len(only.Rows), only.TotalTests)
	}
}
