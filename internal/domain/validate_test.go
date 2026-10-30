package domain

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func validReport() Report {
	return Report{
		Project: "SpaceRacer", Branch: "release-1.2/hotfix", BuildNumber: 1,
		Platform: "PS5", Config: "Development",
		Results: []TestResult{
			{Test: "Boot.MainMenuOpens", Status: StatusPassed},
			{Test: "Shop.BuyItem", Status: StatusSkipped},
		},
	}
}

func ptr[T any](v T) *T { return &v }

func TestValidate(t *testing.T) {
	t0 := time.Date(2026, 10, 28, 23, 10, 0, 0, time.UTC)
	results := func(n int) []TestResult {
		rs := make([]TestResult, n)
		for i := range rs {
			rs[i] = TestResult{Test: fmt.Sprintf("Test.%d", i), Status: StatusPassed}
		}
		return rs
	}

	tests := []struct {
		name   string
		modify func(r *Report)
		// wantFields — поля, по которым ожидаются ошибки; пусто — отчёт корректен.
		wantFields []string
	}{
		{name: "корректный отчёт", modify: func(r *Report) {}},
		{name: "время начала и окончания совпадают", modify: func(r *Report) { r.StartedAt, r.FinishedAt = &t0, &t0 }},
		{name: "ровно 100 символов в имени", modify: func(r *Report) { r.Project = strings.Repeat("a", 100) }},
		{name: "ровно 5000 результатов", modify: func(r *Report) { r.Results = results(5000) }},
		{name: "нулевая длительность", modify: func(r *Report) { r.Results[0].DurationMs = ptr(0) }},
		{name: "предельный номер сборки", modify: func(r *Report) { r.BuildNumber = MaxBuildNumber }},
		{name: "предельная длительность", modify: func(r *Report) { r.Results[0].DurationMs = ptr(MaxDurationMs) }},
		{name: "NUL в тексте ошибки не повод для отказа", modify: func(r *Report) { r.Results[0].Error = "a\x00b" }},
		{name: "кириллица в имени теста допустима", modify: func(r *Report) { r.Results[0].Test = "Меню.Открывается" }},

		{name: "пустой проект", modify: func(r *Report) { r.Project = "" }, wantFields: []string{"project"}},
		{name: "101 символ в ветке", modify: func(r *Report) { r.Branch = strings.Repeat("b", 101) }, wantFields: []string{"branch"}},
		{name: "пробел в платформе", modify: func(r *Report) { r.Platform = "Xbox Series" }, wantFields: []string{"platform"}},
		{name: "кириллица в конфигурации", modify: func(r *Report) { r.Config = "Отладка" }, wantFields: []string{"config"}},
		{name: "номер сборки 0", modify: func(r *Report) { r.BuildNumber = 0 }, wantFields: []string{"build_number"}},
		{name: "отрицательный номер сборки", modify: func(r *Report) { r.BuildNumber = -5 }, wantFields: []string{"build_number"}},
		{name: "номер сборки больше предела", modify: func(r *Report) { r.BuildNumber = MaxBuildNumber + 1 }, wantFields: []string{"build_number"}},
		{name: "длительность больше предела", modify: func(r *Report) { r.Results[0].DurationMs = ptr(MaxDurationMs + 1) }, wantFields: []string{"results[0].duration_ms"}},
		{name: "NUL в имени теста", modify: func(r *Report) { r.Results[0].Test = "A\x00B" }, wantFields: []string{"results[0].test"}},
		{name: "начало позже окончания", modify: func(r *Report) {
			r.StartedAt, r.FinishedAt = ptr(t0.Add(time.Second)), &t0
		}, wantFields: []string{"finished_at"}},
		{name: "нет результатов", modify: func(r *Report) { r.Results = nil }, wantFields: []string{"results"}},
		{name: "5001 результат", modify: func(r *Report) { r.Results = results(5001) }, wantFields: []string{"results"}},
		{name: "пустое имя теста", modify: func(r *Report) { r.Results[1].Test = "" }, wantFields: []string{"results[1].test"}},
		{name: "201 символ в имени теста", modify: func(r *Report) { r.Results[0].Test = strings.Repeat("т", 201) }, wantFields: []string{"results[0].test"}},
		{name: "повтор имени теста", modify: func(r *Report) { r.Results[1].Test = r.Results[0].Test }, wantFields: []string{"results[1].test"}},
		{name: "неизвестный статус", modify: func(r *Report) { r.Results[0].Status = "broken" }, wantFields: []string{"results[0].status"}},
		{name: "пустой статус", modify: func(r *Report) { r.Results[1].Status = "" }, wantFields: []string{"results[1].status"}},
		{name: "отрицательная длительность", modify: func(r *Report) { r.Results[0].DurationMs = ptr(-1) }, wantFields: []string{"results[0].duration_ms"}},

		{name: "собираются все ошибки сразу", modify: func(r *Report) {
			r.Project, r.BuildNumber = "", 0
			r.Results[0].Status = "oops"
			r.Results[1].DurationMs = ptr(-10)
		}, wantFields: []string{"project", "build_number", "results[0].status", "results[1].duration_ms"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := validReport()
			tt.modify(&r)

			err := r.Validate()
			if len(tt.wantFields) == 0 {
				if err != nil {
					t.Fatalf("ожидался корректный отчёт, получено %+v", err)
				}
				return
			}

			var ve *ValidationError
			if !errors.As(err, &ve) || !errors.Is(err, ErrValidation) {
				t.Fatalf("ожидалась ValidationError, получено %v", err)
			}
			var got []string
			for _, f := range ve.Fields {
				got = append(got, f.Field)
				if f.Message == "" {
					t.Errorf("поле %s: пустое сообщение", f.Field)
				}
			}
			if strings.Join(got, ",") != strings.Join(tt.wantFields, ",") {
				t.Errorf("ошибки по полям %v, want %v", got, tt.wantFields)
			}
		})
	}
}

func TestNormalizedTruncatesLongErrors(t *testing.T) {
	r := validReport()
	r.Results[0].Error = strings.Repeat("ж", MaxErrorLen+500)
	r.Results[1].Error = "коротко"

	n := r.Normalized()

	got := n.Results[0].Error
	if l := utf8.RuneCountInString(got); l != MaxErrorLen {
		t.Errorf("длина после обрезки %d, want %d", l, MaxErrorLen)
	}
	if !utf8.ValidString(got) {
		t.Error("обрезка испортила UTF-8")
	}
	if !strings.Contains(got, "обрезано, исходная длина 10500") {
		t.Errorf("нет пометки об обрезке: …%s", got[len(got)-80:])
	}
	if n.Results[1].Error != "коротко" {
		t.Error("короткое сообщение изменилось")
	}
	if utf8.RuneCountInString(r.Results[0].Error) != MaxErrorLen+500 {
		t.Error("Normalized изменил исходный отчёт")
	}
}

func TestNormalizedKeepsExactLimit(t *testing.T) {
	r := validReport()
	r.Results[0].Error = strings.Repeat("a", MaxErrorLen)
	if got := r.Normalized().Results[0].Error; got != r.Results[0].Error {
		t.Error("сообщение ровно на границе не должно обрезаться")
	}
}

func TestNormalizedRemovesNUL(t *testing.T) {
	r := validReport()
	r.Results[0].Error = "a\x00b\x00"

	if got := r.Normalized().Results[0].Error; got != "ab" {
		t.Errorf("после нормализации %q", got)
	}
	if r.Results[0].Error != "a\x00b\x00" {
		t.Error("Normalized изменил исходный отчёт")
	}
}
