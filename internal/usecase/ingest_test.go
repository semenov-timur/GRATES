package usecase

import (
	"context"
	"errors"
	"slices"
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

// fakeHistory возвращает заданную историю и запоминает запрос.
type fakeHistory struct {
	h        map[string][]domain.Status
	gotKey   domain.RunKey
	gotBuild int
	gotLimit int
	gotTests []string
	err      error
}

func (f *fakeHistory) PreviousStatuses(_ context.Context, key domain.RunKey, build, limit int, tests []string) (map[string][]domain.Status, error) {
	f.gotKey, f.gotBuild, f.gotLimit, f.gotTests = key, build, limit, tests
	return f.h, f.err
}

func newIngest(store ReportStore, h HistoryReader) *IngestReport {
	if h == nil {
		h = &fakeHistory{}
	}
	return NewIngestReport(store, h, domain.DefaultAnalysisConfig())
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

	got, err := newIngest(store, nil).Execute(context.Background(), rep)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if got.RunID != 7 || got.BuildID != 3 {
		t.Errorf("идентификаторы %+v", got)
	}
	a := got.Analysis
	if a.Summary != (domain.Summary{Total: 2, Passed: 1, Failed: 1}) || a.Verdict != domain.VerdictRed {
		t.Errorf("анализ %+v", a)
	}
	if store.gotAnalysis.Verdict != a.Verdict || len(store.gotAnalysis.Classifications) != 2 {
		t.Errorf("в хранилище передан анализ %+v", store.gotAnalysis)
	}
}

func TestIngestReportRunExists(t *testing.T) {
	store := &fakeStore{err: &domain.RunExistsError{RunID: 5}}

	_, err := newIngest(store, nil).Execute(context.Background(), validReport())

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

	_, err := newIngest(store, nil).Execute(context.Background(), rep)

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

	if _, err := newIngest(store, nil).Execute(context.Background(), rep); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(store.gotReport.Results[1].Error); n > domain.MaxErrorLen {
		t.Errorf("в хранилище ушла ошибка длиной %d символов", n)
	}
	if !strings.Contains(store.gotReport.Results[1].Error, "обрезано") {
		t.Error("нет пометки об обрезке")
	}
}

func TestIngestReportUsesHistory(t *testing.T) {
	rep := validReport()
	rep.BuildNumber = 26
	rep.Results = []domain.TestResult{
		{Test: "Level2.BossFightCompletes", Status: domain.StatusPassed},
		{Test: "Network.MatchmakingConnects", Status: domain.StatusFailed},
	}
	hist := &fakeHistory{h: map[string][]domain.Status{
		"Level2.BossFightCompletes":   {"passed", "passed", "passed", "failed", "failed"},
		"Network.MatchmakingConnects": {"passed", "failed", "passed", "failed", "passed"},
	}}
	store := &fakeStore{saved: domain.SavedRun{RunID: 1}}

	got, err := newIngest(store, hist).Execute(context.Background(), rep)
	if err != nil {
		t.Fatal(err)
	}

	if hist.gotKey != rep.Key() || hist.gotBuild != 26 || hist.gotLimit != 10 || len(hist.gotTests) != 2 {
		t.Errorf("запрос истории: %+v build=%d limit=%d tests=%v", hist.gotKey, hist.gotBuild, hist.gotLimit, hist.gotTests)
	}
	a := got.Analysis
	if !slices.Equal(a.Classifications, []domain.Classification{domain.ClassFixed, domain.ClassFlaky}) {
		t.Errorf("классификации %v", a.Classifications)
	}
	// Единственное падение — у нестабильного теста: прогон жёлтый.
	if a.Verdict != domain.VerdictYellow || !slices.Equal(a.Fixed, []string{"Level2.BossFightCompletes"}) {
		t.Errorf("вердикт %s, fixed %v", a.Verdict, a.Fixed)
	}
}

func TestIngestReportHistoryError(t *testing.T) {
	store := &fakeStore{}
	_, err := newIngest(store, &fakeHistory{err: errors.New("db down")}).Execute(context.Background(), validReport())
	if err == nil || store.gotReport.Project != "" {
		t.Errorf("ошибка чтения истории должна прервать приём: err=%v", err)
	}
}
