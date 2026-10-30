package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"grates/internal/domain"
	"grates/internal/usecase"
)

type fakeIngester struct {
	got    domain.Report
	called bool
	res    usecase.IngestResult
	err    error
}

func (f *fakeIngester) Execute(_ context.Context, rep domain.Report) (usecase.IngestResult, error) {
	f.got, f.called = rep, true
	return f.res, f.err
}

// request выполняет запрос к API. Лимит тела ставится так же, как это
// делает middleware в боевом роутере.
func request(t *testing.T, ing ReportIngester, contentType, body string, limit int64) *httptest.ResponseRecorder {
	t.Helper()
	return requestTo(t, ing, contentType, "/api/v1/reports", body, limit)
}

func requestTo(t *testing.T, ing ReportIngester, contentType, target, body string, limit int64) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(ing, slog.New(slog.DiscardHandler)).Register(mux)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	h.ServeHTTP(rec, req)
	return rec
}

func post(t *testing.T, ing ReportIngester, body string) *httptest.ResponseRecorder {
	return request(t, ing, "application/json", body, 1<<20)
}

const validBody = `{
  "project": "SpaceRacer", "branch": "main", "build_number": 1235,
  "platform": "PS5", "config": "Development",
  "started_at": "2026-10-28T23:10:00Z",
  "results": [
    {"test": "Boot.MainMenuOpens", "status": "passed", "duration_ms": 4200},
    {"test": "Level1.PlayerCanFinish", "status": "failed", "error": "Timeout"}
  ]
}`

