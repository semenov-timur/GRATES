package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"grates/internal/domain"
	"grates/internal/usecase"
)

// meta — обязательные параметры запроса; в формате JUnit этих сведений нет.
const meta = "?project=SpaceRacer&branch=main&build_number=7&platform=PS5&config=Development"

// postXML отправляет XML. Тело ограничено как в боевом роутере, см. request.
func postXML(t *testing.T, ing ReportIngester, query, body string, limit int64) *httptest.ResponseRecorder {
	t.Helper()
	return requestTo(t, ing, "application/xml", "/api/v1/reports"+query, body, limit)
}

func wrap(cases string) string {
	return "<testsuites><testsuite>" + cases + "</testsuite></testsuites>"
}

func TestJUnitSameReportAsJSON(t *testing.T) {
	// Один и тот же прогон в двух форматах должен дать один и тот же
	// domain.Report: после адаптера сервис не знает, откуда пришли данные.
	xmlBody, err := os.ReadFile("../../../docs/examples/junit.xml")
	if err != nil {
		t.Fatal(err)
	}
	const jsonBody = `{"project":"SpaceRacer","branch":"main","build_number":7,"platform":"PS5","config":"Development",
	  "started_at":"2026-10-28T23:10:00Z","finished_at":"2026-10-28T23:42:00Z",
	  "results":[
	    {"test":"Boot.MainMenuOpens","status":"passed","duration_ms":4200},
	    {"test":"Level1.PlayerCanFinish","status":"failed","duration_ms":61000,
	     "error":"Timeout: игрок не дошёл до финиша за 60 секунд"},
	    {"test":"Save.LoadAfterSave","status":"passed","duration_ms":8300},
	    {"test":"Shop.BuyItem","status":"skipped"}]}`

	fromJSON, fromXML := &fakeIngester{}, &fakeIngester{}
	if rec := post(t, fromJSON, jsonBody); rec.Code != http.StatusCreated {
		t.Fatalf("JSON: %d %s", rec.Code, rec.Body)
	}
	q := meta + "&started_at=2026-10-28T23:10:00Z&finished_at=2026-10-28T23:42:00Z"
	if rec := postXML(t, fromXML, q, string(xmlBody), 1<<20); rec.Code != http.StatusCreated {
		t.Fatalf("XML: %d %s", rec.Code, rec.Body)
	}

	if !reflect.DeepEqual(fromJSON.got, fromXML.got) {
		t.Errorf("отчёты различаются:\nJSON %+v\nXML  %+v", fromJSON.got, fromXML.got)
	}
}

