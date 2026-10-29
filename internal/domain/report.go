// Package domain содержит сущности сервиса и бизнес-правила, не зависящие
// ни от HTTP, ни от БД. Здесь используется только стандартная библиотека.
package domain

import "time"

// Status — итог одного теста в прогоне.
type Status string

// Допустимые статусы теста.
const (
	StatusPassed  Status = "passed"
	StatusFailed  Status = "failed"
	StatusSkipped Status = "skipped"
)

// Report — отчёт о прогоне автотестов одной сборки на одной платформе
// в одной конфигурации, как его присылает CI.
type Report struct {
	Project     string
	Branch      string
	BuildNumber int
	Platform    string
	Config      string
	// StartedAt и FinishedAt необязательны: nil — CI время не прислал.
	StartedAt  *time.Time
	FinishedAt *time.Time
	Results    []TestResult
}

// TestResult — результат одного теста в прогоне.
type TestResult struct {
	Test   string
	Status Status
	// DurationMs необязательна: у пропущенных тестов длительности обычно нет.
	DurationMs *int
	Error      string
}
