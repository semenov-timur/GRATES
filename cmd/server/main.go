// Команда server — точка входа сервиса GRATES. Здесь (composition root)
// читается конфиг, создаются зависимости и связываются между собой.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	// Встраивает базу часовых поясов в бинарник: в минимальном
	// Docker-образе её нет, и APP_TIMEZONE иначе не загрузился бы.
	_ "time/tzdata"

	"grates/internal/adapter/httpapi"
	"grates/internal/adapter/postgres"
	webui "grates/internal/adapter/web"
	"grates/internal/domain"
	"grates/internal/infra/config"
	"grates/internal/infra/db"
	"grates/internal/infra/server"
	"grates/internal/usecase"
	"grates/migrations"
	"grates/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

// run вынесен из main, чтобы defer-ы (закрытие пула и т. п.) срабатывали
// и при ошибке: os.Exit их пропускает.
func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("конфигурация: %w", err)
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	// ctx отменяется по Ctrl+C (SIGINT) или SIGTERM от docker stop.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool, migrations.FS, log); err != nil {
		return err
	}

	// Слои связываются снаружи внутрь: репозиторий → сценарии → адаптеры.
	analysis := domain.AnalysisConfig{
		HistoryWindow: cfg.HistoryWindow,
		FlakyMinRuns:  cfg.FlakyMinRuns,
		FlakyMinFlips: cfg.FlakyMinFlips,
	}
	store := postgres.NewStore(pool)
	ingest := usecase.NewIngestReport(store, store, analysis)
	pageUseCases := webui.UseCases{
		ListBuilds:     usecase.NewListBuilds(store),
		GetBuild:       usecase.NewGetBuild(store),
		GetRun:         usecase.NewGetRun(store),
		GetTestHistory: usecase.NewGetTestHistory(store),
		ListFlaky:      usecase.NewListFlaky(store, analysis),
		GetMatrix:      usecase.NewGetPlatformMatrix(store),
	}

	api := httpapi.NewHandler(ingest, log)
	pages, err := webui.NewHandler(web.Assets, pageUseCases, analysis, cfg.Location, log)
	if err != nil {
		return err
	}

	// Порядок важен: журнал снаружи, чтобы в него попал и ответ 500 от Recover.
	handler := server.Chain(server.NewRouter(pool, log, api, pages),
		server.LogRequests(log),
		server.Recover(log),
		server.LimitBody(cfg.MaxReportBytes),
	)
	srv := server.New(cfg.HTTPAddr, handler, log)
	if err := srv.Run(ctx); err != nil {
		return err
	}

	log.Info("сервис остановлен")
	return nil
}
