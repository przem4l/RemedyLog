package main

import (
	"log"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
)

// TestClaimsDemoSeedNumbers pins the README "Demo accounts" numbers to the seed
// data: seven *@ghost.local accounts, 44 [demo] tickets created within the
// last 14 days, three pending handovers, four routing rules, two VIP
// mappings. TestSeedDemo checks that seedDemo stores exactly these lists.
func TestClaimsDemoSeedNumbers(t *testing.T) {
	if got := demoGhostEmails(); got != 7 {
		t.Errorf("demo accounts = %d, README says 7", got)
	}
	tickets := demoTickets()
	if len(tickets) != 44 {
		t.Errorf("demo tickets = %d, README says 44", len(tickets))
	}
	handovers, oldest := 0, 0
	for _, tk := range tickets {
		if tk.handoverTo != "" {
			handovers++
		}
		oldest = max(oldest, tk.createdDays)
	}
	if handovers != 3 {
		t.Errorf("pending handovers = %d, README says 3", handovers)
	}
	if oldest < 12 || oldest > 14 {
		t.Errorf("oldest demo ticket is %d days old, README says about 14", oldest)
	}
	if got := len(demoRoutingRules()); got != 4 {
		t.Errorf("routing rules = %d, README says 4", got)
	}
	if got := len(demoVIPRoutes()); got != 2 {
		t.Errorf("VIP mappings = %d, README says 2", got)
	}
}

// TestClaimsProductionStartupRefusesWeakConfig pins the wiring of the
// production guards in run(): with ENV=production, a JWT secret shorter than
// 32 bytes, an empty CORS_ORIGIN, CORS_ORIGIN=*, or an empty S3_BUCKET stops
// startup before the database is opened. TestValidateJWTSecret,
// TestValidateCORSOrigin and TestValidateS3Bucket cover the validators; this
// test proves run() calls them.
func TestClaimsProductionStartupRefusesWeakConfig(t *testing.T) {
	// run() loads ./.env, so it runs in an empty directory.
	t.Chdir(t.TempDir())
	restoreRunGlobals(t)

	strong := strings.Repeat("s", 32)
	cases := []struct {
		name, secret, cors, bucket, wantErr string
	}{
		{"short JWT secret", strings.Repeat("s", 31), "https://app.example.com", "attachments", "JWT_SECRET"},
		{"empty CORS origin", strong, "", "attachments", "CORS_ORIGIN must be set explicitly in production"},
		{"wildcard CORS origin", strong, "*", "attachments", "CORS_ORIGIN=* is not allowed in production"},
		{"empty S3 bucket", strong, "https://app.example.com", "", "S3_BUCKET must be set in production"},
		{"blank S3 bucket", strong, "https://app.example.com", "   ", "S3_BUCKET must be set in production"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ENV", "production")
			t.Setenv("LOG_LEVEL", "")
			t.Setenv("PORT", "0")
			// An address nothing listens on: if a guard were skipped, run()
			// would fail later on the database with a different error.
			t.Setenv("DB_URL", "postgres://claims:claims@127.0.0.1:1/claims?sslmode=disable&connect_timeout=1")
			t.Setenv("ML_URL", "http://127.0.0.1:1")
			t.Setenv("JWT_SECRET", tc.secret)
			t.Setenv("CORS_ORIGIN", tc.cors)
			t.Setenv("S3_BUCKET", tc.bucket)
			t.Setenv("SEED_DEMO", "0")
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "127.0.0.1:1")
			err := run()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("run() = %v, want an error containing %q", err, tc.wantErr)
			}
		})
	}
}

// restoreRunGlobals undoes the process-wide state that run() changes before
// it fails: slog.SetDefault with a non-default handler also points the
// standard log package at that handler (output and flags), and initTracing
// installs the global OpenTelemetry tracer provider and propagator. A check
// registered first runs last and fails the test if anything stays changed.
func restoreRunGlobals(t *testing.T) {
	t.Helper()
	prevSlog := slog.Default()
	prevWriter, prevFlags, prevPrefix := log.Writer(), log.Flags(), log.Prefix()
	prevTracer, prevPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() {
		if slog.Default() != prevSlog || log.Writer() != prevWriter || log.Flags() != prevFlags || log.Prefix() != prevPrefix ||
			otel.GetTracerProvider() != prevTracer || otel.GetTextMapPropagator() != prevPropagator {
			t.Errorf("run() left process-wide logging or tracing state changed")
		}
	})
	t.Cleanup(func() {
		slog.SetDefault(prevSlog)
		log.SetOutput(prevWriter)
		log.SetFlags(prevFlags)
		log.SetPrefix(prevPrefix)
		// Setting otel's own delegating globals onto themselves is refused
		// with a logged error, so restore them only if run() replaced them.
		if otel.GetTracerProvider() != prevTracer {
			otel.SetTracerProvider(prevTracer)
		}
		if otel.GetTextMapPropagator() != prevPropagator {
			otel.SetTextMapPropagator(prevPropagator)
		}
	})
}
