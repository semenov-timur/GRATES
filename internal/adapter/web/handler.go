// Package web — HTML-страницы сервиса: обработчики и view-модели
// (презентеры), которые превращают результаты сценариев в данные для шаблонов.
package web

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"grates/internal/usecase"
)

// BuildsLister — сценарий списка сборок.
type BuildsLister interface {
	Execute(ctx context.Context) ([]usecase.BuildOverview, error)
}

// Handler обслуживает HTML-страницы и статику.
type Handler struct {
	listBuilds BuildsLister
	pages      map[string]*template.Template
	static     http.Handler
	loc        *time.Location
	log        *slog.Logger
}

// pageNames — страницы; каждая разбирается вместе с layout.html
// в отдельный набор шаблонов, чтобы блоки "content" не конфликтовали.
var pageNames = []string{"builds"}

// NewHandler разбирает шаблоны из assets (templates/*.html, static/*).
// Ошибка в шаблоне обнаруживается при старте сервиса, а не на запросе.
// loc — часовой пояс, в котором показываются даты.
func NewHandler(assets fs.FS, listBuilds BuildsLister, loc *time.Location, log *slog.Logger) (*Handler, error) {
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
		listBuilds: listBuilds,
		pages:      pages,
		static:     http.StripPrefix("/static/", http.FileServerFS(static)),
		loc:        loc,
		log:        log,
	}, nil
}

// Register регистрирует маршруты страниц в роутере.
func (h *Handler) Register(mux *http.ServeMux) {
	// {$} — только сам корень "/", а не «всё, что не совпало с другими путями».
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/builds", http.StatusFound)
	})
	mux.HandleFunc("GET /builds", h.builds)
	mux.Handle("GET /static/", h.static)
}

func (h *Handler) builds(w http.ResponseWriter, r *http.Request) {
	items, err := h.listBuilds.Execute(r.Context())
	if err != nil {
		h.serverError(w, err)
		return
	}
	h.render(w, "builds", newBuildsPage(items, h.loc))
}

// render сначала выполняет шаблон в буфер: если в нём ошибка, клиент
// получит страницу 500, а не обрывок HTML с кодом 200.
func (h *Handler) render(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := h.pages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		h.serverError(w, fmt.Errorf("шаблон %s: %w", name, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (h *Handler) serverError(w http.ResponseWriter, err error) {
	h.log.Error("веб-страница", "err", err)
	http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
}
