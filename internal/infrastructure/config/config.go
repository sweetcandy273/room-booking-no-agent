// Package config loads every setting from environment variables (standard
// library only). Load reports all invalid variables at once.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config is the application configuration.
type Config struct {
	HTTPAddr         string
	HTTPReadTimeout  time.Duration
	HTTPWriteTimeout time.Duration
	HTTPIdleTimeout  time.Duration
	HTTPBodyLimit    int

	RequestTimeout  time.Duration
	ShutdownTimeout time.Duration
	HealthTimeout   time.Duration

	DBDriver          string
	DBDSN             string
	DBMaxOpenConns    int
	DBMaxIdleConns    int
	DBConnMaxLifetime time.Duration
	AutoMigrate       bool

	DefaultTZ  *time.Location
	MaxAdvance time.Duration
}

// Load reads configuration from the environment.
//
// Platform conventions are honoured: PORT (Render, Heroku, Cloud Run) sets the
// listen address when HTTP_ADDR is unset, and DATABASE_URL is used when DB_DSN
// is unset.
func Load() (Config, error) {
	p := &parser{}
	cfg := Config{
		HTTPReadTimeout:   p.duration("HTTP_READ_TIMEOUT", "5s"),
		HTTPWriteTimeout:  p.duration("HTTP_WRITE_TIMEOUT", "10s"),
		HTTPIdleTimeout:   p.duration("HTTP_IDLE_TIMEOUT", "60s"),
		HTTPBodyLimit:     p.positiveInt("HTTP_BODY_LIMIT_BYTES", "65536"),
		RequestTimeout:    p.duration("REQUEST_TIMEOUT", "5s"),
		ShutdownTimeout:   p.duration("SHUTDOWN_TIMEOUT", "10s"),
		HealthTimeout:     p.duration("HEALTH_TIMEOUT", "2s"),
		DBDriver:          getenv("DB_DRIVER", "postgres"),
		DBDSN:             getenv("DB_DSN", os.Getenv("DATABASE_URL")),
		DBMaxOpenConns:    p.positiveInt("DB_MAX_OPEN_CONNS", "25"),
		DBMaxIdleConns:    p.positiveInt("DB_MAX_IDLE_CONNS", "25"),
		DBConnMaxLifetime: p.duration("DB_CONN_MAX_LIFETIME", "30m"),
		AutoMigrate:       p.boolean("DB_AUTO_MIGRATE", "false"),
		MaxAdvance:        time.Duration(p.positiveInt("BOOKING_MAX_ADVANCE_DAYS", "90")) * 24 * time.Hour,
	}

	cfg.HTTPAddr = getenv("HTTP_ADDR", "")
	if cfg.HTTPAddr == "" {
		port := getenv("PORT", "8080")
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			p.fail("PORT", "must be a TCP port number")
		}
		cfg.HTTPAddr = ":" + port
	}
	if cfg.DBDSN == "" {
		p.fail("DB_DSN", "is required (or set DATABASE_URL)")
	}
	if cfg.DBDriver != "postgres" && cfg.DBDriver != "mysql" {
		p.fail("DB_DRIVER", `must be "postgres" or "mysql"`)
	}
	if cfg.RequestTimeout > 0 && cfg.HTTPWriteTimeout > 0 && cfg.RequestTimeout >= cfg.HTTPWriteTimeout {
		p.fail("REQUEST_TIMEOUT", "must be shorter than HTTP_WRITE_TIMEOUT so the client still gets the 503")
	}
	tz := getenv("DEFAULT_TIMEZONE", "Asia/Bangkok")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		p.fail("DEFAULT_TIMEZONE", "must be an IANA time zone, e.g. Asia/Bangkok")
	}
	cfg.DefaultTZ = loc

	if err := errors.Join(p.errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

type parser struct{ errs []error }

func (p *parser) fail(key, msg string) { p.errs = append(p.errs, fmt.Errorf("%s %s", key, msg)) }

func (p *parser) duration(key, def string) time.Duration {
	d, err := time.ParseDuration(getenv(key, def))
	if err != nil || d <= 0 {
		p.fail(key, "must be a positive duration, e.g. 5s")
		return 0
	}
	return d
}

func (p *parser) positiveInt(key, def string) int {
	n, err := strconv.Atoi(getenv(key, def))
	if err != nil || n <= 0 {
		p.fail(key, "must be a positive integer")
		return 0
	}
	return n
}

func (p *parser) boolean(key, def string) bool {
	b, err := strconv.ParseBool(getenv(key, def))
	if err != nil {
		p.fail(key, "must be true or false")
	}
	return b
}

func getenv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}
