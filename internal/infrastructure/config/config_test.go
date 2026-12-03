package config_test

import (
	"strings"
	"testing"
	"time"

	"roombooking/internal/infrastructure/config"
)

var allKeys = []string{
	"PORT", "HTTP_ADDR", "HTTP_READ_TIMEOUT", "HTTP_WRITE_TIMEOUT", "HTTP_IDLE_TIMEOUT", "HTTP_BODY_LIMIT_BYTES",
	"REQUEST_TIMEOUT", "SHUTDOWN_TIMEOUT", "HEALTH_TIMEOUT",
	"DB_DRIVER", "DB_DSN", "DATABASE_URL", "DB_MAX_OPEN_CONNS", "DB_MAX_IDLE_CONNS", "DB_CONN_MAX_LIFETIME", "DB_AUTO_MIGRATE",
	"DEFAULT_TIMEZONE", "BOOKING_MAX_ADVANCE_DAYS",
}

// setEnv clears every config key, then sets the given ones.
func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for _, k := range allKeys {
		t.Setenv(k, "")
	}
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestLoad_Defaults(t *testing.T) {
	setEnv(t, map[string]string{"DB_DSN": "host=db"})
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr:          ":8080",
		HTTPReadTimeout:   5 * time.Second,
		HTTPWriteTimeout:  10 * time.Second,
		HTTPIdleTimeout:   60 * time.Second,
		HTTPBodyLimit:     64 << 10,
		RequestTimeout:    5 * time.Second,
		ShutdownTimeout:   10 * time.Second,
		HealthTimeout:     2 * time.Second,
		DBDriver:          "postgres",
		DBDSN:             "host=db",
		DBMaxOpenConns:    25,
		DBMaxIdleConns:    25,
		DBConnMaxLifetime: 30 * time.Minute,
		AutoMigrate:       false,
		MaxAdvance:        90 * 24 * time.Hour,
	}
	if cfg.DefaultTZ == nil || cfg.DefaultTZ.String() != "Asia/Bangkok" {
		t.Fatalf("DefaultTZ = %v", cfg.DefaultTZ)
	}
	cfg.DefaultTZ = nil
	if cfg != want {
		t.Fatalf("got  %+v\nwant %+v", cfg, want)
	}
}

func TestLoad_Overrides(t *testing.T) {
	tests := []struct {
		name  string
		env   map[string]string
		check func(config.Config) bool
	}{
		{"PORT gives listen address", map[string]string{"DB_DSN": "x", "PORT": "10000"},
			func(c config.Config) bool { return c.HTTPAddr == ":10000" }},
		{"HTTP_ADDR wins over PORT", map[string]string{"DB_DSN": "x", "PORT": "10000", "HTTP_ADDR": "127.0.0.1:9000"},
			func(c config.Config) bool { return c.HTTPAddr == "127.0.0.1:9000" }},
		{"DATABASE_URL used when DB_DSN unset", map[string]string{"DATABASE_URL": "postgres://u@h/db"},
			func(c config.Config) bool { return c.DBDSN == "postgres://u@h/db" }},
		{"DB_DSN wins over DATABASE_URL", map[string]string{"DB_DSN": "a", "DATABASE_URL": "b"},
			func(c config.Config) bool { return c.DBDSN == "a" }},
		{"mysql and auto migrate", map[string]string{"DB_DSN": "x", "DB_DRIVER": "mysql", "DB_AUTO_MIGRATE": "true"},
			func(c config.Config) bool { return c.DBDriver == "mysql" && c.AutoMigrate }},
		{"durations and sizes", map[string]string{
			"DB_DSN": "x", "HTTP_WRITE_TIMEOUT": "30s", "REQUEST_TIMEOUT": "20s", "SHUTDOWN_TIMEOUT": "25s",
			"HEALTH_TIMEOUT": "500ms", "HTTP_BODY_LIMIT_BYTES": "1024", "DB_MAX_IDLE_CONNS": "5", "DB_CONN_MAX_LIFETIME": "1h",
			"BOOKING_MAX_ADVANCE_DAYS": "7", "DEFAULT_TIMEZONE": "UTC",
		}, func(c config.Config) bool {
			return c.HTTPWriteTimeout == 30*time.Second && c.RequestTimeout == 20*time.Second &&
				c.ShutdownTimeout == 25*time.Second && c.HealthTimeout == 500*time.Millisecond &&
				c.HTTPBodyLimit == 1024 && c.DBMaxIdleConns == 5 && c.DBConnMaxLifetime == time.Hour &&
				c.MaxAdvance == 7*24*time.Hour && c.DefaultTZ.String() == "UTC"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if !tt.check(cfg) {
				t.Fatalf("unexpected config %+v", cfg)
			}
		})
	}
}

func TestLoad_Errors(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantKey string
	}{
		{"missing dsn", map[string]string{}, "DB_DSN"},
		{"bad driver", map[string]string{"DB_DSN": "x", "DB_DRIVER": "sqlite"}, "DB_DRIVER"},
		{"bad port", map[string]string{"DB_DSN": "x", "PORT": "http"}, "PORT"},
		{"bad bool", map[string]string{"DB_DSN": "x", "DB_AUTO_MIGRATE": "yes please"}, "DB_AUTO_MIGRATE"},
		{"bad int", map[string]string{"DB_DSN": "x", "DB_MAX_OPEN_CONNS": "0"}, "DB_MAX_OPEN_CONNS"},
		{"bad duration", map[string]string{"DB_DSN": "x", "SHUTDOWN_TIMEOUT": "10"}, "SHUTDOWN_TIMEOUT"},
		{"negative duration", map[string]string{"DB_DSN": "x", "HEALTH_TIMEOUT": "-1s"}, "HEALTH_TIMEOUT"},
		{"request timeout not below write timeout", map[string]string{"DB_DSN": "x", "REQUEST_TIMEOUT": "10s"}, "REQUEST_TIMEOUT"},
		{"bad timezone", map[string]string{"DB_DSN": "x", "DEFAULT_TIMEZONE": "Mars/Base"}, "DEFAULT_TIMEZONE"},
		{"bad advance days", map[string]string{"DB_DSN": "x", "BOOKING_MAX_ADVANCE_DAYS": "-3"}, "BOOKING_MAX_ADVANCE_DAYS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)
			_, err := config.Load()
			if err == nil || !strings.Contains(err.Error(), tt.wantKey) {
				t.Fatalf("err = %v, want it to mention %s", err, tt.wantKey)
			}
		})
	}
}

func TestLoad_ReportsAllErrors(t *testing.T) {
	setEnv(t, map[string]string{"DB_DRIVER": "x", "PORT": "y"})
	_, err := config.Load()
	for _, k := range []string{"DB_DSN", "DB_DRIVER", "PORT"} {
		if err == nil || !strings.Contains(err.Error(), k) {
			t.Fatalf("err = %v, want it to mention %s", err, k)
		}
	}
}
