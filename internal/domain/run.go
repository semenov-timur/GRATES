package domain

import (
	"errors"
	"fmt"
	"time"
)

// Build — версия игры: проект + ветка + номер сборки.
type Build struct {
	ID        int64
	Project   string
	Branch    string
	Number    int
	CreatedAt time.Time
}

// Run — прогон тестов сборки на одной платформе в одной конфигурации.
type Run struct {
	ID         int64
	BuildID    int64
	Platform   string
	Config     string
	StartedAt  *time.Time
	FinishedAt *time.Time
	ReceivedAt time.Time
	Summary    Summary
	Verdict    Verdict
}

// Summary — количество тестов по статусам.
type Summary struct {
	Total   int
	Passed  int
	Failed  int
	Skipped int
}

// Summarize считает сводку по результатам прогона.
func Summarize(results []TestResult) Summary {
	s := Summary{Total: len(results)}
	for _, r := range results {
		switch r.Status {
		case StatusPassed:
			s.Passed++
		case StatusFailed:
			s.Failed++
		case StatusSkipped:
			s.Skipped++
		}
	}
	return s
}

// Verdict — итоговая оценка прогона или сборки (quality gate).
type Verdict string

// Возможные вердикты.
const (
	VerdictGreen  Verdict = "green"
	VerdictYellow Verdict = "yellow"
	VerdictRed    Verdict = "red"
)

// SimpleVerdict — упрощённый вердикт: любое падение делает его красным.
// Действует до появления анализа истории (регрессии, flaky-тесты).
func SimpleVerdict(s Summary) Verdict {
	if s.Failed == 0 {
		return VerdictGreen
	}
	return VerdictRed
}

// RunAnalysis — то, что сервис вычислил по отчёту и сохраняет вместе с ним.
type RunAnalysis struct {
	Summary Summary
	Verdict Verdict
}

// SavedRun — идентификаторы, под которыми сохранены прогон и его сборка.
type SavedRun struct {
	RunID   int64
	BuildID int64
}

// ErrRunExists — прогон с теми же сборкой, платформой и конфигурацией
// уже сохранён. Повторная отправка отчёта не должна создавать дубль.
var ErrRunExists = errors.New("прогон уже существует")

// RunExistsError уточняет ErrRunExists идентификатором уже сохранённого
// прогона, чтобы CI мог на него сослаться.
// Проверка: errors.Is(err, ErrRunExists) или errors.As(err, &e).
type RunExistsError struct {
	RunID int64
}

func (e *RunExistsError) Error() string {
	return fmt.Sprintf("%v: run_id=%d", ErrRunExists, e.RunID)
}

// Is позволяет errors.Is(err, ErrRunExists) распознать эту ошибку.
func (e *RunExistsError) Is(target error) bool {
	return target == ErrRunExists
}

// Test — автотест проекта; имя уникально в пределах проекта.
type Test struct {
	ID      int64
	Project string
	Name    string
}

// ErrNotFound — запрошенная сборка, прогон или тест не существует.
var ErrNotFound = errors.New("не найдено")
