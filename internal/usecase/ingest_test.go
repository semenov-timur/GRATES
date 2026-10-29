package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"grates/internal/domain"
)

// fakeStore запоминает, что ему передали, и возвращает заданный ответ.
type fakeStore struct {
	gotReport   domain.Report
	gotAnalysis domain.RunAnalysis
	saved       domain.SavedRun
	err         error
}

func (f *fakeStore) SaveRun(_ context.Context, rep domain.Report, a domain.RunAnalysis) (domain.SavedRun, error) {
	f.gotReport, f.gotAnalysis = rep, a
	return f.saved, f.err
}

func validReport() domain.Report {
	return domain.Report{
		Project: "SpaceRacer", Branch: "main", BuildNumber: 1, Platform: "PC", Config: "Development",
		Results: []domain.TestResult{
			{Test: "a", Status: domain.StatusPassed},
			{Test: "b", Status: domain.StatusFailed},
		},
	}
}

func TestIngestReport(t *testing.T) {
	rep := validReport()
	store := &fakeStore{saved: domain.SavedRun{RunID: 7, BuildID: 3}}

	got, err := NewIngestReport(store).Execute(context.Background(), rep)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	want := IngestResult{
		RunID: 7, BuildID: 3,
		Summary: domain.Summary{Total: 2, Passed: 1, Failed: 1},
		Verdict: domain.VerdictRed,
	}
	if got != want {
		t.Errorf("результат = %+v, want %+v", got, want)
	}
	if store.gotAnalysis.Summary != want.Summary || store.gotAnalysis.Verdict != want.Verdict {
		t.Errorf("в хранилище передан анализ %+v", store.gotAnalysis)
	}
}

func TestIngestReportRunExists(t *testing.T) {
	store := &fakeStore{err: &domain.RunExistsError{RunID: 5}}

	_, err := NewIngestReport(store).Execute(context.Background(), validReport())

	// Обёртка сценария не должна прятать доменную ошибку от адаптера.
	var re *domain.RunExistsError
	if !errors.As(err, &re) || re.RunID != 5 {
		t.Errorf("ожидалась RunExistsError{5}, получено %v", err)
	}
}

func TestIngestReportInvalid(t *testing.T) {
	store := &fakeStore{}
	rep := validReport()
	rep.Results[0].Status = "broken"

	_, err := NewIngestReport(store).Execute(context.Background(), rep)

	var ve *domain.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 {
		t.Fatalf("ожидалась ValidationError с одной ошибкой, получено %v", err)
	}
	if store.gotReport.Project != "" {
		t.Error("некорректный отчёт дошёл до хранилища")
	}
}

func TestIngestReportTruncatesErrors(t *testing.T) {
	store := &fakeStore{}
	rep := validReport()
	rep.Results[1].Error = strings.Repeat("x", domain.MaxErrorLen*2)

	if _, err := NewIngestReport(store).Execute(context.Background(), rep); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(store.gotReport.Results[1].Error); n > domain.MaxErrorLen {
		t.Errorf("в хранилище ушла ошибка длиной %d символов", n)
	}
	if !strings.Contains(store.gotReport.Results[1].Error, "обрезано") {
		t.Error("нет пометки об обрезке")
	}
}
