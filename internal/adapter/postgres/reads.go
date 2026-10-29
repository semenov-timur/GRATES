package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"grates/internal/domain"
	"grates/internal/usecase"
)

// notFound переводит «строк нет» в доменную ошибку: сценарии и
// адаптеры не должны знать про pgx.ErrNoRows.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

// Пустая строка в фильтре означает «без ограничения».
const buildFilterSQL = `($1 = '' OR b.project = $1) AND ($2 = '' OR b.branch = $2)`

// ListBuilds реализует usecase.BuildReader.
func (s *Store) ListBuilds(ctx context.Context, f usecase.BuildFilter, limit, offset int) ([]usecase.BuildOverview, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.project, b.branch, b.number, b.created_at,
		       array_agg(DISTINCT r.platform ORDER BY r.platform),
		       sum(r.total), sum(r.passed), sum(r.failed), sum(r.skipped),
		       array_agg(r.verdict)
		FROM builds b
		JOIN runs r ON r.build_id = b.id
		WHERE `+buildFilterSQL+`
		GROUP BY b.id
		ORDER BY b.number DESC, b.project, b.branch, b.id
		LIMIT $3 OFFSET $4`,
		f.Project, f.Branch, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("запрос сборок: %w", err)
	}

	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.BuildOverview, error) {
		var o usecase.BuildOverview
		err := row.Scan(&o.Build.ID, &o.Build.Project, &o.Build.Branch, &o.Build.Number, &o.Build.CreatedAt,
			&o.Platforms,
			&o.Summary.Total, &o.Summary.Passed, &o.Summary.Failed, &o.Summary.Skipped,
			&o.RunVerdicts)
		return o, err
	})
	if err != nil {
		return nil, fmt.Errorf("чтение сборок: %w", err)
	}
	return items, nil
}

// CountBuilds реализует usecase.BuildReader.
func (s *Store) CountBuilds(ctx context.Context, f usecase.BuildFilter) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM builds b WHERE `+buildFilterSQL, f.Project, f.Branch).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("подсчёт сборок: %w", err)
	}
	return n, nil
}

// BuildFacets реализует usecase.BuildReader.
func (s *Store) BuildFacets(ctx context.Context) (projects, branches []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	err = s.pool.QueryRow(ctx, `
		SELECT ARRAY(SELECT DISTINCT project FROM builds ORDER BY 1),
		       ARRAY(SELECT DISTINCT branch FROM builds ORDER BY 1)`).Scan(&projects, &branches)
	if err != nil {
		return nil, nil, fmt.Errorf("значения фильтров: %w", err)
	}
	return projects, branches, nil
}

// GetBuild реализует usecase.BuildReader.
func (s *Store) GetBuild(ctx context.Context, id int64) (domain.Build, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var b domain.Build
	err := s.pool.QueryRow(ctx, `
		SELECT id, project, branch, number, created_at FROM builds WHERE id = $1`, id).
		Scan(&b.ID, &b.Project, &b.Branch, &b.Number, &b.CreatedAt)
	if err != nil {
		return domain.Build{}, notFound(err)
	}
	return b, nil
}

const runColumns = `r.id, r.build_id, r.platform, r.config, r.started_at, r.finished_at, r.received_at,
	r.total, r.passed, r.failed, r.skipped, r.verdict`

func runScanTargets(r *domain.Run) []any {
	return []any{&r.ID, &r.BuildID, &r.Platform, &r.Config, &r.StartedAt, &r.FinishedAt, &r.ReceivedAt,
		&r.Summary.Total, &r.Summary.Passed, &r.Summary.Failed, &r.Summary.Skipped, &r.Verdict}
}

