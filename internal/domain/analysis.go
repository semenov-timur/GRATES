package domain

import "slices"

// Classification — что означает результат теста с учётом его истории.
type Classification string

// Возможные классификации результата.
const (
	ClassStable       Classification = "stable"
	ClassRegression   Classification = "regression"
	ClassStillFailing Classification = "still_failing"
	ClassFixed        Classification = "fixed"
	ClassFlaky        Classification = "flaky"
	ClassSkipped      Classification = "skipped"
)

// AnalysisConfig — пороги анализа истории.
type AnalysisConfig struct {
	// HistoryWindow — сколько предыдущих результатов учитывать.
	HistoryWindow int
	// FlakyMinRuns — минимум результатов (с текущим), чтобы судить о нестабильности.
	FlakyMinRuns int
	// FlakyMinFlips — минимум переключений passed↔failed для признания flaky.
	FlakyMinFlips int
}

// DefaultAnalysisConfig — пороги по умолчанию.
func DefaultAnalysisConfig() AnalysisConfig {
	return AnalysisConfig{HistoryWindow: 10, FlakyMinRuns: 5, FlakyMinFlips: 3}
}

// RunKey — ключ истории без имени теста: результаты одного теста
// сравниваются только в пределах проекта, ветки, платформы и конфигурации.
type RunKey struct {
	Project  string
	Branch   string
	Platform string
	Config   string
}

// Key возвращает ключ истории отчёта.
func (r Report) Key() RunKey {
	return RunKey{Project: r.Project, Branch: r.Branch, Platform: r.Platform, Config: r.Config}
}

// Flips считает переключения passed↔failed между соседними элементами
// последовательности. Пропуски (skipped) не считаются ни прохождением,
// ни падением и в сравнении не участвуют.
func Flips(seq []Status) int {
	flips := 0
	var prev Status
	for _, s := range seq {
		if s != StatusPassed && s != StatusFailed {
			continue
		}
		if prev != "" && s != prev {
			flips++
		}
		prev = s
	}
	return flips
}

// FlakyScore — доля переключений среди всех возможных: flips / (n − 1),
// где n — длина последовательности без пропусков. 0 — тест ведёт себя
// стабильно, 1 — меняет статус в каждой сборке.
func FlakyScore(seq []Status) float64 {
	n := len(passFailOnly(seq))
	if n < 2 {
		return 0
	}
	return float64(Flips(seq)) / float64(n-1)
}

// IsFlaky — выполнен ли признак нестабильности для последовательности
// «история + текущий результат».
func IsFlaky(seq []Status, cfg AnalysisConfig) bool {
	return len(passFailOnly(seq)) >= cfg.FlakyMinRuns && Flips(seq) >= cfg.FlakyMinFlips
}

// Classify определяет классификацию текущего результата cur по истории
// history (предыдущие статусы от старых к новым). Правила проверяются
// строго по порядку; первое сработавшее определяет результат.
func Classify(history []Status, cur Status, cfg AnalysisConfig) Classification {
	h := passFailOnly(history)

	if cur == StatusSkipped {
		return ClassSkipped
	}
	if IsFlaky(append(h, cur), cfg) {
		return ClassFlaky
	}

	lastPassed := len(h) == 0 || h[len(h)-1] == StatusPassed
	switch {
	case cur == StatusFailed && lastPassed:
		// Сюда же попадает новый тест, упавший при первом запуске.
		return ClassRegression
	case cur == StatusFailed:
		return ClassStillFailing
	case cur == StatusPassed && !lastPassed:
		return ClassFixed
	default:
		return ClassStable
	}
}

// ComputeRunVerdict — вердикт прогона по результатам и их классификациям
// (срезы одинаковой длины, i-й элемент относится к i-му результату).
// Зелёный — падений нет; жёлтый — падают только нестабильные тесты;
// красный — есть падение, которое нельзя списать на нестабильность.
func ComputeRunVerdict(results []TestResult, classes []Classification) Verdict {
	failed := false
	for i, r := range results {
		if r.Status != StatusFailed {
			continue
		}
		failed = true
		if classes[i] != ClassFlaky {
			return VerdictRed
		}
	}
	if failed {
		return VerdictYellow
	}
	return VerdictGreen
}

// verdictRank задаёт порядок «хуже — больше».
var verdictRank = map[Verdict]int{VerdictGreen: 0, VerdictYellow: 1, VerdictRed: 2}

// ComputeBuildVerdict — вердикт сборки: худший из вердиктов её прогонов.
// Сборка без прогонов считается зелёной.
func ComputeBuildVerdict(runs []Verdict) Verdict {
	worst := VerdictGreen
	for _, v := range runs {
		if verdictRank[v] > verdictRank[worst] {
			worst = v
		}
	}
	return worst
}

// Analyze классифицирует все результаты отчёта по истории и считает
// сводку и вердикт прогона. history — предыдущие статусы по имени теста
// от старых к новым; лишнее (пропуски, записи сверх окна) отбрасывается здесь,
// чтобы правило не зависело от того, насколько аккуратно их выбрало хранилище.
func Analyze(rep Report, history map[string][]Status, cfg AnalysisConfig) RunAnalysis {
	a := RunAnalysis{
		Summary:         Summarize(rep.Results),
		Classifications: make([]Classification, len(rep.Results)),
		Regressions:     []string{},
		StillFailing:    []string{},
		Fixed:           []string{},
		Flaky:           []string{},
	}

	for i, r := range rep.Results {
		h := passFailOnly(history[r.Test])
		if len(h) > cfg.HistoryWindow {
			h = h[len(h)-cfg.HistoryWindow:]
		}

		c := Classify(h, r.Status, cfg)
		a.Classifications[i] = c
		switch c {
		case ClassRegression:
			a.Regressions = append(a.Regressions, r.Test)
		case ClassStillFailing:
			a.StillFailing = append(a.StillFailing, r.Test)
		case ClassFixed:
			a.Fixed = append(a.Fixed, r.Test)
		case ClassFlaky:
			a.Flaky = append(a.Flaky, r.Test)
		}
	}

	a.Verdict = ComputeRunVerdict(rep.Results, a.Classifications)
	return a
}

// passFailOnly возвращает новую последовательность без пропусков.
// Копия нужна, чтобы append в Classify не испортил срез вызывающего.
func passFailOnly(seq []Status) []Status {
	return slices.DeleteFunc(slices.Clone(seq), func(s Status) bool {
		return s != StatusPassed && s != StatusFailed
	})
}

// PlatformsDiffer — различается ли результат теста между платформами
// (прогонами одной сборки): где-то прошёл, а где-то упал. Пропуски не
// считаются различием — тест, который на платформе намеренно не
// запускается (например, онлайн-функция на портативной консоли), не
// должен засорять список платформенных проблем.
func PlatformsDiffer(statuses []Status) bool {
	passed, failed := false, false
	for _, s := range statuses {
		switch s {
		case StatusPassed:
			passed = true
		case StatusFailed:
			failed = true
		}
	}
	return passed && failed
}
