package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"grates/internal/emulator"
)

// fakeGRATES запоминает принятые прогоны и, как настоящий сервис,
// отвечает 409 на повторный отчёт.
type fakeGRATES struct {
	mu   sync.Mutex
	runs map[string]int64
	// reject — ответить 400 на отчёт с этой платформы.
	reject string
}

func (f *fakeGRATES) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var rep emulator.Report
	if err := json.NewDecoder(r.Body).Decode(&rep); err != nil || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if rep.Platform == f.reject {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"code":"validation_failed","message":"Отчёт не прошёл проверку"}}`)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	key := fmt.Sprintf("%d/%s/%s", rep.BuildNumber, rep.Platform, rep.Config)
	if id, ok := f.runs[key]; ok {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprintf(w, `{"error":{"code":"run_already_exists","message":"уже есть"},"run_id":%d}`, id)
		return
	}
	id := int64(len(f.runs) + 1)
	f.runs[key] = id
	w.WriteHeader(http.StatusCreated)
	fmt.Fprintf(w, `{"run_id":%d,"build_id":1,"verdict":"green"}`, id)
}

func TestRunSendsAllAndRepeatIsSafe(t *testing.T) {
	srv := httptest.NewServer(&fakeGRATES{runs: map[string]int64{}})
	defer srv.Close()
	args := []string{"-url", srv.URL, "-builds", "3", "-platforms", "PC, Switch"}

	var out bytes.Buffer
	if err := run(context.Background(), args, &out); err != nil {
		t.Fatalf("первый запуск: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "принято: 6 · уже были: 0") {
		t.Errorf("итог первого запуска:\n%s", out.String())
	}

	out.Reset()
	if err := run(context.Background(), args, &out); err != nil {
		t.Fatalf("повторный запуск должен быть успешным: %v", err)
	}
	if !strings.Contains(out.String(), "принято: 0 · уже были: 6") {
		t.Errorf("итог повторного запуска:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "#3    Switch      409") {
		t.Errorf("нет строки по отчёту:\n%s", out.String())
	}
}

func TestRunReportsRejected(t *testing.T) {
	srv := httptest.NewServer(&fakeGRATES{runs: map[string]int64{}, reject: "PS5"})
	defer srv.Close()

	var out bytes.Buffer
	err := run(context.Background(), []string{"-url", srv.URL, "-builds", "1", "-platforms", "PC,PS5"}, &out)

	if err == nil {
		t.Fatal("ожидалась ошибка: один отчёт отклонён")
	}
	if !strings.Contains(out.String(), "400  ошибка validation_failed") {
		t.Errorf("вывод:\n%s", out.String())
	}
}

func TestRunServiceUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	err := run(context.Background(), []string{"-url", url, "-builds", "1"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "отправка отчёта") {
		t.Errorf("ожидалась ошибка отправки, получено %v", err)
	}
}

func TestParseFlagsErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-builds", "0"},
		{"-start", "-1"},
		{"-platforms", " , "},
		{"-unknown"},
	} {
		if _, err := parseFlags(args); err == nil {
			t.Errorf("parseFlags(%v): ожидалась ошибка", args)
		}
	}
}
