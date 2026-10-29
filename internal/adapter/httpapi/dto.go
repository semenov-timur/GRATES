package httpapi

import (
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
)

// reportRequest — тело POST /api/v1/reports. Отдельный тип (DTO), а не
// domain.Report с json-тегами: формат API может меняться независимо
// от доменной модели, а домен не знает про JSON.
type reportRequest struct {
	Project     string          `json:"project"`
	Branch      string          `json:"branch"`
	BuildNumber int             `json:"build_number"`
	Platform    string          `json:"platform"`
	Config      string          `json:"config"`
	StartedAt   *time.Time      `json:"started_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
	Results     []resultRequest `json:"results"`
}

type resultRequest struct {
	Test       string `json:"test"`
	Status     string `json:"status"`
	DurationMs *int   `json:"duration_ms"`
	Error      string `json:"error"`
}

func (r reportRequest) toDomain() domain.Report {
	results := make([]domain.TestResult, len(r.Results))
	for i, res := range r.Results {
		results[i] = domain.TestResult{
			Test:       res.Test,
			Status:     domain.Status(res.Status),
			DurationMs: res.DurationMs,
			Error:      res.Error,
		}
	}
	return domain.Report{
		Project:     r.Project,
		Branch:      r.Branch,
		BuildNumber: r.BuildNumber,
		Platform:    r.Platform,
		Config:      r.Config,
		StartedAt:   r.StartedAt,
		FinishedAt:  r.FinishedAt,
		Results:     results,
	}
}

// reportResponse — ответ 201 на принятый отчёт.
type reportResponse struct {
	RunID    int64            `json:"run_id"`
	BuildID  int64            `json:"build_id"`
	Summary  summaryResponse  `json:"summary"`
	Verdict  string           `json:"verdict"`
	Analysis analysisResponse `json:"analysis"`
}

type summaryResponse struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// analysisResponse — какие тесты что «сделали» в этом прогоне.
// Пустые списки отдаются как [], а не null: CI проще их обходить.
type analysisResponse struct {
	Regressions  []string `json:"regressions"`
	Flaky        []string `json:"flaky"`
	StillFailing []string `json:"still_failing"`
	Fixed        []string `json:"fixed"`
}

func newReportResponse(res usecase.IngestResult) reportResponse {
	a := res.Analysis
	return reportResponse{
		RunID:   res.RunID,
		BuildID: res.BuildID,
		Summary: summaryResponse{
			Total:   a.Summary.Total,
			Passed:  a.Summary.Passed,
			Failed:  a.Summary.Failed,
			Skipped: a.Summary.Skipped,
		},
		Verdict: string(a.Verdict),
		Analysis: analysisResponse{
			Regressions:  nonNil(a.Regressions),
			Flaky:        nonNil(a.Flaky),
			StillFailing: nonNil(a.StillFailing),
			Fixed:        nonNil(a.Fixed),
		},
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// errorResponse — единый формат ошибок API.
type errorResponse struct {
	Error errorBody `json:"error"`
	// RunID заполняется только при 409: CI узнаёт, какой прогон уже сохранён.
	RunID int64 `json:"run_id,omitempty"`
}

type errorBody struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []errorDetail `json:"details,omitempty"`
}

// errorDetail — ошибка в конкретном поле отчёта.
type errorDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}