// ListRuns реализует usecase.BuildReader.
func (s *Store) ListRuns(ctx context.Context, buildID int64) ([]domain.Run, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT `+runColumns+` FROM runs r WHERE r.build_id = $1 ORDER BY r.platform, r.config`, buildID)
	if err != nil {
		return nil, fmt.Errorf("запрос прогонов: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Run, error) {
		var r domain.Run
		return r, row.Scan(runScanTargets(&r)...)
	})
	if err != nil {
		return nil, fmt.Errorf("чтение прогонов: %w", err)
	}
	return runs, nil
}

// ListNotableResults реализует usecase.BuildReader.
func (s *Store) ListNotableResults(ctx context.Context, buildID int64) ([]usecase.BuildResult, error) {
	return s.buildResults(ctx, buildID, true)
}

// ListBuildResults реализует usecase.BuildReader.
func (s *Store) ListBuildResults(ctx context.Context, buildID int64) ([]usecase.BuildResult, error) {
	return s.buildResults(ctx, buildID, false)
}

// buildResults — результаты прогонов сборки; notableOnly оставляет только
// упавшие и исправленные. Один запрос с параметром вместо двух копий SQL.
func (s *Store) buildResults(ctx context.Context, buildID int64, notableOnly bool) ([]usecase.BuildResult, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.name, tr.status, tr.duration_ms, coalesce(tr.error_message, ''),
		       coalesce(tr.classification, ''), r.id, r.platform, r.config
		FROM test_results tr
		JOIN runs r ON r.id = tr.run_id
		JOIN tests t ON t.id = tr.test_id
		WHERE r.build_id = $1
		  AND (NOT $2 OR tr.status = 'failed' OR tr.classification = 'fixed')
		ORDER BY t.name, r.platform, r.config`, buildID, notableOnly)
	if err != nil {
		return nil, fmt.Errorf("запрос результатов сборки: %w", err)
	}
	res, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.BuildResult, error) {
		var f usecase.BuildResult
		err := row.Scan(&f.TestID, &f.Test, &f.Status, &f.DurationMs, &f.Error, &f.Classification,
			&f.RunID, &f.Platform, &f.Config)
		return f, err
	})
	if err != nil {
		return nil, fmt.Errorf("чтение результатов сборки: %w", err)
	}
	return res, nil
}

// GetRun реализует usecase.RunReader.
func (s *Store) GetRun(ctx context.Context, id int64) (domain.Run, domain.Build, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var (
		r domain.Run
		b domain.Build
	)
	targets := append(runScanTargets(&r), &b.ID, &b.Project, &b.Branch, &b.Number, &b.CreatedAt)
	err := s.pool.QueryRow(ctx, `
		SELECT `+runColumns+`, b.id, b.project, b.branch, b.number, b.created_at
		FROM runs r JOIN builds b ON b.id = r.build_id
		WHERE r.id = $1`, id).Scan(targets...)
	if err != nil {
		return domain.Run{}, domain.Build{}, notFound(err)
	}
	return r, b, nil
}

// ListRunResults реализует usecase.RunReader.
func (s *Store) ListRunResults(ctx context.Context, runID int64, status domain.Status) ([]usecase.ResultRow, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.name, tr.status, tr.duration_ms, coalesce(tr.error_message, ''),
		       coalesce(tr.classification, '')
		FROM test_results tr
		JOIN tests t ON t.id = tr.test_id
		WHERE tr.run_id = $1 AND ($2 = '' OR tr.status = $2)
		ORDER BY CASE tr.status WHEN 'failed' THEN 0 WHEN 'skipped' THEN 1 ELSE 2 END, t.name`,
		runID, string(status))
	if err != nil {
		return nil, fmt.Errorf("запрос результатов: %w", err)
	}
	res, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.ResultRow, error) {
		var r usecase.ResultRow
		return r, row.Scan(&r.TestID, &r.Test, &r.Status, &r.DurationMs, &r.Error, &r.Classification)
	})
	if err != nil {
		return nil, fmt.Errorf("чтение результатов: %w", err)
	}
	return res, nil
}

// GetTest реализует usecase.TestReader.
func (s *Store) GetTest(ctx context.Context, id int64) (domain.Test, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var t domain.Test
	err := s.pool.QueryRow(ctx, `SELECT id, project, name FROM tests WHERE id = $1`, id).
		Scan(&t.ID, &t.Project, &t.Name)
	if err != nil {
		return domain.Test{}, notFound(err)
	}
	return t, nil
}

// TestHistory реализует usecase.TestReader. Оконная функция row_number()
// нумерует результаты внутри каждого ключа истории от новых сборок к
// старым — так за один запрос берутся последние perKey по каждому ключу.
func (s *Store) TestHistory(ctx context.Context, testID int64, perKey int) ([]usecase.HistoryEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT build_id, number, branch, run_id, platform, config, status, duration_ms, error_message, classification
		FROM (
			SELECT b.id AS build_id, b.number, b.branch, r.id AS run_id, r.platform, r.config,
			       tr.status, tr.duration_ms, coalesce(tr.error_message, '') AS error_message,
			       coalesce(tr.classification, '') AS classification,
			       row_number() OVER (PARTITION BY b.branch, r.platform, r.config ORDER BY b.number DESC) AS rn
			FROM test_results tr
			JOIN runs r ON r.id = tr.run_id
			JOIN builds b ON b.id = r.build_id
			WHERE tr.test_id = $1
		) h
		WHERE rn <= $2
		ORDER BY branch, platform, config, number`, testID, perKey)
	if err != nil {
		return nil, fmt.Errorf("запрос истории: %w", err)
	}
	res, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.HistoryEntry, error) {
		var e usecase.HistoryEntry
		err := row.Scan(&e.BuildID, &e.BuildNumber, &e.Branch, &e.RunID, &e.Platform, &e.Config,
			&e.Status, &e.DurationMs, &e.Error, &e.Classification)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("чтение истории: %w", err)
	}
	return res, nil
}