func TestPostReportCreated(t *testing.T) {
	ing := &fakeIngester{res: usecase.IngestResult{
		RunID: 10, BuildID: 2,
		Analysis: domain.RunAnalysis{
			Summary:     domain.Summary{Total: 2, Passed: 1, Failed: 1},
			Verdict:     domain.VerdictRed,
			Regressions: []string{"Level1.PlayerCanFinish"},
			// Остальные списки nil — в JSON должны стать [].
		},
	}}

	rec := post(t, ing, validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
	}
	want := `{"run_id":10,"build_id":2,"summary":{"total":2,"passed":1,"failed":1,"skipped":0},"verdict":"red",` +
		`"analysis":{"regressions":["Level1.PlayerCanFinish"],"flaky":[],"still_failing":[],"fixed":[]}}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("тело =\n%s\nwant\n%s", got, want)
	}

	// JSON должен корректно попасть в доменную модель.
	g := ing.got
	if g.Project != "SpaceRacer" || g.BuildNumber != 1235 || g.Platform != "PS5" || len(g.Results) != 2 {
		t.Errorf("отчёт разобран неверно: %+v", g)
	}
	if g.StartedAt == nil || g.FinishedAt != nil {
		t.Errorf("started_at/finished_at: %v / %v", g.StartedAt, g.FinishedAt)
	}
	if r := g.Results[0]; r.DurationMs == nil || *r.DurationMs != 4200 || r.Status != domain.StatusPassed {
		t.Errorf("результат 0: %+v", r)
	}
	if r := g.Results[1]; r.DurationMs != nil || r.Error != "Timeout" {
		t.Errorf("результат 1: %+v", r)
	}
}

func TestPostReportContentType(t *testing.T) {
	tests := []struct {
		contentType string
		wantStatus  int
	}{
		{"application/json", http.StatusCreated},
		{"application/json; charset=utf-8", http.StatusCreated},
		{"Application/JSON", http.StatusCreated},
		{"", http.StatusUnsupportedMediaType},
		{"text/plain", http.StatusUnsupportedMediaType},
		{"text/csv", http.StatusUnsupportedMediaType},
		{"не тип; вообще", http.StatusUnsupportedMediaType},
	}
	for _, tt := range tests {
		t.Run(tt.contentType, func(t *testing.T) {
			ing := &fakeIngester{}
			rec := request(t, ing, tt.contentType, validBody, 1<<20)
			if rec.Code != tt.wantStatus {
				t.Errorf("код = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusUnsupportedMediaType && ing.called {
				t.Error("сценарий вызван при неверном Content-Type")
			}
		})
	}
}

func TestPostReportTooLarge(t *testing.T) {
	ing := &fakeIngester{}
	rec := request(t, ing, "application/json", validBody, 50)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
	}
	if resp := decodeError(t, rec); resp.Error.Code != "payload_too_large" {
		t.Errorf("ответ %+v", resp)
	}
	if ing.called {
		t.Error("сценарий вызван для слишком большого тела")
	}
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorResponse {
	t.Helper()
	var resp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("ответ не JSON: %s", rec.Body)
	}
	return resp
}

func TestPostReportInvalidJSON(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantMessage string
	}{
		{"пустое тело", ``, "пустое"},
		{"оборванный JSON", `{"project":`, "оборван"},
		{"синтаксическая ошибка", `{"project" "x"}`, "позиции"},
		{"неверный тип", `{"build_number":"abc"}`, "build_number"},
		{"дробный номер сборки", `{"build_number":1.5}`, "build_number"},
		{"неизвестное поле", `{"project":"x","duration":5}`, "Неизвестное поле"},
		{"неизвестное поле в результате", `{"results":[{"test":"a","status":"passed","time":1}]}`, "Неизвестное поле"},
		{"лишние данные", `{"project":"x"} {"project":"y"}`, "лишние данные"},
		{"дата не в RFC 3339", `{"started_at":"28.10.2026"}`, "RFC 3339"},
		{"массив вместо объекта", `[1,2]`, "JSON-объектом"},
		{"неверный тип в результате", `{"results":[{"test":"a","status":"passed","duration_ms":"5"}]}`, "duration_ms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ing := &fakeIngester{}
			rec := post(t, ing, tt.body)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("код = %d", rec.Code)
			}
			resp := decodeError(t, rec)
			if resp.Error.Code != "invalid_json" || !strings.Contains(resp.Error.Message, tt.wantMessage) {
				t.Errorf("ответ %+v, ожидалось сообщение с %q", resp.Error, tt.wantMessage)
			}
			if ing.called {
				t.Error("сценарий вызван для некорректного JSON")
			}
		})
	}
}

func TestPostReportValidationFailed(t *testing.T) {
	ing := &fakeIngester{err: &domain.ValidationError{Fields: []domain.FieldError{
		{Field: "project", Message: "обязательное поле"},
		{Field: "results[1].status", Message: "допустимые значения: passed, failed, skipped"},
	}}}

	rec := post(t, ing, validBody)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("код = %d", rec.Code)
	}
	want := `{"error":{"code":"validation_failed","message":"Отчёт не прошёл проверку","details":[` +
		`{"field":"project","message":"обязательное поле"},` +
		`{"field":"results[1].status","message":"допустимые значения: passed, failed, skipped"}]}}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("тело =\n%s\nwant\n%s", got, want)
	}
}

func TestPostReportIngestErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantRunID  int64
	}{
		{name: "прогон уже есть", err: &domain.RunExistsError{RunID: 77},
			wantStatus: http.StatusConflict, wantCode: "run_already_exists", wantRunID: 77},
		{name: "внутренняя ошибка", err: errors.New("db down"),
			wantStatus: http.StatusInternalServerError, wantCode: "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(t, &fakeIngester{err: tt.err}, validBody)

			if rec.Code != tt.wantStatus {
				t.Errorf("код = %d, want %d", rec.Code, tt.wantStatus)
			}
			resp := decodeError(t, rec)
			if resp.Error.Code != tt.wantCode || resp.RunID != tt.wantRunID {
				t.Errorf("ответ = %+v", resp)
			}
			if strings.Contains(rec.Body.String(), "db down") {
				t.Error("детали внутренней ошибки попали в ответ клиенту")
			}
		})
	}
}
