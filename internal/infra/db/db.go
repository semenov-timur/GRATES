// Package db открывает пул соединений с PostgreSQL и применяет миграции.
package db

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const connectTimeout = 5 * time.Second

// Connect создаёт пул соединений и сразу проверяет, что БД доступна:
// иначе сервис «стартовал бы», но падал на первом запросе.
func Connect(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("создание пула: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("проверка соединения с БД: %w", err)
	}
	return pool, nil
}

// Migrate применяет к БД все ещё не применённые миграции из fsys.
// goose работает через database/sql, поэтому поверх пула pgx
// открывается обёртка *sql.DB; соединения при этом общие.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, log *slog.Logger) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys)
	if err != nil {
		return fmt.Errorf("инициализация goose: %w", err)
	}

	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("применение миграций: %w", err)
	}
	for _, r := range results {
		log.Info("миграция применена", "file", r.Source.Path, "duration", r.Duration)
	}

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("чтение версии схемы: %w", err)
	}
	log.Info("схема БД актуальна", "version", version)
	return nil
}
