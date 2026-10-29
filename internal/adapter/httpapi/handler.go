// Package httpapi — JSON API, через которое CI присылает отчёты.
// Здесь разбирается запрос, вызывается сценарий и доменные ошибки
// переводятся в HTTP-коды.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"grates/internal/domain"
	"grates/internal/usecase"
)

// ReportIngester — сценарий приёма отчёта. Интерфейс объявлен здесь,
// у потребителя, чтобы обработчик можно было тестировать с заглушкой.
type ReportIngester interface {
	Execute(ctx context.Context, rep domain.Report) (usecase.IngestResult, error)
}

// Handler обслуживает /api/v1/*.
type Handler struct {
	ingest ReportIngester
	log    *slog.Logger
}

// NewHandler создаёт обработчик API.
func NewHandler(ingest ReportIngester, log *slog.Logger) *Handler {
	return &Handler{ingest: ingest, log: log}
}

// Register регистрирует маршруты API в роутере.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/reports", h.postReport)
}

func (h *Handler) postReport(w http.ResponseWriter, r *http.Request) {
	var req reportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Тело запроса не является корректным JSON: "+err.Error())
		return
	}

	res, err := h.ingest.Execute(r.Context(), req.toDomain())
	if err != nil {
		var exists *domain.RunExistsError
		if errors.As(err, &exists) {
			writeJSON(w, http.StatusConflict, errorResponse{
				Error: errorBody{Code: "run_already_exists", Message: "Прогон этой сборки на этой платформе и конфигурации уже принят"},
				RunID: exists.RunID,
			})
			return
		}
		// Подробности внутренней ошибки — только в лог, клиенту они ни к чему.
		h.log.Error("приём отчёта", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Внутренняя ошибка сервера")
		return
	}

	writeJSON(w, http.StatusCreated, newReportResponse(res))
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: errorBody{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