// PreviousStatuses реализует usecase.HistoryReader. Окно по каждому тесту
// выбирается оконной функцией: row_number() нумерует результаты теста от
// новых сборок к старым, и остаются первые limit.
func (s *Store) PreviousStatuses(ctx context.Context, key domain.RunKey, buildNumber, limit int,
	tests []string) (map[string][]domain.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT name, status
		FROM (
			SELECT t.name, tr.status, b.number,
			       row_number() OVER (PARTITION BY t.id ORDER BY b.number DESC) AS rn
			FROM test_results tr
			JOIN tests t ON t.id = tr.test_id
			JOIN runs r ON r.id = tr.run_id
			JOIN builds b ON b.id = r.build_id
			WHERE t.project = $1 AND t.name = ANY($5)
			  AND b.project = $1 AND b.branch = $2 AND r.platform = $3 AND r.config = $4
			  AND b.number < $6
			  AND tr.status IN ('passed', 'failed')
		) h
		WHERE rn <= $7
		ORDER BY name, number`,
		key.Project, key.Branch, key.Platform, key.Config, tests, buildNumber, limit)
	if err != nil {
		return nil, fmt.Errorf("запрос истории: %w", err)
	}

	history := make(map[string][]domain.Status)
	var (
		name   string
		status domain.Status
	)
	_, err = pgx.ForEachRow(rows, []any{&name, &status}, func() error {
		history[name] = append(history[name], status)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("чтение истории: %w", err)
	}
	return history, nil
}

// RecentStatuses реализует usecase.FlakyReader. Запрос просматривает все
// результаты; для объёмов курсовой это доли секунды, при росте данных его
// стоит ограничить последними сборками (см. docs/decisions.md).
func (s *Store) RecentStatuses(ctx context.Context, perKey int) ([]usecase.StatusPoint, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT test_id, name, project, branch, platform, config, build_id, number, status
		FROM (
			SELECT t.id AS test_id, t.name, t.project, b.branch, r.platform, r.config,
			       b.id AS build_id, b.number, tr.status,
			       row_number() OVER (PARTITION BY t.id, b.branch, r.platform, r.config
			                          ORDER BY b.number DESC) AS rn
			FROM test_results tr
			JOIN tests t ON t.id = tr.test_id
			JOIN runs r ON r.id = tr.run_id
			JOIN builds b ON b.id = r.build_id
			WHERE tr.status IN ('passed', 'failed')
		) h
		WHERE rn <= $1
		ORDER BY test_id, branch, platform, config, number`, perKey)
	if err != nil {
		return nil, fmt.Errorf("запрос недавней истории: %w", err)
	}
	points, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (usecase.StatusPoint, error) {
		var p usecase.StatusPoint
		err := row.Scan(&p.TestID, &p.Test, &p.Project, &p.Branch, &p.Platform, &p.Config,
			&p.BuildID, &p.BuildNumber, &p.Status)
		return p, err
	})
	if err != nil {
		return nil, fmt.Errorf("чтение недавней истории: %w", err)
	}
	return points, nil
}
