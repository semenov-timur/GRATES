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
	sum := domain.Summarize(rep.Results)
	return s.SaveRun(context.Background(), rep, domain.RunAnalysis{Summary: sum, Verdict: domain.SimpleVerdict(sum)})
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

	builds, err := s.ListBuilds(ctx, 10)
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
