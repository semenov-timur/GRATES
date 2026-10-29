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
	got domain.Report
	res usecase.IngestResult
	err error
}

func (f *fakeIngester) Execute(_ context.Context, rep domain.Report) (usecase.IngestResult, error) {
	f.got = rep
	return f.res, f.err
}

func post(t *testing.T, ing ReportIngester, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(ing, slog.New(slog.DiscardHandler)).Register(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/reports", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	return rec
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
		Summary: domain.Summary{Total: 2, Passed: 1, Failed: 1},
		Verdict: domain.VerdictRed,
	}}

	rec := post(t, ing, validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
	}
	want := `{"run_id":10,"build_id":2,"summary":{"total":2,"passed":1,"failed":1,"skipped":0},"verdict":"red"}`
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

func TestPostReportErrors(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		err        error
		wantStatus int
		wantCode   string
		wantRunID  int64
	}{
		{name: "битый JSON", body: `{"project":`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "не тот тип поля", body: `{"build_number":"abc"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "прогон уже есть", body: validBody, err: &domain.RunExistsError{RunID: 77},
			wantStatus: http.StatusConflict, wantCode: "run_already_exists", wantRunID: 77},
		{name: "внутренняя ошибка", body: validBody, err: errors.New("db down"),
			wantStatus: http.StatusInternalServerError, wantCode: "internal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(t, &fakeIngester{err: tt.err}, tt.body)

			if rec.Code != tt.wantStatus {
				t.Errorf("код = %d, want %d", rec.Code, tt.wantStatus)
			}
			var resp errorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("ответ не JSON: %s", rec.Body)
			}
			if resp.Error.Code != tt.wantCode || resp.RunID != tt.wantRunID {
				t.Errorf("ответ = %+v", resp)
			}
			if strings.Contains(rec.Body.String(), "db down") {
				t.Error("детали внутренней ошибки попали в ответ клиенту")
			}
		})
	}
}
