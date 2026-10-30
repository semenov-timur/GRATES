package domain

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Ограничения отчёта.
const (
	MaxNameLen     = 100
	MaxTestNameLen = 200
	MinResults     = 1
	MaxResults     = 5000
	MaxErrorLen    = 10000
	// Номер сборки и длительность хранятся как 32-битные целые. Значение
	// сверх предела — ошибка в отчёте, и CI должен узнать об этом как о
	// некорректных данных, а не получить 500 от БД.
	MaxBuildNumber = math.MaxInt32
	MaxDurationMs  = math.MaxInt32
)

// namePattern — допустимые символы в проекте, ветке, платформе и
// конфигурации: их показывают в URL и фильтрах, пробелы и кириллица там
// только мешают. Регулярное выражение неизменяемо, состояния не хранит.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

// ErrValidation — отчёт нарушает правила из раздела «валидация».
var ErrValidation = errors.New("отчёт не прошёл проверку")

// FieldError — одна ошибка проверки. Field — путь к полю в терминах
// формата отчёта, например "results[1].status".
type FieldError struct {
	Field   string
	Message string
}

// ValidationError содержит все найденные ошибки проверки отчёта.
// errors.Is(err, ErrValidation) распознаёт её.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%v: %d ош.", ErrValidation, len(e.Fields))
}

// Is позволяет errors.Is(err, ErrValidation) распознать эту ошибку.
func (e *ValidationError) Is(target error) bool {
	return target == ErrValidation
}

// Valid сообщает, допустим ли статус.
func (s Status) Valid() bool {
	switch s {
	case StatusPassed, StatusFailed, StatusSkipped:
		return true
	}
	return false
}

// Validate проверяет отчёт и возвращает *ValidationError со всеми
// найденными ошибками сразу — CI исправит их за одну итерацию, а не по одной.
func (r Report) Validate() error {
	var v validator

	v.name("project", r.Project)
	v.name("branch", r.Branch)
	v.name("platform", r.Platform)
	v.name("config", r.Config)

	if r.BuildNumber <= 0 {
		v.add("build_number", "должен быть целым числом больше 0")
	} else if r.BuildNumber > MaxBuildNumber {
		v.add("build_number", fmt.Sprintf("не больше %d", MaxBuildNumber))
	}
	if r.StartedAt != nil && r.FinishedAt != nil && r.StartedAt.After(*r.FinishedAt) {
		v.add("finished_at", "не может быть раньше started_at")
	}
	if n := len(r.Results); n < MinResults || n > MaxResults {
		v.add("results", fmt.Sprintf("должно быть от %d до %d результатов, получено %d", MinResults, MaxResults, n))
	}

	firstIndex := make(map[string]int, len(r.Results))
	for i, res := range r.Results {
		field := fmt.Sprintf("results[%d]", i)

		switch n := utf8.RuneCountInString(res.Test); {
		case n == 0:
			v.add(field+".test", "обязательное поле")
		case n > MaxTestNameLen:
			v.add(field+".test", fmt.Sprintf("не длиннее %d символов", MaxTestNameLen))
		case strings.ContainsRune(res.Test, 0):
			// PostgreSQL не хранит NUL в тексте.
			v.add(field+".test", "недопустимый символ NUL")
		default:
			if j, dup := firstIndex[res.Test]; dup {
				v.add(field+".test", fmt.Sprintf("тест %q уже есть в results[%d]", res.Test, j))
			} else {
				firstIndex[res.Test] = i
			}
		}

		if !res.Status.Valid() {
			v.add(field+".status", "допустимые значения: passed, failed, skipped")
		}
		if res.DurationMs != nil && *res.DurationMs < 0 {
			v.add(field+".duration_ms", "не может быть отрицательной")
		} else if res.DurationMs != nil && *res.DurationMs > MaxDurationMs {
			v.add(field+".duration_ms", fmt.Sprintf("не больше %d", MaxDurationMs))
		}
	}

	return v.err()
}

type validator struct {
	fields []FieldError
}

func (v *validator) add(field, msg string) {
	v.fields = append(v.fields, FieldError{Field: field, Message: msg})
}

func (v *validator) name(field, value string) {
	switch n := utf8.RuneCountInString(value); {
	case n == 0:
		v.add(field, "обязательное поле")
	case n > MaxNameLen:
		v.add(field, fmt.Sprintf("не длиннее %d символов", MaxNameLen))
	case !namePattern.MatchString(value):
		v.add(field, "допустимы латинские буквы, цифры и символы _ . - /")
	}
}

func (v *validator) err() error {
	if len(v.fields) == 0 {
		return nil
	}
	return &ValidationError{Fields: v.fields}
}

// Normalized возвращает копию отчёта с приведёнными к хранимому виду текстами
// ошибок: символы NUL (бинарный мусор в выводе теста, PostgreSQL их не хранит)
// удалены, слишком длинные тексты обрезаны до MaxErrorLen символов с пометкой.
// Отказывать из-за содержимого стектрейса не нужно, а хранить мегабайты
// текста — тоже. Исходный отчёт не изменяется.
func (r Report) Normalized() Report {
	results := make([]TestResult, len(r.Results))
	copy(results, r.Results)
	for i := range results {
		results[i].Error = truncateError(strings.ReplaceAll(results[i].Error, "\x00", ""))
	}
	r.Results = results
	return r
}

func truncateError(s string) string {
	n := utf8.RuneCountInString(s)
	if n <= MaxErrorLen {
		return s
	}
	mark := fmt.Sprintf("\n… [сообщение обрезано, исходная длина %d символов]", n)
	keep := MaxErrorLen - utf8.RuneCountInString(mark)
	// Обрезаем по символам, а не по байтам, чтобы не разрезать букву UTF-8 пополам.
	return string([]rune(s)[:keep]) + mark
}
