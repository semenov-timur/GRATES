// Package config читает настройки сервиса из переменных окружения.
package config

import (
	"fmt"
	"log/slog"
	"strings"
)

// Config — настройки сервиса.
type Config struct {
	HTTPAddr    string
	DatabaseURL string
	LogLevel    slog.Level
}

const (
	defaultHTTPAddr    = ":8080"
	defaultDatabaseURL = "postgres://grates:grates@localhost:5432/grates?sslmode=disable"
	defaultLogLevel    = "info"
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
