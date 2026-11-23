// Package config reads typed settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

// LookupFunc has the signature of os.LookupEnv, so tests can pass a map instead.
type LookupFunc func(key string) (string, bool)

// Loader reads variables and collects every problem, so a misconfigured
// service reports all of them at once instead of one per restart.
type Loader struct {
	lookup LookupFunc
	errs   []error
}

// NewLoader returns a Loader that reads variables with lookup.
func NewLoader(lookup LookupFunc) *Loader {
	return &Loader{lookup: lookup}
}

// String returns the variable or def when it is unset or empty.
func (l *Loader) String(key, def string) string {
	if v, ok := l.lookup(key); ok && v != "" {
		return v
	}
	return def
}

// Required returns the variable and records an error when it is unset or empty.
func (l *Loader) Required(key string) string {
	v, ok := l.lookup(key)
	if !ok || v == "" {
		l.errs = append(l.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

// Duration parses the variable with time.ParseDuration.
func (l *Loader) Duration(key string, def time.Duration) time.Duration {
	v, ok := l.lookup(key)
	if !ok || v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not a positive duration", key, v))
		return def
	}
	return d
}

// Int parses the variable as a positive integer.
func (l *Loader) Int(key string, def int) int {
	v, ok := l.lookup(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not a positive integer", key, v))
		return def
	}
	return n
}

// OneOf returns the variable if it is one of allowed, def when unset.
func (l *Loader) OneOf(key, def string, allowed ...string) string {
	v := l.String(key, def)
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	l.errs = append(l.errs, fmt.Errorf("%s: %q is not one of %v", key, v, allowed))
	return def
}

// LogLevel parses debug, info, warn or error.
func (l *Loader) LogLevel(key string, def slog.Level) slog.Level {
	v, ok := l.lookup(key)
	if !ok || v == "" {
		return def
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(v)); err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %w", key, err))
		return def
	}
	return level
}

// Err returns all recorded problems joined, or nil.
func (l *Loader) Err() error {
	return errors.Join(l.errs...)
}

// HTTP holds the settings every service shares.
type HTTP struct {
	Addr            string
	ShutdownTimeout time.Duration
	LogLevel        slog.Level
}

// HTTP reads HTTP_ADDR, SHUTDOWN_TIMEOUT and LOG_LEVEL.
func (l *Loader) HTTP() HTTP {
	return HTTP{
		Addr:            l.String("HTTP_ADDR", ":8080"),
		ShutdownTimeout: l.Duration("SHUTDOWN_TIMEOUT", 10*time.Second),
		LogLevel:        l.LogLevel("LOG_LEVEL", slog.LevelInfo),
	}
}
