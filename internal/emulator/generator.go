package emulator

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"time"
)

// Подложенные сценарии: на них опираются демонстрация и проверка анализа.
const (
	bossFightBrokenFrom  = 20 // Level2.BossFightCompletes падает в сборках 20–25
	bossFightBrokenTo    = 25
	saveLoadBrokenFrom   = 12 // Save.LoadAfterSave падает на Switch с 12-й сборки
	shopBuyBrokenFrom    = 5  // Shop.BuyItem падает в сборках 5–8
	shopBuyBrokenTo      = 8
	matchmakingFailRate  = 0.30 // Network.MatchmakingConnects — нестабильный тест
	backgroundFailRate   = 0.01 // остальные тесты изредка падают, чтобы данные выглядели живыми
	durationJitter       = 0.2  // ±20 % к длительности теста
	buildInterval        = 4 * time.Hour
	maxStartOffsetMinute = 15
)

const platformSwitch = "Switch"

// baseTime — время начала прогона сборки №1. Фиксировано, чтобы отчёты
// не зависели от момента запуска имитатора.
var baseTime = time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)

// Options — параметры генерации.
type Options struct {
	Project string
	Branch  string
	Config  string
	Seed    uint64
}

// Generator создаёт отчёты по подложенному сценарию.
type Generator struct {
	opts Options
}

// New создаёт генератор.
func New(opts Options) *Generator {
	return &Generator{opts: opts}
}

// Report генерирует отчёт о прогоне сборки build на платформе platform.
// Результат зависит только от seed, проекта, ветки, конфигурации, номера
// сборки и платформы, но не от того, какие ещё отчёты генерировались:
// запуск с -start 11 даст для сборки №11 те же данные, что и полный запуск.
func (g *Generator) Report(build int, platform string) Report {
	r := g.rng(build, platform)

	started := baseTime.
		Add(time.Duration(build-1) * buildInterval).
		Add(time.Duration(r.IntN(maxStartOffsetMinute)) * time.Minute)

	results := make([]Result, len(catalog))
	total := 0
	for i, tc := range catalog {
		results[i] = result(tc, build, platform, r)
		if d := results[i].DurationMs; d != nil {
			total += *d
		}
	}

	return Report{
		Project:     g.opts.Project,
		Branch:      g.opts.Branch,
		BuildNumber: build,
		Platform:    platform,
		Config:      g.opts.Config,
		StartedAt:   started,
		FinishedAt:  started.Add(time.Duration(total) * time.Millisecond).Truncate(time.Second),
		Results:     results,
	}
}

// rng — отдельный генератор случайных чисел на каждый отчёт. Второе
// зерно PCG — хеш параметров отчёта, поэтому отчёты независимы друг от друга.
func (g *Generator) rng(build int, platform string) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00%s", g.opts.Project, g.opts.Branch, g.opts.Config, build, platform)
	return rand.New(rand.NewPCG(g.opts.Seed, h.Sum64()))
}

func result(tc testCase, build int, platform string, r *rand.Rand) Result {
	// Оба случайных числа берутся всегда, даже если тест их не использует:
	// тогда изменение правила одного теста не сдвигает данные остальных.
	jitter := 1 + durationJitter*(2*r.Float64()-1)
	roll := r.Float64()

	status := statusFor(tc.name, build, platform, roll)
	res := Result{Test: tc.name, Status: status}
	if status == StatusSkipped {
		return res
	}

	speed, ok := platformSpeed[platform]
	if !ok {
		speed = 1
	}
	ms := int(float64(tc.ms) * speed * jitter)
	if status == StatusFailed {
		res.Error = tc.fail
		if tc.timeoutMs > 0 {
			ms = tc.timeoutMs
		}
	}
	res.DurationMs = &ms
	return res
}

// statusFor задаёт поведение теста. roll — случайное число из [0, 1).
func statusFor(test string, build int, platform string, roll float64) string {
	failIf := func(cond bool) string {
		if cond {
			return StatusFailed
		}
		return StatusPassed
	}

	switch test {
	case testBossFight:
		return failIf(build >= bossFightBrokenFrom && build <= bossFightBrokenTo)
	case testMatchmaking:
		return failIf(roll < matchmakingFailRate)
	case testSaveLoad:
		return failIf(platform == platformSwitch && build >= saveLoadBrokenFrom)
	case testShopBuy:
		return failIf(build >= shopBuyBrokenFrom && build <= shopBuyBrokenTo)
	case testLeaderboard:
		if platform == platformSwitch {
			return StatusSkipped
		}
	}
	return failIf(roll < backgroundFailRate)
}
