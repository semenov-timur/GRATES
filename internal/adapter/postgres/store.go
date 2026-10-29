// Package postgres реализует порты сценариев на PostgreSQL.
// Это единственное место в проекте, где пишется SQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"grates/internal/domain"
	"grates/internal/usecase"
)

const (
	// Отчёт может содержать тысячи результатов, поэтому на запись больше времени.
	writeTimeout = 15 * time.Second
	readTimeout  = 5 * time.Second
)

// Store — репозиторий отчётов и сборок.
type Store struct {
	pool *pgxpool.Pool
}

// Проверка на этапе компиляции, что Store реализует порты.
var (
	_ usecase.ReportStore = (*Store)(nil)
	_ usecase.BuildReader = (*Store)(nil)
)

// NewStore создаёт репозиторий поверх пула соединений.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// SaveRun реализует usecase.ReportStore.
func (s *Store) SaveRun(ctx context.Context, rep domain.Report, a domain.RunAnalysis) (domain.SavedRun, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.SavedRun{}, fmt.Errorf("начало транзакции: %w", err)
	}
	// После успешного Commit откат ничего не делает, а при любой ошибке
	// отменяет всё сделанное: в БД не остаётся «половины» отчёта.
	defer func() { _ = tx.Rollback(ctx) }()

	buildID, err := upsertBuild(ctx, tx, rep)
	if err != nil {
		return domain.SavedRun{}, err
	}

	runID, err := insertRun(ctx, tx, buildID, rep, a)
	if err != nil {
		return domain.SavedRun{}, err
	}

	testIDs, err := upsertTests(ctx, tx, rep)
	if err != nil {
		return domain.SavedRun{}, err
	}

	if err := insertResults(ctx, tx, runID, rep.Results, testIDs); err != nil {
		return domain.SavedRun{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.SavedRun{}, fmt.Errorf("фиксация транзакции: %w", err)
	}
	return domain.SavedRun{RunID: runID, BuildID: buildID}, nil
}

// upsertBuild возвращает id сборки, создавая её при первом отчёте.
// INSERT ... ON CONFLICT DO NOTHING не возвращает строку, если сборка
// уже есть, — тогда её id читается отдельным запросом. Отдельный запрос
// (а не CTE) нужен, чтобы увидеть сборку, которую параллельный отчёт
// по другой платформе только что вставил и зафиксировал.
func upsertBuild(ctx context.Context, tx pgx.Tx, rep domain.Report) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO builds (project, branch, number) VALUES ($1, $2, $3)
		ON CONFLICT (project, branch, number) DO NOTHING
		RETURNING id`,
		rep.Project, rep.Branch, rep.BuildNumber).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `
			SELECT id FROM builds WHERE project = $1 AND branch = $2 AND number = $3`,
			rep.Project, rep.Branch, rep.BuildNumber).Scan(&id)
	}
	if err != nil {
		return 0, fmt.Errorf("сборка: %w", err)
	}
	return id, nil
}

// insertRun сохраняет прогон или возвращает RunExistsError, если такой
// прогон уже есть (CI повторно отправил тот же отчёт).
func insertRun(ctx context.Context, tx pgx.Tx, buildID int64, rep domain.Report, a domain.RunAnalysis) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO runs (build_id, platform, config, started_at, finished_at,
		                  total, passed, failed, skipped, verdict)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (build_id, platform, config) DO NOTHING
		RETURNING id`,
		buildID, rep.Platform, rep.Config, rep.StartedAt, rep.FinishedAt,
		a.Summary.Total, a.Summary.Passed, a.Summary.Failed, a.Summary.Skipped, string(a.Verdict),
	).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("прогон: %w", err)
	}

	err = tx.QueryRow(ctx, `
		SELECT id FROM runs WHERE build_id = $1 AND platform = $2 AND config = $3`,
		buildID, rep.Platform, rep.Config).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("существующий прогон: %w", err)
	}
	return 0, &domain.RunExistsError{RunID: id}
}

// upsertTests создаёт недостающие тесты проекта и возвращает id всех
// тестов отчёта по имени. Имена сортируются, чтобы параллельные
// транзакции блокировали строки в одном порядке и не ловили взаимную
// блокировку (deadlock).
func upsertTests(ctx context.Context, tx pgx.Tx, rep domain.Report) (map[string]int64, error) {
	names := make([]string, 0, len(rep.Results))
	for _, r := range rep.Results {
		names = append(names, r.Test)
	}
	slices.Sort(names)
	names = slices.Compact(names)

	_, err := tx.Exec(ctx, `
		INSERT INTO tests (project, name)
		SELECT $1, name FROM unnest($2::text[]) AS name ORDER BY name
		ON CONFLICT (project, name) DO NOTHING`,
		rep.Project, names)
	if err != nil {
		return nil, fmt.Errorf("создание тестов: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT name, id FROM tests WHERE project = $1 AND name = ANY($2)`,
		rep.Project, names)
	if err != nil {
		return nil, fmt.Errorf("чтение тестов: %w", err)
	}
	ids := make(map[string]int64, len(names))
	var (
		name string
		id   int64
	)
	_, err = pgx.ForEachRow(rows, []any{&name, &id}, func() error {
		ids[name] = id
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("чтение тестов: %w", err)
	}
	return ids, nil
}

// insertResults вставляет результаты через COPY: на тысячах строк это
// в разы быстрее, чем отдельный INSERT на каждую.
func insertResults(ctx context.Context, tx pgx.Tx, runID int64, results []domain.TestResult, testIDs map[string]int64) error {
	_, err := tx.CopyFrom(ctx,
		pgx.Identifier{"test_results"},
		[]string{"run_id", "test_id", "status", "duration_ms", "error_message"},
		pgx.CopyFromSlice(len(results), func(i int) ([]any, error) {
			r := results[i]
			return []any{runID, testIDs[r.Test], string(r.Status), r.DurationMs, nullIfEmpty(r.Error)}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("результаты тестов: %w", err)
	}
	return nil
}

// nullIfEmpty превращает пустую строку в NULL: «ошибки нет» и
// «пустой текст ошибки» в БД не должны различаться.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ListBuilds реализует usecase.BuildReader.
func (s *Store) ListBuilds(ctx context.Context, limit int) ([]usecase.BuildOverview, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.project, b.branch, b.number, b.created_at,
		       array_agg(DISTINCT r.platform ORDER BY r.platform),
		       sum(r.total), sum(r.passed), sum(r.failed), sum(r.skipped)
		FROM builds b
		JOIN runs r ON r.build_id = b.id
		GROUP BY b.id
		ORDER BY b.number DESC, b.project, b.branch
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("запрос сборок: %w", err)
	}

	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.BuildOverview, error) {
		var o usecase.BuildOverview
		err := row.Scan(&o.Build.ID, &o.Build.Project, &o.Build.Branch, &o.Build.Number, &o.Build.CreatedAt,
			&o.Platforms,
			&o.Summary.Total, &o.Summary.Passed, &o.Summary.Failed, &o.Summary.Skipped)
		return o, err
	})
	if err != nil {
		return nil, fmt.Errorf("чтение сборок: %w", err)
	}
	return items, nil
}
