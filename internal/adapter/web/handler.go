// Package web — HTML-страницы сервиса: обработчики и view-модели
// (презентеры), которые превращают результаты сценариев в данные для шаблонов.
package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
)

// Сценарии, которые нужны страницам. Интерфейсы объявлены здесь,
// у потребителя, чтобы обработчики тестировались с заглушками.
type (
	// BuildsLister — список сборок.
	BuildsLister interface {
		Execute(ctx context.Context, q usecase.BuildsQuery) (usecase.BuildsPage, error)
	}
	// BuildGetter — одна сборка.
	BuildGetter interface {
		Execute(ctx context.Context, id int64) (usecase.BuildDetails, error)
	}
	// RunGetter — один прогон.
	RunGetter interface {
		Execute(ctx context.Context, id int64, status domain.Status) (usecase.RunDetails, error)
	}
	// TestHistoryGetter — история теста.
	TestHistoryGetter interface {
		Execute(ctx context.Context, id int64) (usecase.TestHistory, error)
	}
	// MatrixGetter — матрица «тест × платформа».
	MatrixGetter interface {
		Execute(ctx context.Context, buildID int64, onlyDiff bool) (usecase.PlatformMatrix, error)
	}
	// FlakyLister — нестабильные тесты.
	FlakyLister interface {
		Execute(ctx context.Context) ([]usecase.FlakyTest, error)
	}
)

// UseCases — сценарии, которые веб-адаптер получает из точки сборки.
type UseCases struct {
	ListBuilds     BuildsLister
	GetBuild       BuildGetter
	GetRun         RunGetter
	GetTestHistory TestHistoryGetter
	ListFlaky      FlakyLister
	GetMatrix      MatrixGetter
}

// Handler обслуживает HTML-страницы и статику.
type Handler struct {
	uc     UseCases
	cfg    domain.AnalysisConfig
	pages  map[string]*template.Template
	static http.Handler
	loc    *time.Location
	log    *slog.Logger
}

// pageNames — страницы; каждая разбирается вместе с layout.html
// в отдельный набор шаблонов, чтобы блоки "content" не конфликтовали.
var pageNames = []string{"builds", "build", "matrix", "run", "test", "flaky", "error"}

// NewHandler разбирает шаблоны из assets (templates/*.html, static/*).
// Ошибка в шаблоне обнаруживается при старте сервиса, а не на запросе.
// loc — часовой пояс, в котором показываются даты; cfg — пороги анализа,
// которые страница нестабильных тестов объясняет пользователю.
func NewHandler(assets fs.FS, uc UseCases, cfg domain.AnalysisConfig, loc *time.Location, log *slog.Logger) (*Handler, error) {
	pages := make(map[string]*template.Template, len(pageNames))
	for _, name := range pageNames {
		t, err := template.ParseFS(assets, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("шаблон %s: %w", name, err)
		}
		pages[name] = t
	}

	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, fmt.Errorf("статика: %w", err)
	}

	return &Handler{
		uc:     uc,
		cfg:    cfg,
		pages:  pages,
		static: http.StripPrefix("/static/", http.FileServerFS(static)),
		loc:    loc,
		log:    log,
	}, nil
}

// Register регистрирует маршруты страниц в роутере.
func (h *Handler) Register(mux *http.ServeMux) {
	// {$} — только сам корень "/", а не «всё, что не совпало с другими путями».
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/builds", http.StatusFound)
	})
	mux.HandleFunc("GET /builds", h.builds)
	mux.HandleFunc("GET /builds/{id}", h.build)
	mux.HandleFunc("GET /builds/{id}/matrix", h.matrix)
	mux.HandleFunc("GET /runs/{id}", h.run)
	mux.HandleFunc("GET /tests/{id}", h.test)
	mux.HandleFunc("GET /flaky", h.flaky)
	mux.Handle("GET /static/", h.static)
	// "/" совпадает с любым путём, для которого нет более точного маршрута, —
	// так неизвестные адреса получают свою страницу 404, а не текст net/http.
	mux.HandleFunc("/", h.notFound)
}

func (h *Handler) builds(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := usecase.BuildFilter{Project: q.Get("project"), Branch: q.Get("branch")}
	page, _ := strconv.Atoi(q.Get("page")) // некорректный номер → 0 → первая страница

	res, err := h.uc.ListBuilds.Execute(r.Context(), usecase.BuildsQuery{Filter: filter, Page: page})
	if err != nil {
		h.fail(w, err)
		return
	}
	h.render(w, http.StatusOK, "builds", newBuildsPage(res, filter, h.loc))
}

func (h *Handler) build(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.notFound(w, r)
		return
	}
	res, err := h.uc.GetBuild.Execute(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.render(w, http.StatusOK, "build", newBuildPage(res, h.loc))
}

func (h *Handler) matrix(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.notFound(w, r)
		return
	}
	res, err := h.uc.GetMatrix.Execute(r.Context(), id, r.URL.Query().Get("only") == "diff")
	if err != nil {
		h.fail(w, err)
		return
	}
	h.render(w, http.StatusOK, "matrix", newMatrixPage(res))
}

func (h *Handler) run(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.notFound(w, r)
		return
	}
	res, err := h.uc.GetRun.Execute(r.Context(), id, domain.Status(r.URL.Query().Get("status")))
	if err != nil {
		h.fail(w, err)
		return
	}
	h.render(w, http.StatusOK, "run", newRunPage(res, h.loc))
}

func (h *Handler) test(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		h.notFound(w, r)
		return
	}
	res, err := h.uc.GetTestHistory.Execute(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	h.render(w, http.StatusOK, "test", newTestPage(res))
}

func (h *Handler) flaky(w http.ResponseWriter, r *http.Request) {
	res, err := h.uc.ListFlaky.Execute(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	h.render(w, http.StatusOK, "flaky", newFlakyPage(res, h.cfg))
}

// pathID читает {id} из пути. Нечисловой id — такой страницы просто нет.
func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func (h *Handler) notFound(w http.ResponseWriter, _ *http.Request) {
	h.renderError(w, http.StatusNotFound, "Такой страницы нет. Возможно, сборка или тест были удалены, или в адресе опечатка.")
}

// fail показывает 404 для отсутствующей записи и 500 для всего остального.
func (h *Handler) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, domain.ErrNotFound) {
		h.notFound(w, nil)
		return
	}
	h.log.Error("веб-страница", "err", err)
	h.renderError(w, http.StatusInternalServerError, "Не удалось загрузить страницу. Попробуйте обновить её чуть позже.")
}

func (h *Handler) renderError(w http.ResponseWriter, code int, msg string) {
	title := "Страница не найдена"
	if code != http.StatusNotFound {
		title = "Ошибка сервера"
	}
	h.render(w, code, "error", errorPage{layout: layout{Title: title}, Code: code, Message: msg})
}

// render сначала выполняет шаблон в буфер: если в нём ошибка, клиент
// получит страницу 500, а не обрывок HTML с кодом 200.
func (h *Handler) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := h.pages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		h.log.Error("шаблон", "page", name, "err", err)
		// Здесь нельзя звать renderError: если сломан сам layout, получится рекурсия.
		http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
