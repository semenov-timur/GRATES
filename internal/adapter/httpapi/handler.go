// Package httpapi — JSON API, через которое CI присылает отчёты.
// Здесь разбирается запрос, вызывается сценарий и доменные ошибки
// переводятся в HTTP-коды.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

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
	if !isJSON(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type",
			"Ожидается Content-Type: application/json", nil)
		return
	}

	req, err := decodeReport(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large",
				fmt.Sprintf("Тело запроса больше %d байт", tooLarge.Limit), nil)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json", describeJSONError(err), nil)
		return
	}

	res, err := h.ingest.Execute(r.Context(), req.toDomain())
	if err != nil {
		h.writeIngestError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, newReportResponse(res))
}

// writeIngestError — единственное место, где доменные ошибки становятся HTTP-кодами.
func (h *Handler) writeIngestError(w http.ResponseWriter, err error) {
	var (
		invalid *domain.ValidationError
		exists  *domain.RunExistsError
	)
	switch {
	case errors.As(err, &invalid):
		details := make([]errorDetail, len(invalid.Fields))
		for i, f := range invalid.Fields {
			details[i] = errorDetail{Field: f.Field, Message: f.Message}
		}
		writeError(w, http.StatusBadRequest, "validation_failed", "Отчёт не прошёл проверку", details)
	case errors.As(err, &exists):
		writeJSON(w, http.StatusConflict, errorResponse{
			Error: errorBody{Code: "run_already_exists", Message: "Прогон этой сборки на этой платформе и конфигурации уже принят"},
			RunID: exists.RunID,
		})
	default:
		// Подробности внутренней ошибки — только в лог, клиенту они ни к чему.
		h.log.Error("приём отчёта", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Внутренняя ошибка сервера", nil)
	}
}

func isJSON(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "application/json"
}

// decodeReport строго разбирает тело: неизвестные поля и данные после
// JSON-объекта — ошибка. Опечатка в имени поля у CI («duration» вместо
// «duration_ms») иначе молча потеряла бы данные.
func decodeReport(body io.Reader) (reportRequest, error) {
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()

	var req reportRequest
	if err := dec.Decode(&req); err != nil {
		return reportRequest{}, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return reportRequest{}, err
		}
		return reportRequest{}, errTrailingData
	}
	return req, nil
}

var errTrailingData = errors.New("trailing data")

// describeJSONError превращает ошибку encoding/json в понятное сообщение.
func describeJSONError(err error) string {
	var (
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
		timeErr   *time.ParseError
	)
	switch {
	case errors.Is(err, io.EOF):
		return "Тело запроса пустое"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "JSON оборван: тело запроса закончилось раньше времени"
	case errors.Is(err, errTrailingData):
		return "После JSON-объекта есть лишние данные"
	case errors.As(err, &syntaxErr):
		return fmt.Sprintf("Синтаксическая ошибка JSON в позиции %d", syntaxErr.Offset)
	case errors.As(err, &typeErr) && typeErr.Field == "":
		return "Тело запроса должно быть JSON-объектом"
	case errors.As(err, &typeErr):
		return fmt.Sprintf("Поле %s: неверный тип значения (%s)", typeErr.Field, typeErr.Value)
	case errors.As(err, &timeErr):
		return "Дата должна быть в формате RFC 3339, например 2026-10-28T23:10:00Z"
	case strings.Contains(err.Error(), "unknown field"):
		name := err.Error()[strings.Index(err.Error(), "unknown field")+len("unknown field"):]
		return "Неизвестное поле" + name
	default:
		return "Некорректный JSON: " + err.Error()
	}
}

func writeError(w http.ResponseWriter, status int, code, message string, details []errorDetail) {
	writeJSON(w, status, errorResponse{Error: errorBody{Code: code, Message: message, Details: details}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
