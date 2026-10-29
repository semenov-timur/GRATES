// Package server содержит HTTP-сервер сервиса, роутер и служебные обработчики.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 10 * time.Second
	pingTimeout       = 2 * time.Second
)

// Pinger проверяет доступность БД. Его реализует *pgxpool.Pool;
// интерфейс нужен, чтобы тестировать /healthz без настоящей БД.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Routes — адаптер, который сам регистрирует свои маршруты
// (JSON API, HTML-страницы). Так роутер не зависит от конкретных адаптеров.
type Routes interface {
	Register(mux *http.ServeMux)
}

// NewRouter собирает роутер из служебного /healthz и маршрутов адаптеров.
func NewRouter(db Pinger, log *slog.Logger, routes ...Routes) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz(db, log))
	for _, r := range routes {
		r.Register(mux)
	}
	return mux
}

func healthz(db Pinger, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
		defer cancel()

		status, body := http.StatusOK, map[string]string{"status": "ok"}
		if err := db.Ping(ctx); err != nil {
			log.Warn("healthz: БД недоступна", "err", err)
			status, body = http.StatusServiceUnavailable, map[string]string{"status": "db_unavailable"}
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
}

// Server — HTTP-сервер с корректной остановкой.
type Server struct {
	srv *http.Server
	log *slog.Logger
}

// New создаёт сервер. ReadHeaderTimeout защищает от клиентов,
// которые открывают соединение и не присылают заголовки (Slowloris).
func New(addr string, handler http.Handler, log *slog.Logger) *Server {
	return &Server{
		srv: &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: readHeaderTimeout,
			IdleTimeout:       idleTimeout,
			ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
		},
		log: log,
	}
}

// Run слушает адрес и обслуживает запросы, пока не отменён ctx.
// После отмены перестаёт принимать новые соединения и ждёт
// завершения текущих запросов не дольше shutdownTimeout.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.srv.Addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.srv.Addr, err)
	}
	return s.serve(ctx, ln)
}

func (s *Server) serve(ctx context.Context, ln net.Listener) error {
	s.log.Info("HTTP-сервер запущен", "addr", ln.Addr().String())

	errCh := make(chan error, 1)
	go func() { errCh <- s.srv.Serve(ln) }()

	select {
	case err := <-errCh:
		return fmt.Errorf("HTTP-сервер: %w", err)
	case <-ctx.Done():
	}

	s.log.Info("остановка HTTP-сервера")
	// Исходный ctx уже отменён, поэтому для ожидания нужен новый.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := s.srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("остановка HTTP-сервера: %w", err)
	}
	if err := <-errCh; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("HTTP-сервер: %w", err)
	}
	return nil
}
