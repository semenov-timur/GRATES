package server

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecover(t *testing.T) {
	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, nil))
	h := Recover(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("что-то пошло не так")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("код = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "что-то пошло") {
		t.Error("текст паники попал клиенту")
	}
	if !strings.Contains(logBuf.String(), "что-то пошло не так") || !strings.Contains(logBuf.String(), "stack=") {
		t.Errorf("в журнале нет паники со стеком: %s", logBuf.String())
	}
}

func TestLogRequests(t *testing.T) {
	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, nil))
	h := LogRequests(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "12345")
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/x?a=1", nil))

	for _, want := range []string{"method=POST", "path=\"/x?a=1\"", "status=418", "bytes=5"} {
		if !strings.Contains(logBuf.String(), want) {
			t.Errorf("в журнале нет %s: %s", want, logBuf.String())
		}
	}
}

func TestLogRequestsImplicitOK(t *testing.T) {
	var logBuf bytes.Buffer
	h := LogRequests(slog.New(slog.NewTextHandler(&logBuf, nil)))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(logBuf.String(), "status=200") {
		t.Errorf("без явного WriteHeader код должен быть 200: %s", logBuf.String())
	}
}

func TestLimitBody(t *testing.T) {
	var readErr error
	h := LimitBody(10)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, readErr = io.ReadAll(r.Body)
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader("0123456789")))
	if readErr != nil {
		t.Errorf("тело ровно на границе: %v", readErr)
	}

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader("0123456789A")))
	var mbe *http.MaxBytesError
	if !errors.As(readErr, &mbe) {
		t.Errorf("ожидалась MaxBytesError, получено %v", readErr)
	}
}

func TestChainOrder(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { order = append(order, "h") }), mw("A"), mw("B"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Join(order, ",") != "A,B,h" {
		t.Errorf("порядок %v", order)
	}
}
