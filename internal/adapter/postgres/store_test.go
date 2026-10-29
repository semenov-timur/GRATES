package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"grates/internal/domain"
	"grates/internal/infra/db"
	"grates/internal/usecase"
	"grates/migrations"
)

// newTestStore подключается к TEST_DATABASE_URL и создаёт отдельную схему
// со свежими миграциями, которая удаляется после теста. Так тесты
// не трогают рабочие данные и не мешают друг другу.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL не задана — интеграционный тест пропущен")
	}
	ctx := context.Background()

	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	if err := db.Migrate(ctx, pool, migrations.FS, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	return NewStore(pool)
}

func intPtr(v int) *int { return &v }

func report(build int, platform string, results ...domain.TestResult) domain.Report {
	return domain.Report{
		Project: "SpaceRacer", Branch: "main", BuildNumber: build,
		Platform: platform, Config: "Development", Results: results,
	}
}

func save(t *testing.T, s *Store, rep domain.Report) (domain.SavedRun, error) {
	t.Helper()
	return s.SaveRun(context.Background(), rep, domain.Analyze(rep, nil, domain.DefaultAnalysisConfig()))
}

func TestStoreSaveAndList(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	pc, err := save(t, s, report(1, "PC",
		domain.TestResult{Test: "Boot.MainMenuOpens", Status: domain.StatusPassed, DurationMs: intPtr(4200)},
		domain.TestResult{Test: "Level1.PlayerCanFinish", Status: domain.StatusFailed, Error: "Timeout"},
	))
	if err != nil {
		t.Fatalf("SaveRun PC: %v", err)
	}
	ps5, err := save(t, s, report(1, "PS5",
		domain.TestResult{Test: "Boot.MainMenuOpens", Status: domain.StatusPassed},
		domain.TestResult{Test: "Shop.BuyItem", Status: domain.StatusSkipped},
	))
	if err != nil {
		t.Fatalf("SaveRun PS5: %v", err)
	}
	if pc.BuildID != ps5.BuildID {
		t.Errorf("прогоны одной сборки попали в разные сборки: %d и %d", pc.BuildID, ps5.BuildID)
	}
	if _, err := save(t, s, report(2, "PC",
		domain.TestResult{Test: "Boot.MainMenuOpens", Status: domain.StatusPassed})); err != nil {
		t.Fatalf("SaveRun #2: %v", err)
	}

	var testsCount int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM tests").Scan(&testsCount); err != nil {
		t.Fatal(err)
	}
	if testsCount != 3 {
		t.Errorf("тестов в справочнике = %d, want 3 (повторяющиеся имена не дублируются)", testsCount)
	}

	builds, err := s.ListBuilds(ctx, usecase.BuildFilter{}, 10, 0)
	if err != nil {
		t.Fatalf("ListBuilds: %v", err)
	}
	if len(builds) != 2 || builds[0].Build.Number != 2 || builds[1].Build.Number != 1 {
		t.Fatalf("ожидались сборки #2, #1, получено %+v", builds)
	}
	b1 := builds[1]
	if !slices.Equal(b1.Platforms, []string{"PC", "PS5"}) {
		t.Errorf("платформы = %v", b1.Platforms)
	}
	if want := (domain.Summary{Total: 4, Passed: 2, Failed: 1, Skipped: 1}); b1.Summary != want {
		t.Errorf("сводка = %+v, want %+v", b1.Summary, want)
	}
}

func TestStoreSaveRunExists(t *testing.T) {
	s := newTestStore(t)
	rep := report(5, "Switch", domain.TestResult{Test: "Boot.MainMenuOpens", Status: domain.StatusPassed})

	first, err := save(t, s, rep)
	if err != nil {
		t.Fatalf("первое сохранение: %v", err)
	}
	_, err = save(t, s, rep)

	var re *domain.RunExistsError
	if !errors.As(err, &re) {
		t.Fatalf("ожидалась RunExistsError, получено %v", err)
	}
	if re.RunID != first.RunID {
		t.Errorf("RunID = %d, want %d", re.RunID, first.RunID)
	}
}

func TestStoreSaveRunIsAtomic(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Недопустимый статус нарушит CHECK в test_results уже после вставки
	// сборки и прогона — транзакция должна откатить и их.
	_, err := save(t, s, report(9, "PC", domain.TestResult{Test: "X", Status: "broken"}))
	if err == nil {
		t.Fatal("ожидалась ошибка CHECK-ограничения")
	}

	var builds int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM builds").Scan(&builds); err != nil {
		t.Fatal(err)
	}
	if builds != 0 {
		t.Errorf("после отката осталось сборок: %d", builds)
	}
}

