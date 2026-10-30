// Package httpapi — API, через которое CI присылает отчёты в формате JSON
// или JUnit XML. Здесь разбирается запрос, вызывается сценарий и доменные
// ошибки переводятся в HTTP-коды.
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

// postReport выбирает разбор по Content-Type. Дальше путь один: любой формат
// превращается в domain.Report и попадает в тот же сценарий.
func (h *Handler) postReport(w http.ResponseWriter, r *http.Request) {
	var (
		rep domain.Report
		err error
	)
	switch mediaType(r.Header.Get("Content-Type")) {
	case "application/json":
		rep, err = decodeJSONReport(r.Body)
	case "application/xml", "text/xml":
		rep, err = decodeJUnitReport(r.Body, r.URL.Query())
	default:
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type",
			"Ожидается Content-Type: application/json или application/xml", nil)
		return
	}
	if err != nil {
		h.writeFailure(w, err)
		return
	}

	res, err := h.ingest.Execute(r.Context(), rep)
	if err != nil {
		h.writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, newReportResponse(res))
}

// badBodyError — тело запроса не удалось разобрать: code и message уходят клиенту.
type badBodyError struct {
	code    string
	message string
}

func (e *badBodyError) Error() string { return e.message }

// writeFailure — единственное место, где ошибки разбора и доменные ошибки
// становятся HTTP-кодами.
func (h *Handler) writeFailure(w http.ResponseWriter, err error) {
	var (
		tooLarge *http.MaxBytesError
		badBody  *badBodyError
		invalid  *domain.ValidationError
		exists   *domain.RunExistsError
	)
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large",
			fmt.Sprintf("Тело запроса больше %d байт", tooLarge.Limit), nil)
	case errors.As(err, &badBody):
		writeError(w, http.StatusBadRequest, badBody.code, badBody.message, nil)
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

// mediaType возвращает тип без параметров (charset и т. п.) в нижнем регистре
// или пустую строку, если заголовок некорректен.
func mediaType(contentType string) string {
	t, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return t
}

// decodeJSONReport разбирает JSON-отчёт и переводит ошибки разбора в ответ клиенту.
func decodeJSONReport(body io.Reader) (domain.Report, error) {
	req, err := readJSONRequest(body)
	if err == nil {
		return req.toDomain(), nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return domain.Report{}, err
	}
	return domain.Report{}, &badBodyError{code: "invalid_json", message: describeJSONError(err)}
}

// readJSONRequest строго разбирает тело: неизвестные поля и данные после
// JSON-объекта — ошибка. Опечатка в имени поля у CI («duration» вместо
// «duration_ms») иначе молча потеряла бы данные.
func readJSONRequest(body io.Reader) (reportRequest, error) {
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
