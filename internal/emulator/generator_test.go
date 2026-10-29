package emulator

import (
	"reflect"
	"testing"
)

var platforms = []string{"PC", "PS5", "XboxSeries", "Switch"}

func newGen(seed uint64) *Generator {
	return New(Options{Project: "SpaceRacer", Branch: "main", Config: "Development", Seed: seed})
}

// status возвращает статус теста в отчёте.
func status(t *testing.T, rep Report, test string) string {
	t.Helper()
	for _, r := range rep.Results {
		if r.Test == test {
			return r.Status
		}
	}
	t.Fatalf("в отчёте нет теста %s", test)
	return ""
}

func TestSameSeedSameReports(t *testing.T) {
	a, b := newGen(42), newGen(42)
	for build := 1; build <= 30; build++ {
		for _, p := range platforms {
			if !reflect.DeepEqual(a.Report(build, p), b.Report(build, p)) {
				t.Fatalf("сборка %d %s: отчёты с одинаковым seed различаются", build, p)
			}
		}
	}
}

func TestReportIndependentOfOrder(t *testing.T) {
	// Сборка №11 не должна зависеть от того, генерировались ли до неё №1–10.
	full := newGen(42)
	for build := 1; build <= 10; build++ {
		full.Report(build, "PC")
	}
	if !reflect.DeepEqual(full.Report(11, "PC"), newGen(42).Report(11, "PC")) {
		t.Error("отчёт зависит от порядка генерации")
	}
}

func TestDifferentSeedDifferentReports(t *testing.T) {
	a, b := newGen(1), newGen(2)
	for build := 1; build <= 30; build++ {
		if !reflect.DeepEqual(a.Report(build, "PC"), b.Report(build, "PC")) {
			return
		}
	}
	t.Error("разные seed дали одинаковые данные на 30 сборках")
}

func TestReportShape(t *testing.T) {
	rep := newGen(42).Report(1, "PS5")

	if n := len(rep.Results); n < 35 || n > 45 {
		t.Errorf("тестов в отчёте: %d, ожидалось около 40", n)
	}
	seen := map[string]bool{}
	for _, r := range rep.Results {
		if seen[r.Test] {
			t.Errorf("тест %s повторяется", r.Test)
		}
		seen[r.Test] = true
		if r.Status != StatusSkipped && (r.DurationMs == nil || *r.DurationMs <= 0) {
			t.Errorf("%s: нет длительности", r.Test)
		}
		if (r.Status == StatusFailed) != (r.Error != "") {
			t.Errorf("%s: текст ошибки должен быть только у упавшего теста", r.Test)
		}
	}
	if rep.StartedAt.After(rep.FinishedAt) {
		t.Error("started_at позже finished_at")
	}
}

func TestPlantedScenarios(t *testing.T) {
	g := newGen(42)
	tests := []struct {
		name     string
		test     string
		build    int
		platform string
		want     string
	}{
		{"босс проходит до поломки", testBossFight, 19, "PC", StatusPassed},
		{"босс ломается в #20", testBossFight, 20, "PS5", StatusFailed},
		{"босс сломан в #25", testBossFight, 25, "Switch", StatusFailed},
		{"босс починен в #26", testBossFight, 26, "XboxSeries", StatusPassed},
		{"загрузка на Switch до #12 работает", testSaveLoad, 11, "Switch", StatusPassed},
		{"загрузка на Switch ломается в #12", testSaveLoad, 12, "Switch", StatusFailed},
		{"загрузка на Switch сломана в #30", testSaveLoad, 30, "Switch", StatusFailed},
		{"загрузка на PC работает", testSaveLoad, 30, "PC", StatusPassed},
		{"магазин работает до #5", testShopBuy, 4, "PC", StatusPassed},
		{"магазин сломан в #5", testShopBuy, 5, "PC", StatusFailed},
		{"магазин сломан в #8", testShopBuy, 8, "PS5", StatusFailed},
		{"магазин починен в #9", testShopBuy, 9, "PC", StatusPassed},
		{"лидерборд пропущен на Switch", testLeaderboard, 3, "Switch", StatusSkipped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := status(t, g.Report(tt.build, tt.platform), tt.test); got != tt.want {
				t.Errorf("%s в #%d на %s = %s, want %s", tt.test, tt.build, tt.platform, got, tt.want)
			}
		})
	}
}

func TestPlantedScenariosOnAllPlatforms(t *testing.T) {
	g := newGen(42)
	for build := 1; build <= 30; build++ {
		for _, p := range platforms {
			rep := g.Report(build, p)
			if p == "Switch" && status(t, rep, testLeaderboard) != StatusSkipped {
				t.Errorf("#%d: лидерборд на Switch не пропущен", build)
			}
			if p != "Switch" && status(t, rep, testSaveLoad) != StatusPassed {
				t.Errorf("#%d %s: загрузка должна падать только на Switch", build, p)
			}
		}
	}
}

func TestMatchmakingIsFlaky(t *testing.T) {
	g := newGen(42)
	failed, total := 0, 0
	for build := 1; build <= 30; build++ {
		for _, p := range platforms {
			total++
			if status(t, g.Report(build, p), testMatchmaking) == StatusFailed {
				failed++
			}
		}
	}
	// Ожидается ~30 %; широкий коридор, чтобы тест не зависел от seed.
	if rate := float64(failed) / float64(total); rate < 0.15 || rate > 0.45 {
		t.Errorf("доля падений матчмейкинга %.2f, ожидалось около 0.30", rate)
	}
}

func TestBackgroundFailuresAreRare(t *testing.T) {
	g := newGen(42)
	planted := map[string]bool{testBossFight: true, testMatchmaking: true, testSaveLoad: true, testShopBuy: true}
	failed, total := 0, 0
	for build := 1; build <= 30; build++ {
		for _, p := range platforms {
			for _, r := range g.Report(build, p).Results {
				if planted[r.Test] || r.Status == StatusSkipped {
					continue
				}
				total++
				if r.Status == StatusFailed {
					failed++
				}
			}
		}
	}
	if rate := float64(failed) / float64(total); rate > 0.03 {
		t.Errorf("фоновых падений %.3f, ожидалось около 0.01", rate)
	}
}
