// Package config читает настройки сервиса из переменных окружения.
package config

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// Config — настройки сервиса.
type Config struct {
	HTTPAddr    string
	DatabaseURL string
	LogLevel    slog.Level
	// Location — часовой пояс, в котором даты показываются на страницах.
	Location *time.Location
	// MaxReportBytes — предельный размер тела запроса.
	MaxReportBytes int64
	// Пороги анализа истории (см. domain.AnalysisConfig).
	HistoryWindow int
	FlakyMinRuns  int
	FlakyMinFlips int
}

const (
	defaultHTTPAddr       = ":8080"
	defaultDatabaseURL    = "postgres://grates:grates@localhost:5432/grates?sslmode=disable"
	defaultLogLevel       = "info"
	defaultTimezone       = "Europe/Moscow"
	defaultMaxReportBytes = 10 << 20 // 10 МБ
	defaultHistoryWindow  = 10
	defaultFlakyMinRuns   = 5
	defaultFlakyMinFlips  = 3
)

// Load собирает Config из переменных окружения, подставляя значения
// по умолчанию для незаданных. getenv передаётся параметром (обычно
// os.Getenv), чтобы в тестах не трогать окружение процесса.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:    valueOr(getenv("HTTP_ADDR"), defaultHTTPAddr),
		DatabaseURL: valueOr(getenv("DATABASE_URL"), defaultDatabaseURL),
	}

	level, err := parseLogLevel(valueOr(getenv("LOG_LEVEL"), defaultLogLevel))
	if err != nil {
		return Config{}, err
	}
	cfg.LogLevel = level

	tz := valueOr(getenv("APP_TIMEZONE"), defaultTimezone)
	if cfg.Location, err = time.LoadLocation(tz); err != nil {
		return Config{}, fmt.Errorf("APP_TIMEZONE: неизвестный часовой пояс %q", tz)
	}

	if cfg.MaxReportBytes, err = parsePositive("MAX_REPORT_BYTES", getenv("MAX_REPORT_BYTES"), defaultMaxReportBytes); err != nil {
		return Config{}, err
	}

	for _, p := range []struct {
		name string
		dst  *int
		def  int64
	}{
		{"HISTORY_WINDOW", &cfg.HistoryWindow, defaultHistoryWindow},
		{"FLAKY_MIN_RUNS", &cfg.FlakyMinRuns, defaultFlakyMinRuns},
		{"FLAKY_MIN_FLIPS", &cfg.FlakyMinFlips, defaultFlakyMinFlips},
	} {
		n, err := parsePositive(p.name, getenv(p.name), p.def)
		if err != nil {
			return Config{}, err
		}
		*p.dst = int(n)
	}
	// Окно меньше минимума прогонов сделало бы признак flaky недостижимым.
	if cfg.HistoryWindow+1 < cfg.FlakyMinRuns {
		return Config{}, fmt.Errorf("HISTORY_WINDOW (%d) должно быть не меньше FLAKY_MIN_RUNS − 1 (%d)",
			cfg.HistoryWindow, cfg.FlakyMinRuns-1)
	}

	return cfg, nil
}

func valueOr(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}

func parseLogLevel(s string) (slog.Level, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("LOG_LEVEL: допустимые значения debug, info, warn, error, получено %q", s)
	}
	return level, nil
}

func parsePositive(name, s string, def int64) (int64, error) {
	if s = strings.TrimSpace(s); s == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s: ожидается целое число больше 0, получено %q", name, s)
	}
	return n, nil
}
