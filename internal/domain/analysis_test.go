package domain

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// seq превращает строку вида "PPF-" в статусы: P — passed, F — failed, S — skipped.
func seq(s string) []Status {
	out := make([]Status, 0, len(s))
	for _, ch := range s {
		switch ch {
		case 'P':
			out = append(out, StatusPassed)
		case 'F':
			out = append(out, StatusFailed)
		case 'S':
			out = append(out, StatusSkipped)
		}
	}
	return out
}

var cfg = DefaultAnalysisConfig() // окно 10, минимум 5 прогонов и 3 переключения

func TestClassify(t *testing.T) {
	tests := []struct {
		name    string
		history string
		cur     Status
		want    Classification
	}{
		// Правило 1: пропуск.
		{"1. пропуск без истории", "", StatusSkipped, ClassSkipped},
		{"1. пропуск важнее нестабильности", "PFPFPF", StatusSkipped, ClassSkipped},

		// Правило 2: нестабильность важнее всего остального.
		{"2. flaky при падении", "PFPF", StatusFailed, ClassFlaky},
		{"2. flaky при прохождении", "FPFP", StatusPassed, ClassFlaky},
		{"2. flaky вместо still_failing", "PFPFF", StatusFailed, ClassFlaky},

		// Правило 3: регрессия.
		{"3. новый тест упал при первом запуске", "", StatusFailed, ClassRegression},
		{"3. стабильно проходил и упал", "PPPPPPPPPP", StatusFailed, ClassRegression},
		{"3. последний в истории passed", "FFFFP", StatusFailed, ClassRegression},

		// Правило 4: продолжает падать.
		{"4. падает второй раз подряд", "PPPPF", StatusFailed, ClassStillFailing},
		{"4. падает давно", "FFFFFFFFFF", StatusFailed, ClassStillFailing},

		// Правило 5: исправлен.
		{"5. прошёл после падения", "PPPPF", StatusPassed, ClassFixed},
		{"5. прошёл после долгого падения", "PPFFFFF", StatusPassed, ClassFixed},

		// Правило 6: стабилен.
		{"6. проходит без истории", "", StatusPassed, ClassStable},
		{"6. проходит стабильно", "PPPPPPPPPP", StatusPassed, ClassStable},
		{"6. одна случайная поломка в прошлом", "PPFPPPP", StatusPassed, ClassStable},

		// Пропуски в истории не учитываются.
		{"skipped в истории отбрасываются", "PSSF", StatusPassed, ClassFixed},
		{"история из одних пропусков = пустая", "SSS", StatusFailed, ClassRegression},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(seq(tt.history), tt.cur, cfg); got != tt.want {
				t.Errorf("Classify(%s + %s) = %s, want %s", tt.history, tt.cur, got, tt.want)
			}
		})
	}
}

func TestClassifyThresholds(t *testing.T) {
	tests := []struct {
		name    string
		history string
		cur     Status
		cfg     AnalysisConfig
		want    Classification
	}{
		// FLAKY_MIN_RUNS = 5: len(H)+1 >= 5.
		{"4 прогона с 3 переключениями — мало данных", "PFP", StatusFailed, cfg, ClassRegression},
		{"ровно 5 прогонов и 3 переключения — flaky", "PPFP", StatusFailed, cfg, ClassFlaky},
		// FLAKY_MIN_FLIPS = 3.
		{"2 переключения — ещё не flaky", "PPPPF", StatusPassed, cfg, ClassFixed},
		{"ровно 3 переключения — flaky", "PPPFP", StatusFailed, cfg, ClassFlaky},
		// Пороги из конфигурации действительно используются.
		{"порог переключений 4", "PPPFP", StatusFailed, AnalysisConfig{HistoryWindow: 10, FlakyMinRuns: 5, FlakyMinFlips: 4}, ClassRegression},
		{"порог прогонов 3", "FP", StatusFailed, AnalysisConfig{HistoryWindow: 10, FlakyMinRuns: 3, FlakyMinFlips: 2}, ClassFlaky},
		// Пропуски не засчитываются в число прогонов.
		{"пропуски не добирают минимум прогонов", "PFSSP", StatusFailed, cfg, ClassRegression},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(seq(tt.history), tt.cur, tt.cfg); got != tt.want {
				t.Errorf("Classify(%s + %s) = %s, want %s", tt.history, tt.cur, got, tt.want)
			}
		})
	}
}

func TestFlipsAndScore(t *testing.T) {
	tests := []struct {
		seq       string
		flips     int
		wantScore float64
	}{
		{"", 0, 0},
		{"P", 0, 0},
		{"PPPP", 0, 0},
		{"PF", 1, 1},
		{"PFPF", 3, 1},
		{"PPPPF", 1, 0.25},
		{"PPFFPP", 2, 0.4},
		{"PSFSP", 2, 1}, // пропуски не разрывают последовательность
	}
	for _, tt := range tests {
		t.Run(tt.seq, func(t *testing.T) {
			s := seq(tt.seq)
			if got := Flips(s); got != tt.flips {
				t.Errorf("Flips(%s) = %d, want %d", tt.seq, got, tt.flips)
			}
			if got := FlakyScore(s); math.Abs(got-tt.wantScore) > 1e-9 {
				t.Errorf("FlakyScore(%s) = %v, want %v", tt.seq, got, tt.wantScore)
			}
		})
	}
}

func TestClassifyDoesNotModifyHistory(t *testing.T) {
	h := make([]Status, 3, 10) // запас ёмкости — append мог бы писать в чужой массив
	copy(h, seq("PPP"))
	backing := h[:4]
	backing[3] = StatusPassed

	Classify(h, StatusFailed, cfg)

	if backing[3] != StatusPassed {
		t.Error("Classify изменил массив, на который ссылается история")
	}
}

