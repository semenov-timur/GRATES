package httpapi

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"grates/internal/domain"
)

// JUnit XML — формат, который выдают почти все инструменты запуска тестов.
// Типы ниже описывают только нужную часть формата: остальное (properties,
// system-out, счётчики в атрибутах) этот адаптер игнорирует, потому что
// файл создаёт чужая программа и набор её полей мы не контролируем.
type junitSuites struct {
	Suites []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	// Формат допускает вложенные наборы тестов.
	Suites []junitSuite `xml:"testsuite"`
	Cases  []junitCase  `xml:"testcase"`
}

type junitCase struct {
	Name      string `xml:"name,attr"`
	ClassName string `xml:"classname,attr"`
	// Time — длительность в секундах. Строка, а не float64: иначе ошибку
	// разбора нельзя было бы привязать к конкретному тесту.
	Time     string         `xml:"time,attr"`
	Failures []junitProblem `xml:"failure"`
	Errors   []junitProblem `xml:"error"`
	Skipped  *struct{}      `xml:"skipped"`
}

type junitProblem struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr"`
	Text    string `xml:",chardata"`
}

// errUnsupportedCharset возвращается, когда файл объявляет кодировку не UTF-8.
var errUnsupportedCharset = errors.New("unsupported charset")

// decodeJUnitReport собирает domain.Report из файла JUnit XML и параметров
// запроса: сведений о сборке, платформе и конфигурации в формате JUnit нет.
// Дальше отчёт идёт тем же путём, что и JSON, — поэтому все проверки и анализ
// остаются в домене и сценарии и здесь не дублируются.
func decodeJUnitReport(body io.Reader, query url.Values) (domain.Report, error) {
	results, err := parseJUnit(body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return domain.Report{}, err
		}
		return domain.Report{}, &badBodyError{code: "invalid_xml", message: describeXMLError(err)}
	}

	rep, queryErrors := reportFromQuery(query)
	rep.Results = results
	if len(queryErrors) > 0 {
		// Ошибки параметров добавляются к ошибкам проверки отчёта,
		// чтобы CI сразу получил полный список.
		var invalid *domain.ValidationError
		if errors.As(rep.Validate(), &invalid) {
			queryErrors = append(queryErrors, invalid.Fields...)
		}
		return domain.Report{}, &domain.ValidationError{Fields: queryErrors}
	}
	return rep, nil
}

// reportFromQuery читает из параметров запроса то, чего нет в JUnit XML.
// Имена те же, что у полей JSON-отчёта. Неизвестный параметр — ошибка по той
// же причине, что и неизвестное поле JSON: опечатка не должна молча терять данные.
func reportFromQuery(q url.Values) (domain.Report, []domain.FieldError) {
	var errs []domain.FieldError
	// Порядок обхода map случаен, а ответ должен быть одинаковым при каждом запросе.
	for _, name := range slices.Sorted(maps.Keys(q)) {
		switch name {
		case "project", "branch", "build_number", "platform", "config", "started_at", "finished_at":
		default:
			errs = append(errs, domain.FieldError{Field: name, Message: "неизвестный параметр запроса"})
		}
	}

	// Нечисловой номер даёт 0, и его отклонит общая проверка отчёта
	// с тем же сообщением, что и для JSON.
	build, _ := strconv.Atoi(q.Get("build_number"))
	rep := domain.Report{
		Project:     q.Get("project"),
		Branch:      q.Get("branch"),
		BuildNumber: build,
		Platform:    q.Get("platform"),
		Config:      q.Get("config"),
	}

	parseTime := func(field string) *time.Time {
		v := q.Get(field)
		if v == "" {
			return nil
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			errs = append(errs, domain.FieldError{Field: field, Message: "ожидается формат RFC 3339, например 2026-10-28T23:10:00Z"})
			return nil
		}
		return &t
	}
	rep.StartedAt = parseTime("started_at")
	rep.FinishedAt = parseTime("finished_at")
	return rep, errs
}

// parseJUnit разбирает документ. Корень — testsuites или, у некоторых
// инструментов, один testsuite.
func parseJUnit(body io.Reader) ([]domain.TestResult, error) {
	dec := xml.NewDecoder(body)
	dec.CharsetReader = func(string, io.Reader) (io.Reader, error) {
		return nil, errUnsupportedCharset
	}

	root, err := nextStartElement(dec)
	if err != nil {
		return nil, err
	}

	var suites []junitSuite
	switch root.Name.Local {
	case "testsuites":
		var doc junitSuites
		if err := dec.DecodeElement(&doc, &root); err != nil {
			return nil, err
		}
		suites = doc.Suites
	case "testsuite":
		var suite junitSuite
		if err := dec.DecodeElement(&suite, &root); err != nil {
			return nil, err
		}
		suites = []junitSuite{suite}
	default:
		return nil, &badBodyError{message: fmt.Sprintf("Корневой элемент должен быть testsuites или testsuite, а не %s", root.Name.Local)}
	}

	if err := expectDocumentEnd(dec); err != nil {
		return nil, err
	}

	var results []domain.TestResult
	if err := appendSuites(&results, suites); err != nil {
		return nil, err
	}
	return results, nil
}

