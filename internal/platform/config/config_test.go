package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func lookupFrom(env map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

func TestLoaderDefaults(t *testing.T) {
	l := NewLoader(lookupFrom(nil))

	got := l.HTTP()

	want := HTTP{Addr: ":8080", ShutdownTimeout: 10 * time.Second, LogLevel: slog.LevelInfo}
	if got != want {
		t.Fatalf("HTTP() = %+v, want %+v", got, want)
	}
	if err := l.Err(); err != nil {
		t.Fatalf("Err() = %v, want nil", err)
	}
}

func TestLoaderValues(t *testing.T) {
	l := NewLoader(lookupFrom(map[string]string{
		"HTTP_ADDR":        ":9000",
		"SHUTDOWN_TIMEOUT": "3s",
		"LOG_LEVEL":        "debug",
		"STORAGE":          "memory",
		"BATCH":            "7",
	}))

	if got := l.HTTP(); got.Addr != ":9000" || got.ShutdownTimeout != 3*time.Second || got.LogLevel != slog.LevelDebug {
		t.Fatalf("HTTP() = %+v", got)
	}
	if got := l.OneOf("STORAGE", "postgres", "postgres", "memory"); got != "memory" {
		t.Fatalf("OneOf() = %q, want memory", got)
	}
	if got := l.Int("BATCH", 1); got != 7 {
		t.Fatalf("Int() = %d, want 7", got)
	}
	if err := l.Err(); err != nil {
		t.Fatalf("Err() = %v, want nil", err)
	}
}

func TestLoaderCollectsAllErrors(t *testing.T) {
	l := NewLoader(lookupFrom(map[string]string{
		"SHUTDOWN_TIMEOUT": "soon",
		"LOG_LEVEL":        "loud",
		"STORAGE":          "disk",
		"BATCH":            "-1",
	}))

	l.HTTP()
	l.Required("DATABASE_URL")
	l.OneOf("STORAGE", "postgres", "postgres", "memory")
	l.Int("BATCH", 1)

	err := l.Err()
	if err == nil {
		t.Fatal("Err() = nil, want errors")
	}
	for _, key := range []string{"SHUTDOWN_TIMEOUT", "LOG_LEVEL", "DATABASE_URL", "STORAGE", "BATCH"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("Err() = %q, want it to mention %s", err, key)
		}
	}
}