func TestJUnitMapping(t *testing.T) {
	ms := func(v int) *int { return &v }
	tests := []struct {
		name string
		body string
		want []domain.TestResult
	}{
		{"корень testsuite", `<testsuite><testcase classname="Boot" name="Menu"/></testsuite>`,
			[]domain.TestResult{{Test: "Boot.Menu", Status: domain.StatusPassed}}},
		{"вложенные наборы в порядке документа", `<testsuites><testsuite>
			<testcase name="A"/><testsuite><testcase name="B"/></testsuite><testcase name="C"/>
			</testsuite><testsuite><testcase name="D"/></testsuite></testsuites>`,
			[]domain.TestResult{
				{Test: "A", Status: domain.StatusPassed}, {Test: "C", Status: domain.StatusPassed},
				{Test: "B", Status: domain.StatusPassed}, {Test: "D", Status: domain.StatusPassed},
			}},
		{"имя уже содержит classname — не дублируется", wrap(`<testcase classname="Boot" name="Boot.Menu"/>`),
			[]domain.TestResult{{Test: "Boot.Menu", Status: domain.StatusPassed}}},
		{"секунды в миллисекунды с округлением", wrap(`<testcase name="T" time="1.2345"/>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusPassed, DurationMs: ms(1235)}}},
		{"нулевая длительность — не то же, что её нет", wrap(`<testcase name="T" time="0"/>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusPassed, DurationMs: ms(0)}}},
		{"failure с message и текстом", wrap(`<testcase name="T"><failure message="коротко" type="E">длинный стек</failure></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "коротко\nдлинный стек"}}},
		{"message входит в текст — не повторяется", wrap(`<testcase name="T"><failure message="Oops">Oops at line 5</failure></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "Oops at line 5"}}},
		{"только type", wrap(`<testcase name="T"><failure type="AssertionError"/></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "AssertionError"}}},
		{"error считается падением", wrap(`<testcase name="T"><error message="Crash"/></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "Crash"}}},
		{"несколько падений", wrap(`<testcase name="T"><failure message="F1"/><failure message="F2"/><error message="E1"/></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "F1\nF2\nE1"}}},
		{"CDATA и спецсимволы", wrap(`<testcase name="T"><failure><![CDATA[a < b && <tag>]]></failure></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "a < b && <tag>"}}},
		{"skipped", wrap(`<testcase name="T" time="0.5"><skipped message="выключен"/></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusSkipped, DurationMs: ms(500)}}},
		{"падение важнее skipped", wrap(`<testcase name="T"><skipped/><failure message="F"/></testcase>`),
			[]domain.TestResult{{Test: "T", Status: domain.StatusFailed, Error: "F"}}},
		{"лишние элементы и атрибуты игнорируются", `<testsuites tests="1" foo="bar"><testsuite hostname="ci-7">
			<properties><property name="a" value="b"/></properties>
			<testcase name="T" assertions="3" file="t.go" line="5"><system-out>лог</system-out></testcase>
			<system-err>лог</system-err></testsuite></testsuites>`,
			[]domain.TestResult{{Test: "T", Status: domain.StatusPassed}}},
		{"объявление UTF-8 и кириллица", `<?xml version="1.0" encoding="UTF-8"?>` + wrap(`<testcase name="Меню.Открывается"/>`),
			[]domain.TestResult{{Test: "Меню.Открывается", Status: domain.StatusPassed}}},
		{"комментарий после корня", wrap(`<testcase name="T"/>`) + "\n<!-- конец -->\n",
			[]domain.TestResult{{Test: "T", Status: domain.StatusPassed}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ing := &fakeIngester{}
			rec := postXML(t, ing, meta, tt.body, 1<<20)
			if rec.Code != http.StatusCreated {
				t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
			}
			if !reflect.DeepEqual(ing.got.Results, tt.want) {
				t.Errorf("результаты\n %+v\nwant\n %+v", ing.got.Results, tt.want)
			}
		})
	}
}

func TestJUnitMetaFromQuery(t *testing.T) {
	ing := &fakeIngester{}
	q := meta + "&started_at=2026-10-28T23:10:00Z"
	if rec := postXML(t, ing, q, wrap(`<testcase name="T"/>`), 1<<20); rec.Code != http.StatusCreated {
		t.Fatalf("код = %d", rec.Code)
	}
	g := ing.got
	if g.Project != "SpaceRacer" || g.Branch != "main" || g.BuildNumber != 7 || g.Platform != "PS5" || g.Config != "Development" {
		t.Errorf("сведения о сборке: %+v", g)
	}
	if want := time.Date(2026, 10, 28, 23, 10, 0, 0, time.UTC); g.StartedAt == nil || !g.StartedAt.Equal(want) || g.FinishedAt != nil {
		t.Errorf("время: %v / %v", g.StartedAt, g.FinishedAt)
	}
}

// validating — настоящая проверка домена вместо заглушки.
type validating struct{}

func (validating) Execute(_ context.Context, rep domain.Report) (usecase.IngestResult, error) {
	return usecase.IngestResult{}, rep.Validate()
}

func TestJUnitValidationErrors(t *testing.T) {
	tests := []struct {
		name  string
		query string
		body  string
		want  []string
	}{
		{"нет параметров запроса", "", wrap(`<testcase name="T"/>`),
			[]string{"project", "branch", "platform", "config", "build_number"}},
		{"нечисловой номер сборки", strings.Replace(meta, "=7", "=abc", 1), wrap(`<testcase name="T"/>`),
			[]string{"build_number"}},
		{"неверное время и другие ошибки — все сразу", "?started_at=вчера&project=SpaceRacer", wrap(`<testcase name="T"/>`),
			[]string{"started_at", "branch", "platform", "config", "build_number"}},
		{"неизвестные параметры — в постоянном порядке", meta + "&zzz=1&buildnumber=7&aaa=2", wrap(`<testcase name="T"/>`),
			[]string{"aaa", "buildnumber", "zzz"}},
		{"нет тестов", meta, `<testsuites/>`, []string{"results"}},
		{"пустое имя теста с classname", meta, wrap(`<testcase classname="Boot" name=""/>`), []string{"results[0].test"}},
		{"повтор теста", meta, wrap(`<testcase name="T"/><testcase name="T"/>`), []string{"results[1].test"}},
		{"отрицательная длительность", meta, wrap(`<testcase name="T" time="-1"/>`), []string{"results[0].duration_ms"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postXML(t, validating{}, tt.query, tt.body, 1<<20)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
			}
			resp := decodeError(t, rec)
			var got []string
			for _, d := range resp.Error.Details {
				got = append(got, d.Field)
			}
			if resp.Error.Code != "validation_failed" || !slices.Equal(got, tt.want) {
				t.Errorf("код %s, поля %v, want %v", resp.Error.Code, got, tt.want)
			}
		})
	}
}

func TestJUnitInvalidXML(t *testing.T) {
	deep := strings.Repeat("<testsuite>", 20000) + strings.Repeat("</testsuite>", 20000)
	tests := []struct {
		name        string
		body        string
		wantMessage string
	}{
		{"пустое тело", "", "пустое"},
		{"только пробелы", "  \n", "пустое"},
		{"не XML", "это не xml", "пустое"},
		{"JSON вместо XML", `{"project":"x"}`, "пустое"},
		{"оборванный документ", `<testsuites><testsuite>`, "Синтаксическая ошибка"},
		{"несогласованные теги", `<testsuites></testsuite>`, "Синтаксическая ошибка"},
		{"чужой корень", `<report/>`, "Корневой элемент"},
		{"второй корень", `<testsuites/><testsuites/>`, "лишние данные"},
		{"текст после корня", `<testsuites/>мусор`, "лишние данные"},
		{"чужая кодировка", `<?xml version="1.0" encoding="ISO-8859-1"?><testsuites/>`, "UTF-8"},
		{"time не число", wrap(`<testcase name="T" time="abc"/>`), "атрибут time"},
		{"time с запятой", wrap(`<testcase name="T" time="1,5"/>`), "атрибут time"},
		{"time NaN", wrap(`<testcase name="T" time="NaN"/>`), "атрибут time"},
		{"time бесконечность", wrap(`<testcase name="T" time="Inf"/>`), "атрибут time"},
		{"time огромное", wrap(`<testcase name="T" time="1e300"/>`), "атрибут time"},
		{"time больше предела БД", wrap(`<testcase name="T" time="2147484"/>`), "атрибут time"},
		{"внешняя сущность (XXE)", `<!DOCTYPE t [<!ENTITY xxe SYSTEM "file:///etc/passwd">]>` +
			wrap(`<testcase name="T"><failure>&xxe;</failure></testcase>`), "Синтаксическая ошибка"},
		{"раздувание сущностями", `<!DOCTYPE t [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;&a;&a;">]>` +
			wrap(`<testcase name="T"><failure>&b;</failure></testcase>`), "Синтаксическая ошибка"},
		{"слишком глубокая вложенность", deep, "XML"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ing := &fakeIngester{}
			rec := postXML(t, ing, meta, tt.body, 1<<20)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
			}
			resp := decodeError(t, rec)
			if resp.Error.Code != "invalid_xml" || !strings.Contains(resp.Error.Message, tt.wantMessage) {
				t.Errorf("ответ %+v, ожидалось сообщение с %q", resp.Error, tt.wantMessage)
			}
			if ing.called {
				t.Error("сценарий вызван для некорректного XML")
			}
			if strings.Contains(rec.Body.String(), "root:") {
				t.Error("содержимое внешнего файла попало в ответ")
			}
		})
	}
}

