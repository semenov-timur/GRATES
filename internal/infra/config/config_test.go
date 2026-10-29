package config

import (
	"log/slog"
	"testing"
)

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "значения по умолчанию",
			env:  map[string]string{},
			want: Config{HTTPAddr: defaultHTTPAddr, DatabaseURL: defaultDatabaseURL, LogLevel: slog.LevelInfo},
		},
		{
			name: "все переменные заданы",
			env: map[string]string{
				"HTTP_ADDR":    ":9090",
				"DATABASE_URL": "postgres://u:p@db:5432/x",
				"LOG_LEVEL":    "debug",
			},
			want: Config{HTTPAddr: ":9090", DatabaseURL: "postgres://u:p@db:5432/x", LogLevel: slog.LevelDebug},
		},
		{
			name: "пробелы считаются пустым значением",
			env:  map[string]string{"HTTP_ADDR": "  "},
			want: Config{HTTPAddr: defaultHTTPAddr, DatabaseURL: defaultDatabaseURL, LogLevel: slog.LevelInfo},
		},
		{
			name: "уровень лога без учёта регистра",
			env:  map[string]string{"LOG_LEVEL": "WARN"},
			want: Config{HTTPAddr: defaultHTTPAddr, DatabaseURL: defaultDatabaseURL, LogLevel: slog.LevelWarn},
		},
		{
			name:    "неизвестный уровень лога",
			env:     map[string]string{"LOG_LEVEL": "verbose"},
			wantErr: true,
		},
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
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