func nextStartElement(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			return start, nil
		}
	}
}

// expectDocumentEnd запрещает данные после корневого элемента — как и для JSON.
func expectDocumentEnd(dec *xml.Decoder) error {
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.Comment, xml.ProcInst:
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return errTrailingData
			}
		default:
			return errTrailingData
		}
	}
}

// appendSuites обходит наборы в порядке документа, поэтому индекс в ошибке
// проверки (results[3].test) совпадает с порядком тестов в файле.
func appendSuites(results *[]domain.TestResult, suites []junitSuite) error {
	for _, s := range suites {
		for _, c := range s.Cases {
			r, err := c.toResult()
			if err != nil {
				return err
			}
			*results = append(*results, r)
		}
		if err := appendSuites(results, s.Suites); err != nil {
			return err
		}
	}
	return nil
}

func (c junitCase) toResult() (domain.TestResult, error) {
	name := c.testName()
	duration, err := parseJUnitTime(c.Time)
	if err != nil {
		return domain.TestResult{}, &badBodyError{message: fmt.Sprintf(
			"Тест %q: атрибут time должен быть длительностью в секундах, например 4.2, получено %q", name, c.Time)}
	}

	res := domain.TestResult{Test: name, Status: domain.StatusPassed, DurationMs: duration}
	switch {
	// failure — не прошла проверка, error — непредвиденный сбой. Для вердикта
	// разницы нет: тест не прошёл. Падение важнее пометки skipped, если есть обе.
	case len(c.Failures)+len(c.Errors) > 0:
		res.Status = domain.StatusFailed
		res.Error = problemsText(slices.Concat(c.Failures, c.Errors))
	case c.Skipped != nil:
		res.Status = domain.StatusSkipped
	}
	return res, nil
}

// testName собирает имя в привычном для сервиса виде Группа.Тест.
// Пустое имя остаётся пустым, чтобы его отклонила общая проверка отчёта.
func (c junitCase) testName() string {
	name, class := strings.TrimSpace(c.Name), strings.TrimSpace(c.ClassName)
	if name == "" || class == "" || strings.HasPrefix(name, class+".") {
		return name
	}
	return class + "." + name
}

// parseJUnitTime переводит секунды в миллисекунды. Атрибут необязателен.
// ParseFloat принимает и "NaN", и "Inf", а огромное значение нельзя безопасно
// привести к int. Отрицательное значение пропускается: его отклонит общая проверка.
func parseJUnitTime(s string) (*int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	sec, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, err
	}
	ms := math.Round(sec * 1000)
	if math.IsNaN(ms) || math.Abs(ms) > domain.MaxDurationMs {
		return nil, errors.New("вне допустимого диапазона")
	}
	v := int(ms)
	return &v, nil
}

// problemsText собирает текст ошибки. Часто message — первая строка
// того же стека, что и в теле элемента; повторять её незачем.
func problemsText(problems []junitProblem) string {
	parts := make([]string, 0, len(problems))
	for _, p := range problems {
		message, text := strings.TrimSpace(p.Message), strings.TrimSpace(p.Text)
		switch {
		case message != "" && text != "" && !strings.Contains(text, message):
			parts = append(parts, message+"\n"+text)
		case text != "":
			parts = append(parts, text)
		case message != "":
			parts = append(parts, message)
		default:
			parts = append(parts, strings.TrimSpace(p.Type))
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// describeXMLError превращает ошибку encoding/xml в понятное сообщение.
func describeXMLError(err error) string {
	var (
		syntaxErr *xml.SyntaxError
		bad       *badBodyError
	)
	switch {
	case errors.As(err, &bad):
		return bad.message
	case errors.Is(err, io.EOF):
		return "Тело запроса пустое или не содержит XML-документа"
	case errors.Is(err, errUnsupportedCharset):
		return "Поддерживается только кодировка UTF-8"
	case errors.Is(err, errTrailingData):
		return "После корневого элемента есть лишние данные"
	case errors.As(err, &syntaxErr):
		return fmt.Sprintf("Синтаксическая ошибка XML в строке %d: %s", syntaxErr.Line, syntaxErr.Msg)
	default:
		return "Некорректный XML: " + err.Error()
	}
}