func TestStoreReads(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Сборки 1–3 проекта SpaceRacer на двух платформах и одна сборка другого проекта.
	for build := 1; build <= 3; build++ {
		for _, p := range []string{"PC", "Switch"} {
			status := domain.StatusPassed
			if p == "Switch" && build >= 2 {
				status = domain.StatusFailed
			}
			_, err := save(t, s, report(build, p,
				domain.TestResult{Test: "Save.LoadAfterSave", Status: status, DurationMs: intPtr(8000), Error: errIf(status)},
				domain.TestResult{Test: "Boot.MainMenuOpens", Status: domain.StatusPassed},
			))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	other := report(7, "PC", domain.TestResult{Test: "Boot.MainMenuOpens", Status: domain.StatusPassed})
	other.Project, other.Branch = "Dungeon", "release-1.0"
	if _, err := save(t, s, other); err != nil {
		t.Fatal(err)
	}

	t.Run("фильтр, пагинация и значения фильтров", func(t *testing.T) {
		f := usecase.BuildFilter{Project: "SpaceRacer"}
		n, err := s.CountBuilds(ctx, f)
		if err != nil || n != 3 {
			t.Fatalf("CountBuilds = %d, %v", n, err)
		}
		page2, err := s.ListBuilds(ctx, f, 2, 2)
		if err != nil || len(page2) != 1 || page2[0].Build.Number != 1 {
			t.Fatalf("вторая страница: %+v, %v", page2, err)
		}
		all, _ := s.CountBuilds(ctx, usecase.BuildFilter{})
		byBranch, _ := s.CountBuilds(ctx, usecase.BuildFilter{Branch: "release-1.0"})
		if all != 4 || byBranch != 1 {
			t.Errorf("всего %d, по ветке %d", all, byBranch)
		}
		projects, branches, err := s.BuildFacets(ctx)
		if err != nil || !slices.Equal(projects, []string{"Dungeon", "SpaceRacer"}) || !slices.Equal(branches, []string{"main", "release-1.0"}) {
			t.Errorf("фильтры: %v %v %v", projects, branches, err)
		}
	})

	builds, _ := s.ListBuilds(ctx, usecase.BuildFilter{Project: "SpaceRacer"}, 10, 0)
	b3 := builds[0].Build

	t.Run("сборка, прогоны и упавшие тесты", func(t *testing.T) {
		b, err := s.GetBuild(ctx, b3.ID)
		if err != nil || b.Number != 3 {
			t.Fatalf("GetBuild: %+v %v", b, err)
		}
		runs, err := s.ListRuns(ctx, b3.ID)
		if err != nil || len(runs) != 2 || runs[0].Platform != "PC" || runs[1].Verdict != domain.VerdictRed {
			t.Fatalf("ListRuns: %+v %v", runs, err)
		}
		failed, err := s.ListNotableResults(ctx, b3.ID)
		if err != nil || len(failed) != 1 || failed[0].Platform != "Switch" || failed[0].Error != "пусто" {
			t.Fatalf("ListNotableResults: %+v %v", failed, err)
		}
		// Без истории (save передаёт nil) упавший тест — регрессия.
		if failed[0].Classification != domain.ClassRegression {
			t.Errorf("классификация %q", failed[0].Classification)
		}
		if !slices.Equal(builds[0].RunVerdicts, []domain.Verdict{domain.VerdictGreen, domain.VerdictRed}) &&
			!slices.Equal(builds[0].RunVerdicts, []domain.Verdict{domain.VerdictRed, domain.VerdictGreen}) {
			t.Errorf("вердикты прогонов сборки: %v", builds[0].RunVerdicts)
		}

		run, build, err := s.GetRun(ctx, failed[0].RunID)
		if err != nil || run.Platform != "Switch" || build.ID != b3.ID {
			t.Fatalf("GetRun: %+v %+v %v", run, build, err)
		}
		all, _ := s.ListRunResults(ctx, run.ID, "")
		onlyFailed, _ := s.ListRunResults(ctx, run.ID, domain.StatusFailed)
		if len(all) != 2 || all[0].Status != domain.StatusFailed || len(onlyFailed) != 1 ||
			all[1].Classification != domain.ClassStable {
			t.Errorf("результаты: все %+v, упавшие %+v", all, onlyFailed)
		}
	})

	t.Run("все результаты сборки для матрицы", func(t *testing.T) {
		all, err := s.ListBuildResults(ctx, b3.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range all {
			got = append(got, r.Test+"/"+r.Platform+":"+string(r.Status))
		}
		want := []string{
			"Boot.MainMenuOpens/PC:passed", "Boot.MainMenuOpens/Switch:passed",
			"Save.LoadAfterSave/PC:passed", "Save.LoadAfterSave/Switch:failed",
		}
		if !slices.Equal(got, want) {
			t.Errorf("результаты %v, want %v", got, want)
		}
	})

	t.Run("история теста", func(t *testing.T) {
		failed, _ := s.ListNotableResults(ctx, b3.ID)
		testID := failed[0].TestID
		test, err := s.GetTest(ctx, testID)
		if err != nil || test.Name != "Save.LoadAfterSave" {
			t.Fatalf("GetTest: %+v %v", test, err)
		}
		h, err := s.TestHistory(ctx, testID, 2)
		if err != nil {
			t.Fatal(err)
		}
		// По 2 последних сборки (2 и 3) на каждой из двух платформ, от старых к новым.
		var got []string
		for _, e := range h {
			got = append(got, fmt.Sprintf("%s#%d:%s", e.Platform, e.BuildNumber, e.Status))
		}
		want := []string{"PC#2:passed", "PC#3:passed", "Switch#2:failed", "Switch#3:failed"}
		if !slices.Equal(got, want) {
			t.Errorf("история %v, want %v", got, want)
		}
	})

	t.Run("не найдено", func(t *testing.T) {
		if _, err := s.GetBuild(ctx, 999999); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("GetBuild: %v", err)
		}
		if _, _, err := s.GetRun(ctx, 999999); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("GetRun: %v", err)
		}
		if _, err := s.GetTest(ctx, 999999); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("GetTest: %v", err)
		}
	})
}

