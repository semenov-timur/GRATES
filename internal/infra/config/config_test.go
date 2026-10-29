package config

import (
	"log/slog"
	"testing"
)

func TestLoad(t *testing.T) {
	type want struct {
		addr, dbURL, tz string
		level           slog.Level
		maxBytes        int64
	}
	defaults := want{defaultHTTPAddr, defaultDatabaseURL, defaultTimezone, slog.LevelInfo, defaultMaxReportBytes}

	tests := []struct {
		name    string
		env     map[string]string
		want    want
		wantErr bool
	}{
		{name: "значения по умолчанию", env: map[string]string{}, want: defaults},
		{
			name: "все переменные заданы",
			env: map[string]string{
				"HTTP_ADDR":        ":9090",
				"DATABASE_URL":     "postgres://u:p@db:5432/x",
				"LOG_LEVEL":        "debug",
				"APP_TIMEZONE":     "Asia/Yekaterinburg",
				"MAX_REPORT_BYTES": "1024",
			},
			want: want{":9090", "postgres://u:p@db:5432/x", "Asia/Yekaterinburg", slog.LevelDebug, 1024},
		},
		{name: "пробелы считаются пустым значением", env: map[string]string{"HTTP_ADDR": "  ", "MAX_REPORT_BYTES": " "}, want: defaults},
		{
			name: "уровень лога без учёта регистра",
			env:  map[string]string{"LOG_LEVEL": "WARN"},
			want: want{defaultHTTPAddr, defaultDatabaseURL, defaultTimezone, slog.LevelWarn, defaultMaxReportBytes},
		},
		{name: "неизвестный уровень лога", env: map[string]string{"LOG_LEVEL": "verbose"}, wantErr: true},
		{name: "неизвестный часовой пояс", env: map[string]string{"APP_TIMEZONE": "Mars/Olympus"}, wantErr: true},
		{name: "лимит не число", env: map[string]string{"MAX_REPORT_BYTES": "10MB"}, wantErr: true},
		{name: "лимит ноль", env: map[string]string{"MAX_REPORT_BYTES": "0"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }

			got, err := Load(getenv)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ожидалась ошибка, получено %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			g := want{got.HTTPAddr, got.DatabaseURL, got.Location.String(), got.LogLevel, got.MaxReportBytes}
			if g != tt.want {
				t.Errorf("Load() = %+v, want %+v", g, tt.want)
			}
		})
	}
}
