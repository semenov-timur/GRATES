package domain

import (
	"errors"
	"fmt"
	"testing"
)

func TestSummarize(t *testing.T) {
	tests := []struct {
		name    string
		results []TestResult
		want    Summary
	}{
		{name: "пустой прогон", want: Summary{}},
		{
			name: "все статусы",
			results: []TestResult{
				{Test: "a", Status: StatusPassed},
				{Test: "b", Status: StatusFailed},
				{Test: "c", Status: StatusPassed},
				{Test: "d", Status: StatusSkipped},
			},
			want: Summary{Total: 4, Passed: 2, Failed: 1, Skipped: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Summarize(tt.results); got != tt.want {
				t.Errorf("Summarize() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRunExistsError(t *testing.T) {
	err := fmt.Errorf("сохранение: %w", &RunExistsError{RunID: 42})

	if !errors.Is(err, ErrRunExists) {
		t.Error("errors.Is(err, ErrRunExists) = false")
	}
	var re *RunExistsError
	if !errors.As(err, &re) || re.RunID != 42 {
		t.Errorf("errors.As: получено %+v", re)
	}
}