func errIf(s domain.Status) string {
	if s == domain.StatusFailed {
		return "пусто"
	}
	return ""
}

func TestStoreHistoryForAnalysis(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Test.A по сборкам 1–6 на PC: P F P S F P; на Switch всегда F.
	pattern := []domain.Status{"passed", "failed", "passed", "skipped", "failed", "passed"}
	for i, st := range pattern {
		build := i + 1
		for _, p := range []string{"PC", "Switch"} {
			status := st
			if p == "Switch" {
				status = domain.StatusFailed
			}
			if _, err := save(t, s, report(build, p,
				domain.TestResult{Test: "Test.A", Status: status},
				domain.TestResult{Test: "Test.B", Status: domain.StatusPassed},
			)); err != nil {
				t.Fatal(err)
			}
		}
	}
	key := domain.RunKey{Project: "SpaceRacer", Branch: "main", Platform: "PC", Config: "Development"}

	t.Run("только сборки с меньшим номером, без skipped, от старых к новым", func(t *testing.T) {
		h, err := s.PreviousStatuses(ctx, key, 6, 10, []string{"Test.A", "Test.B", "Test.New"})
		if err != nil {
			t.Fatal(err)
		}
		want := []domain.Status{"passed", "failed", "passed", "failed"} // сборки 1, 2, 3, 5
		if !slices.Equal(h["Test.A"], want) {
			t.Errorf("Test.A: %v, want %v", h["Test.A"], want)
		}
		if len(h["Test.B"]) != 5 {
			t.Errorf("Test.B: %v", h["Test.B"])
		}
		if _, ok := h["Test.New"]; ok {
			t.Error("у теста без истории не должно быть записи")
		}
	})

	t.Run("окно ограничивает глубину", func(t *testing.T) {
		h, _ := s.PreviousStatuses(ctx, key, 100, 2, []string{"Test.A"})
		if want := []domain.Status{"failed", "passed"}; !slices.Equal(h["Test.A"], want) {
			t.Errorf("окно 2: %v, want %v (сборки 5 и 6)", h["Test.A"], want)
		}
	})

	t.Run("другая платформа — другая история", func(t *testing.T) {
		sw := key
		sw.Platform = "Switch"
		h, _ := s.PreviousStatuses(ctx, sw, 4, 10, []string{"Test.A"})
		if want := []domain.Status{"failed", "failed", "failed"}; !slices.Equal(h["Test.A"], want) {
			t.Errorf("Switch: %v, want %v", h["Test.A"], want)
		}
	})

	t.Run("недавние статусы для поиска flaky", func(t *testing.T) {
		points, err := s.RecentStatuses(ctx, 3)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range points {
			if p.Test == "Test.A" && p.Platform == "PC" {
				got = append(got, fmt.Sprintf("#%d:%s", p.BuildNumber, p.Status))
			}
		}
		if want := []string{"#3:passed", "#5:failed", "#6:passed"}; !slices.Equal(got, want) {
			t.Errorf("Test.A/PC: %v, want %v", got, want)
		}
		if len(points) != 4*3 { // 2 теста × 2 платформы × 3 последних
			t.Errorf("точек %d, want 12", len(points))
		}
	})
}