func TestJUnitTooLarge(t *testing.T) {
	big := wrap(`<testcase name="T"/>`)
	for name, body := range map[string]string{
		"внутри корня": big + strings.Repeat(" ", 200),
		"после корня":  `<testsuites/>` + strings.Repeat(" ", 200),
	} {
		t.Run(name, func(t *testing.T) {
			ing := &fakeIngester{}
			rec := postXML(t, ing, meta, body, 30)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("код = %d, тело %s", rec.Code, rec.Body)
			}
			var resp errorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Error.Code != "payload_too_large" {
				t.Errorf("ответ %s", rec.Body)
			}
			if ing.called {
				t.Error("сценарий вызван для слишком большого тела")
			}
		})
	}
}

func TestJUnitContentTypes(t *testing.T) {
	for _, ct := range []string{"application/xml", "text/xml", "application/xml; charset=utf-8", "TEXT/XML"} {
		t.Run(ct, func(t *testing.T) {
			rec := requestTo(t, &fakeIngester{}, ct, "/api/v1/reports"+meta, wrap(`<testcase name="T"/>`), 1<<20)
			if rec.Code != http.StatusCreated {
				t.Errorf("код = %d, тело %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestJUnitRunExists(t *testing.T) {
	// Ошибки сценария обрабатываются одинаково для всех форматов.
	rec := postXML(t, &fakeIngester{err: &domain.RunExistsError{RunID: 77}}, meta, wrap(`<testcase name="T"/>`), 1<<20)
	if resp := decodeError(t, rec); rec.Code != http.StatusConflict || resp.RunID != 77 {
		t.Errorf("код %d, ответ %+v", rec.Code, resp)
	}
}