func TestComputeRunVerdict(t *testing.T) {
	r := func(s Status) TestResult { return TestResult{Status: s} }
	tests := []struct {
		name    string
		results []TestResult
		classes []Classification
		want    Verdict
	}{
		{"нет падений — зелёный",
			[]TestResult{r(StatusPassed), r(StatusSkipped)},
			[]Classification{ClassStable, ClassSkipped}, VerdictGreen},
		{"flaky прошёл — зелёный",
			[]TestResult{r(StatusPassed)}, []Classification{ClassFlaky}, VerdictGreen},
		{"все падения flaky — жёлтый",
			[]TestResult{r(StatusFailed), r(StatusPassed), r(StatusFailed)},
			[]Classification{ClassFlaky, ClassStable, ClassFlaky}, VerdictYellow},
		{"регрессия — красный",
			[]TestResult{r(StatusFailed), r(StatusPassed)},
			[]Classification{ClassRegression, ClassFixed}, VerdictRed},
		{"продолжает падать — красный",
			[]TestResult{r(StatusFailed)}, []Classification{ClassStillFailing}, VerdictRed},
		{"flaky и регрессия — красный",
			[]TestResult{r(StatusFailed), r(StatusFailed)},
			[]Classification{ClassFlaky, ClassRegression}, VerdictRed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ComputeRunVerdict(tt.results, tt.classes); got != tt.want {
				t.Errorf("= %s, want %s", got, tt.want)
			}
		})
	}
}

func TestComputeBuildVerdict(t *testing.T) {
	tests := []struct {
		runs []Verdict
		want Verdict
	}{
		{nil, VerdictGreen},
		{[]Verdict{VerdictGreen, VerdictGreen}, VerdictGreen},
		{[]Verdict{VerdictGreen, VerdictYellow, VerdictGreen}, VerdictYellow},
		{[]Verdict{VerdictYellow, VerdictRed, VerdictGreen}, VerdictRed},
		{[]Verdict{VerdictRed}, VerdictRed},
	}
	for _, tt := range tests {
		if got := ComputeBuildVerdict(tt.runs); got != tt.want {
			t.Errorf("ComputeBuildVerdict(%v) = %s, want %s", tt.runs, got, tt.want)
		}
	}
}

func TestAnalyze(t *testing.T) {
	rep := Report{Results: []TestResult{
		{Test: "Boss", Status: StatusFailed},
		{Test: "Match", Status: StatusFailed},
		{Test: "Shop", Status: StatusPassed},
		{Test: "Board", Status: StatusSkipped},
		{Test: "New", Status: StatusPassed},
	}}
	history := map[string][]Status{
		"Boss":  seq("PPPPPPPPPP"),
		"Match": seq("PFPPFPFPPF"),
		"Shop":  seq("PPPPPFFFF"),
		// Окно 10: старые падения за его пределами не должны влиять.
		"Board": seq("FPFPFPPPPPPPPPPPP"),
	}

	a := Analyze(rep, history, cfg)

	wantClasses := []Classification{ClassRegression, ClassFlaky, ClassFixed, ClassSkipped, ClassStable}
	if !slices.Equal(a.Classifications, wantClasses) {
		t.Errorf("классификации %v, want %v", a.Classifications, wantClasses)
	}
	if a.Verdict != VerdictRed {
		t.Errorf("вердикт %s: регрессия Boss должна делать прогон красным", a.Verdict)
	}
	if a.Summary != (Summary{Total: 5, Passed: 2, Failed: 2, Skipped: 1}) {
		t.Errorf("сводка %+v", a.Summary)
	}
	got := strings.Join([]string{
		strings.Join(a.Regressions, ","), strings.Join(a.Flaky, ","),
		strings.Join(a.StillFailing, ","), strings.Join(a.Fixed, ","),
	}, "|")
	if got != "Boss|Match||Shop" {
		t.Errorf("списки: %s", got)
	}
	if a.StillFailing == nil {
		t.Error("пустой список должен быть [], а не nil — в JSON это [] вместо null")
	}
}

func TestAnalyzeHistoryWindow(t *testing.T) {
	// 6 последних прогонов стабильны, нестабильность была раньше.
	h := map[string][]Status{"T": seq("PFPFPFPPPPPP")}
	rep := Report{Results: []TestResult{{Test: "T", Status: StatusPassed}}}

	if c := Analyze(rep, h, AnalysisConfig{HistoryWindow: 6, FlakyMinRuns: 5, FlakyMinFlips: 3}).Classifications[0]; c != ClassStable {
		t.Errorf("окно 6: %s, want stable", c)
	}
	if c := Analyze(rep, h, AnalysisConfig{HistoryWindow: 10, FlakyMinRuns: 5, FlakyMinFlips: 3}).Classifications[0]; c != ClassFlaky {
		t.Errorf("окно 10: %s, want flaky", c)
	}
}

func TestPlatformsDiffer(t *testing.T) {
	tests := []struct {
		statuses string
		want     bool
	}{
		{"", false},
		{"PPPP", false},
		{"FFFF", false},
		{"PPPF", true}, // падает только на одной платформе
		{"FP", true},
		{"PPPS", false}, // пропуск на одной платформе — не различие
		{"FFFS", false},
		{"PSF", true},
		{"SSSS", false},
	}
	for _, tt := range tests {
		if got := PlatformsDiffer(seq(tt.statuses)); got != tt.want {
			t.Errorf("PlatformsDiffer(%s) = %v, want %v", tt.statuses, got, tt.want)
		}
	}
}
