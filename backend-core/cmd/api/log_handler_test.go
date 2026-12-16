package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
)

// TestProductionLogHandler: production logs are one JSON stream on the
// given writer (stdout in run) at Info level, with masking, and no log file
// is written (a container file system is ephemeral).
func TestProductionLogHandler(t *testing.T) {
	t.Chdir(t.TempDir())

	var buf bytes.Buffer
	logger := slog.New(newLogHandler("production", slog.LevelInfo, &buf, false))
	logger.Debug("debug line")
	logger.Info("info line", "token", "abc", "error", errors.New("boom"))

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want only the Info line:\n%s", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("line is not JSON: %v\n%s", err, lines[0])
	}
	if rec["msg"] != "info line" || rec["level"] != "INFO" {
		t.Errorf("record = %v", rec)
	}
	if rec["token"] != "***MASKED***" {
		t.Errorf("token not masked: %v", rec["token"])
	}
	if errGroup, ok := rec["error"].(map[string]any); !ok || errGroup["msg"] != "boom" {
		t.Errorf("error = %v, want {msg: boom}", rec["error"])
	}
	if _, err := os.Stat("logs"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("production logging created a logs directory (stat err: %v)", err)
	}
}

// TestDevelopmentLogHandler: development keeps tint text at Debug level.
func TestDevelopmentLogHandler(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(newLogHandler("development", slog.LevelDebug, &buf, false))
	logger.Debug("debug line", "password", "secret")

	out := buf.String()
	if !strings.Contains(out, "debug line") || !strings.Contains(out, "***MASKED***") || strings.Contains(out, "secret") {
		t.Fatalf("development output = %q", out)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatalf("development output is JSON, want tint text: %q", out)
	}
}

func TestLogLevel(t *testing.T) {
	cases := []struct {
		env, value string
		want       slog.Level
	}{
		{"production", "", slog.LevelInfo},
		{"development", "", slog.LevelDebug},
		{"production", "debug", slog.LevelDebug},
		{"development", " WARN ", slog.LevelWarn},
		{"production", "error", slog.LevelError},
		{"development", "info", slog.LevelInfo},
	}
	for _, tc := range cases {
		got, err := logLevel(tc.env, tc.value)
		if err != nil || got != tc.want {
			t.Errorf("logLevel(%q, %q) = %v, %v; want %v", tc.env, tc.value, got, err, tc.want)
		}
	}
	for _, bad := range []string{"verbose", "info+2", "0"} {
		if _, err := logLevel("production", bad); err == nil {
			t.Errorf("logLevel(%q) accepted an unknown level", bad)
		}
	}
}

// TestLogLevelFiltersProduction: LOG_LEVEL=warn drops Info lines.
func TestLogLevelFiltersProduction(t *testing.T) {
	level, err := logLevel("production", "warn")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := slog.New(newLogHandler("production", level, &buf, false))
	logger.Info("info line")
	logger.Warn("warn line")
	if out := buf.String(); strings.Contains(out, "info line") || !strings.Contains(out, "warn line") {
		t.Fatalf("output = %q", out)
	}
}

// TestLogOutput: run() writes production logs to stdout (collected by the
// container runtime) and development logs to stderr.
func TestLogOutput(t *testing.T) {
	if got := logOutput("production"); got != os.Stdout {
		t.Errorf("production log output = %v, want os.Stdout", got.Name())
	}
	for _, env := range []string{"development", "staging"} {
		if got := logOutput(env); got != os.Stderr {
			t.Errorf("%s log output = %v, want os.Stderr", env, got.Name())
		}
	}
}

// TestRunRefusesInvalidLogLevel proves run() validates LOG_LEVEL and stops
// before the database is used.
func TestRunRefusesInvalidLogLevel(t *testing.T) {
	t.Chdir(t.TempDir())
	restoreRunGlobals(t)
	t.Setenv("ENV", "development")
	t.Setenv("LOG_LEVEL", "verbose")
	t.Setenv("PORT", "0")
	// Nothing listens here: if the LOG_LEVEL check were skipped, run()
	// would fail later on the database with a different error.
	t.Setenv("DB_URL", "postgres://log:log@127.0.0.1:1/log?sslmode=disable&connect_timeout=1")
	t.Setenv("ML_URL", "http://127.0.0.1:1")
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("CORS_ORIGIN", "")
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "127.0.0.1:1")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SEED_DEMO", "0")
	t.Setenv("BOOTSTRAP_ADMIN_EMAIL", "")
	t.Setenv("BOOTSTRAP_ADMIN_PASSWORD", "")
	err := run()
	if err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Fatalf("run() = %v, want a LOG_LEVEL error", err)
	}
}

// TestMaskLogAttr covers each branch of the log attribute masking.
func TestMaskLogAttr(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   slog.Attr
		want string // the masked attribute as slog prints it
	}{
		{"sensitive key", slog.String("refresh_token", "abc"), "refresh_token=***MASKED***"},
		{"sensitive key with a non-string value", slog.Int("pin", 1234), "pin=***MASKED***"},
		{"sensitive key match is exact", slog.String("token_count", "3"), "token_count=3"},
		{"URL password", slog.String("dsn", "postgres://app:hunter2@db:5432/x"), "dsn=postgres://app:%2A%2A%2AMASKED%2A%2A%2A@db:5432/x"},
		{"URL user without password", slog.String("dsn", "postgres://app@db:5432/x"), "dsn=postgres://app@db:5432/x"},
		{"plain string", slog.String("path", "/api/tickets"), "path=/api/tickets"},
		{"error value", slog.Any("error", errors.New("boom")), "error=[msg=boom]"},
		{"error as string", slog.String("error", "boom"), "error=[msg=boom]"},
		{"error key with another kind", slog.Int("error", 3), "error=3"},
		{"other kind", slog.Int("status", 500), "status=500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := maskLogAttr(nil, tc.in).String()
			if got != tc.want {
				t.Fatalf("maskLogAttr(%v) = %q, want %q", tc.in, got, tc.want)
			}
			if strings.Contains(got, "hunter2") {
				t.Fatalf("password leaked: %q", got)
			}
		})
	}
}
