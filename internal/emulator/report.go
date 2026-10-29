// Package emulator генерирует правдоподобные отчёты о прогонах автотестов,
// как их прислал бы настоящий CI. Пакет сознательно не импортирует код
// сервиса: имитатор — внешний клиент и знает только формат API.
package emulator

import "time"

// Report — тело запроса POST /api/v1/reports.
type Report struct {
	Project     string    `json:"project"`
	Branch      string    `json:"branch"`
	BuildNumber int       `json:"build_number"`
	Platform    string    `json:"platform"`
	Config      string    `json:"config"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at"`
	Results     []Result  `json:"results"`
}

// Result — результат одного теста в отчёте.
type Result struct {
	Test       string `json:"test"`
	Status     string `json:"status"`
	DurationMs *int   `json:"duration_ms,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Статусы теста в формате API.
const (
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)
