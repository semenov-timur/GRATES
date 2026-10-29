package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
	assets "grates/web"
)

type fakeLister struct {
	items []usecase.BuildOverview
	err   error
}

func (f fakeLister) Execute(context.Context) ([]usecase.BuildOverview, error) { return f.items, f.err }

func newMux(t *testing.T, l BuildsLister) *http.ServeMux {
	t.Helper()
	h, err := NewHandler(assets.Assets, l, time.UTC, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func get(mux http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestBuildsPage(t *testing.T) {
	mux := newMux(t, fakeLister{items: []usecase.BuildOverview{{
		Build: domain.Build{Number: 1235, Project: "SpaceRacer", Branch: "main",
			CreatedAt: time.Date(2026, 10, 28, 23, 42, 0, 0, time.UTC)},
		Platforms: []string{"PC", "PS5"},
		Summary:   domain.Summary{Total: 4, Passed: 2, Failed: 1, Skipped: 1},
		Verdict:   domain.VerdictRed,
	}}})

	rec := get(mux, "/builds")

	if rec.Code != http.StatusOK {
		t.Fatalf("код = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"#1235", "SpaceRacer", "PC, PS5", "2/4", "28.10.2026 23:42", "badge-red", "Красная", `aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Errorf("на странице нет %q", want)
		}
	}
}

func TestBuildsPageEscapesHTML(t *testing.T) {
	mux := newMux(t, fakeLister{items: []usecase.BuildOverview{{
		Build: domain.Build{Number: 1, Project: "<script>alert(1)</script>", Branch: "main"},
	}}})

	body := get(mux, "/builds").Body.String()

	if strings.Contains(body, "<script>alert(1)") {
		t.Error("пользовательские данные не экранированы")
	}
}

func TestBuildsPageEmptyAndError(t *testing.T) {
	if body := get(newMux(t, fakeLister{}), "/builds").Body.String(); !strings.Contains(body, "Сборок пока нет") {
		t.Error("нет сообщения о пустом списке")
	}
	if rec := get(newMux(t, fakeLister{err: errors.New("db down")}), "/builds"); rec.Code != http.StatusInternalServerError {
		t.Errorf("код при ошибке = %d", rec.Code)
	}
}

func TestRootRedirectAndStatic(t *testing.T) {
	mux := newMux(t, fakeLister{})

	rec := get(mux, "/")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/builds" {
		t.Errorf("/ → %d %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = get(mux, "/static/style.css")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("style.css → %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	if rec := get(mux, "/unknown"); rec.Code != http.StatusNotFound {
		t.Errorf("/unknown → %d", rec.Code)
	}
}
