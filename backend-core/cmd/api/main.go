package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/build"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// dbPinger is satisfied by *sql.DB; narrow interface keeps readiness tests mockable (Boot.dev DI).
type dbPinger interface {
	PingContext(ctx context.Context) error
}

type apiConfig struct {
	DB       database.Querier
	MLClient mlclient.MLClient
	sqlDB    dbPinger
	runTx    txRunner
	// lockDB is the database for session advisory locks of background jobs
	// (trash purge). nil runs the jobs without a lock (unit tests with a
	// mocked Querier).
	lockDB      *sql.DB
	Logger      *slog.Logger
	JWTSecret   string
	Env         string
	CorsOrigin  string
	PublicURL   string
	Mailer      mailSender
	Blobs       blob.Store
	authLimiter *authRateLimiter
	// trustedProxies are the peers whose X-Forwarded-For names the client
	// (TRUSTED_PROXY_CIDRS); used by the auth rate limits and the request log.
	trustedProxies trustedProxies
	// runBackground runs work off the request path; nil means a plain
	// goroutine. Tests set it to wait for the work deterministically.
	runBackground func(fn func())
	// background tracks jobs started by goBackground so shutdown can wait
	// for them before closing the database.
	background                 sync.WaitGroup
	HTTPRequestsTotal          *prometheus.CounterVec
	HTTPRequestDurationSeconds *prometheus.HistogramVec
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	// Load .env before reading ENV or initializing tracing; log the result
	// once the logger exists.
	dotenvErr := loadDotenv(".env", "../.env")

	env := os.Getenv("ENV")
	if env == "" {
		env = "development"
	}

	level, err := logLevel(env, os.Getenv("LOG_LEVEL"))
	if err != nil {
		return err
	}
	out := logOutput(env)
	logger := slog.New(newLogHandler(env, level, out, env != "production" && isTerminal(out)))
	hostname, _ := os.Hostname()

	logger = logger.With(
		slog.String("git_sha", build.GitSHA),
		slog.String("build_time", build.BuildTime),
		slog.String("env", env),
		slog.String("hostname", hostname),
	)
	slog.SetDefault(logger)

	switch {
	case errors.Is(dotenvErr, errNoDotenv):
		logger.Warn(".env file not found, relying on environment variables")
	case dotenvErr != nil:
		logger.Warn("Failed to load .env file, relying on environment variables", "error", dotenvErr)
	}

	shutdownTracing, err := initTracing(context.Background())
	if err != nil {
		logger.Warn("Failed to initialize OpenTelemetry tracing", "error", err)
	} else {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := shutdownTracing(shutdownCtx); err != nil {
				logger.Warn("Failed to shutdown tracing provider", "error", err)
			}
		}()
	}

	port := os.Getenv("PORT")
	if port == "" {
		return fmt.Errorf("PORT environment variable is not set")
	}

	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		return fmt.Errorf("DB_URL environment variable is not set")
	}

	mlURL := os.Getenv("ML_URL")
	if mlURL == "" {
		return fmt.Errorf("ML_URL environment variable is not set")
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if err := validateJWTSecret(env, jwtSecret); err != nil {
		return err
	}

	corsOrigin := os.Getenv("CORS_ORIGIN")
	if err := validateCORSOrigin(env, corsOrigin); err != nil {
		return err
	}
	if corsOrigin == "" {
		corsOrigin = "*"
	}

	if err := validateS3Bucket(env, os.Getenv("S3_BUCKET")); err != nil {
		return err
	}
	publicURL := strings.TrimSpace(os.Getenv("PUBLIC_URL"))

	proxies, err := parseTrustedProxies(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return err
	}

	var mailer mailSender
	smtpCfg, smtpEnabled, err := smtpConfigFromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	if smtpEnabled {
		mailer = newSMTPMailerFromConfig(smtpCfg)
		// smtpConfig.LogValue redacts the password.
		logger.Info("SMTP enabled", "smtp", smtpCfg)
	} else {
		logger.Warn("SMTP_HOST is not set; password reset mail and ticket notices will not be sent")
	}

	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		return fmt.Errorf("cannot open database handle: %w", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pingCancel()

	if err := db.PingContext(pingCtx); err != nil {
		return fmt.Errorf("cannot connect to database (ping failed): %w", err)
	}

	dbQueries := database.New(db)
	mlClient := mlclient.NewClient(mlURL)
	httpTotal, httpDuration := initMetrics(newActiveTicketsGauge(dbQueries, logger).Value)

	blobCfg := blob.ConfigFromEnv()
	blobs, err := blob.NewStore(blobCfg)
	if err != nil {
		return fmt.Errorf("attachment store: %w", err)
	}
	if blob.BackendName(blobs) == "s3" {
		logger.Info("attachment store is S3-compatible", "bucket", blobCfg.Bucket)
	}

	cfg := apiConfig{
		DB:                         dbQueries,
		MLClient:                   mlClient,
		sqlDB:                      db,
		runTx:                      sqlTxRunner(db),
		lockDB:                     db,
		Logger:                     logger,
		JWTSecret:                  jwtSecret,
		Env:                        env,
		CorsOrigin:                 corsOrigin,
		PublicURL:                  publicURL,
		Mailer:                     mailer,
		Blobs:                      blobs,
		authLimiter:                newAuthRateLimiter(time.Now),
		trustedProxies:             proxies,
		HTTPRequestsTotal:          httpTotal,
		HTTPRequestDurationSeconds: httpDuration,
	}

	if seedEnabled(os.Getenv("SEED_DEMO")) {
		seedCtx, seedCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer seedCancel()
		if err := seedDemo(seedCtx, db, env, logger); err != nil {
			return fmt.Errorf("demo seed: %w", err)
		}
	}

	bootCtx, bootCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer bootCancel()
	if err := bootstrapAdmin(bootCtx, bootstrapTxRunner(db), os.Getenv("BOOTSTRAP_ADMIN_EMAIL"), os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"), logger); err != nil {
		return err
	}

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           cfg.SetupRouter(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		cleanPort := strings.ReplaceAll(port, "\n", "")
		cleanPort = strings.ReplaceAll(cleanPort, "\r", "")
		logger.Info("Starting server", "port", cleanPort)
		serverErr <- server.ListenAndServe()
	}()

	// The purge loop uses the database, so every return below stops it
	// first; the deferred db.Close then runs after it.
	stopPurge := cfg.startTrashPurgeLoop(ctx)
	stopPurgeLoop := func(waitCtx context.Context) {
		if err := stopPurge(waitCtx); err != nil {
			logger.Warn("Trash purge still running at shutdown deadline", "error", err)
		}
	}

	select {
	case err := <-serverErr:
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stopPurgeLoop(waitCtx)
		if err != nil && err != http.ErrServerClosed {
			return fmt.Errorf("server error: %w", err)
		}
	case <-ctx.Done():
		logger.Info("Shutting down gracefully...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := cfg.shutdown(shutdownCtx, server)
		stopPurgeLoop(shutdownCtx)
		if err != nil {
			return err
		}
		logger.Info("Server stopped cleanly")
	}

	return nil
}

// shutdown stops server and then waits for background jobs (forgot-password
// token write and mail), which use the database that closes when run returns.
// When Shutdown fails, handlers may still be running and starting jobs, and
// waiting on the WaitGroup while Add can still be called breaks its
// contract, so the error is returned without waiting.
func (cfg *apiConfig) shutdown(ctx context.Context, server interface{ Shutdown(context.Context) error }) error {
	if err := server.Shutdown(ctx); err != nil {
		return fmt.Errorf("server forced to shutdown: %w", err)
	}
	if err := cfg.waitBackground(ctx); err != nil {
		logger := cfg.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("Background jobs still running at shutdown deadline", "error", err)
	}
	return nil
}

var sensitiveLogKeys = []string{"password", "key", "api_key", "apikey", "secret", "pin", "creditcardno", "old_password", "new_password", "user", "token", "refresh_token", "access_token", "authorization", "reset_token"}

// maskLogAttr hides sensitive keys and URL passwords and turns errors into
// an {"error": {"msg": ...}} group.
func maskLogAttr(groups []string, a slog.Attr) slog.Attr {
	if slices.Contains(sensitiveLogKeys, a.Key) {
		return slog.String(a.Key, "***MASKED***")
	}
	if a.Value.Kind() == slog.KindString {
		if parsedURL, err := url.Parse(a.Value.String()); err == nil && parsedURL.User != nil {
			if _, hasPassword := parsedURL.User.Password(); hasPassword {
				parsedURL.User = url.UserPassword(parsedURL.User.Username(), "***MASKED***")
				return slog.String(a.Key, parsedURL.String())
			}
		}
	}
	if a.Key == "error" {
		if err, ok := a.Value.Any().(error); ok {
			return slog.Group("error", slog.String("msg", err.Error()))
		}
		if a.Value.Kind() == slog.KindString {
			return slog.Group("error", slog.String("msg", a.Value.String()))
		}
	}
	return a
}

func isTerminal(f *os.File) bool {
	return isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
}

// logLevel returns the minimum log level: LOG_LEVEL (debug, info, warn,
// error; case-insensitive) when set, otherwise Info in production and Debug
// elsewhere.
func logLevel(env, value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		if env == "production" {
			return slog.LevelInfo, nil
		}
		return slog.LevelDebug, nil
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error, got %q", value)
}

// logOutput is where run() writes logs: stdout in production (collected by
// the container runtime), stderr elsewhere.
func logOutput(env string) *os.File {
	if env == "production" {
		return os.Stdout
	}
	return os.Stderr
}

// newLogHandler builds the slog handler for env writing to w at level:
// JSON in production, tint text elsewhere (color enables ANSI colors).
func newLogHandler(env string, level slog.Level, w io.Writer, color bool) slog.Handler {
	if env == "production" {
		return slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level, ReplaceAttr: maskLogAttr})
	}
	return tint.NewTextHandler(w, &tint.Options{
		Level:       level,
		ReplaceAttr: maskLogAttr,
		NoColor:     !color,
	})
}

func validateJWTSecret(env, secret string) error {
	if secret == "" {
		return fmt.Errorf("JWT_SECRET environment variable is not set")
	}
	if env == "production" && len(secret) < 32 {
		return fmt.Errorf("JWT_SECRET must be at least 32 bytes in production")
	}
	return nil
}

func validateCORSOrigin(env, origin string) error {
	if env != "production" {
		return nil
	}
	if origin == "" {
		return fmt.Errorf("CORS_ORIGIN must be set explicitly in production")
	}
	if origin == "*" {
		return fmt.Errorf("CORS_ORIGIN=* is not allowed in production")
	}
	return nil
}

// validateS3Bucket refuses production without S3_BUCKET: blob.NewStore falls
// back to the local ./uploads directory when the bucket is empty, which loses
// attachments on pod restart and is not shared between replicas.
func validateS3Bucket(env, bucket string) error {
	if env != "production" {
		return nil
	}
	if strings.TrimSpace(bucket) == "" {
		return fmt.Errorf("S3_BUCKET must be set in production")
	}
	return nil
}

// handlerLiveness answers 200 while the process serves HTTP. It does not
// touch the database, so a database outage does not fail the liveness probe
// and restart every API pod; readiness (handlerReadiness) reports it.
func (cfg *apiConfig) handlerLiveness(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func (cfg *apiConfig) handlerReadiness(w http.ResponseWriter, r *http.Request) {
	if err := cfg.sqlDB.PingContext(r.Context()); err != nil {
		cfg.respondWithError(w, r, http.StatusServiceUnavailable, "database unreachable", err)
		return
	}

	w.Header().Add("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

// SetupRouter registers all HTTP routes, middlewares, and returns the top-level http.Handler.
func (cfg *apiConfig) SetupRouter() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /metrics", promhttp.Handler())

	mux.HandleFunc("GET /debug/pprof/", cfg.middlewareRequireRole("senior", func(w http.ResponseWriter, r *http.Request, user database.User) {
		pprof.Index(w, r)
	}))
	mux.HandleFunc("GET /debug/pprof/profile", cfg.middlewareRequireRole("senior", func(w http.ResponseWriter, r *http.Request, user database.User) {
		pprof.Profile(w, r)
	}))

	mux.HandleFunc("GET /api/livez", cfg.handlerLiveness)
	mux.HandleFunc("GET /api/healthz", cfg.handlerReadiness)
	mux.HandleFunc("GET /api/password-policy", cfg.handlerPasswordPolicy)

	mux.HandleFunc("POST /api/users", cfg.middlewareRequireRole("admin", cfg.handlerUsersCreate))
	mux.HandleFunc("GET /api/users", cfg.middlewareAuth(cfg.handlerUsersGet))
	mux.HandleFunc("GET /api/users/list", cfg.middlewareRequireRole("junior", cfg.handlerUsersList))
	mux.HandleFunc("PUT /api/users/{id}/role", cfg.middlewareRequireRole("admin", cfg.handlerUsersUpdateRole))
	mux.HandleFunc("POST /api/users/change-password", cfg.middlewareAuthRateLimit(limitCredentialsIP, cfg.handlerChangeInitialPassword))
	mux.HandleFunc("POST /api/users/forgot-password", cfg.middlewareAuthRateLimit(limitRecoveryIP, cfg.handlerForgotPassword))
	mux.HandleFunc("POST /api/users/reset-password", cfg.middlewareAuthRateLimit(limitRecoveryIP, cfg.handlerResetPassword))

	mux.HandleFunc("POST /api/login", cfg.middlewareAuthRateLimit(limitCredentialsIP, cfg.handlerLogin))
	mux.HandleFunc("POST /api/refresh", cfg.middlewareAuthRateLimit(limitSessionIP, cfg.handlerRefresh))
	mux.HandleFunc("POST /api/revoke", cfg.middlewareAuthRateLimit(limitSessionIP, cfg.handlerRevoke))

	mux.HandleFunc("POST /api/tickets", cfg.middlewareAuth(cfg.handlerTicketsCreate))
	mux.HandleFunc("GET /api/tickets", cfg.middlewareAuth(cfg.handlerTicketsGet))
	mux.HandleFunc("GET /api/trash", cfg.middlewareAuth(cfg.handlerTicketsTrashList))
	mux.HandleFunc("GET /api/tickets/{id}", cfg.middlewareAuth(cfg.handlerTicketsGetByID))
	mux.HandleFunc("POST /api/tickets/suggest-category", cfg.middlewareAuth(cfg.handlerTicketsSuggestCategory))
	mux.HandleFunc("PUT /api/tickets/{id}/assign", cfg.middlewareRequireRole("junior", cfg.handlerTicketsAssign))
	mux.HandleFunc("PUT /api/tickets/{id}/unassign", cfg.middlewareRequireRole("junior", cfg.handlerTicketsUnassign))
	mux.HandleFunc("PUT /api/tickets/{id}/suspend", cfg.middlewareRequireRole("junior", cfg.handlerTicketsSuspend))
	mux.HandleFunc("PUT /api/tickets/{id}/force_assign", cfg.middlewareRequireRole("senior", cfg.handlerTicketsForceAssign))
	mux.HandleFunc("GET /api/tickets/{id}/logs", cfg.middlewareAuth(cfg.handlerAuditLogsGet))
	mux.HandleFunc("POST /api/tickets/{id}/comments", cfg.middlewareAuth(cfg.handlerCommentsCreate))
	mux.HandleFunc("GET /api/tickets/{id}/comments", cfg.middlewareAuth(cfg.handlerCommentsGet))
	mux.HandleFunc("POST /api/tickets/{id}/attachments", cfg.middlewareAuth(cfg.handlerAttachmentsCreate))
	mux.HandleFunc("GET /api/tickets/{id}/attachments", cfg.middlewareAuth(cfg.handlerAttachmentsGet))
	mux.HandleFunc("GET /api/attachments/{id}/file", cfg.middlewareAuth(cfg.handlerAttachmentFile))
	mux.HandleFunc("POST /api/tickets/{id}/handover", cfg.middlewareRequireRole("junior", cfg.handlerHandoversCreate))
	mux.HandleFunc("PUT /api/tickets/{id}/resume", cfg.middlewareRequireRole("junior", cfg.handlerTicketsResume))
	mux.HandleFunc("PUT /api/tickets/{id}/resolve", cfg.middlewareRequireRole("junior", cfg.handlerTicketsResolve))
	mux.HandleFunc("PUT /api/tickets/{id}/client_approve", cfg.middlewareAuth(cfg.handlerTicketsClientApprove))
	mux.HandleFunc("PUT /api/tickets/{id}/close", cfg.middlewareRequireRole("senior", cfg.handlerTicketsClose))
	mux.HandleFunc("DELETE /api/tickets/{id}", cfg.middlewareAuth(cfg.handlerTicketsDelete))
	mux.HandleFunc("PUT /api/tickets/{id}/trash", cfg.middlewareAuth(cfg.handlerTicketsDelete))
	mux.HandleFunc("PUT /api/tickets/{id}/restore", cfg.middlewareAuth(cfg.handlerTicketsRestore))
	mux.HandleFunc("DELETE /api/tickets/{id}/permanent", cfg.middlewareAuth(cfg.handlerTicketsPermanentDelete))
	mux.HandleFunc("PUT /api/tickets/{id}/permanent", cfg.middlewareAuth(cfg.handlerTicketsPermanentDelete))

	mux.HandleFunc("GET /api/settings", cfg.middlewareRequireRole("senior", cfg.handlerGetGlobalSettings))
	mux.HandleFunc("PUT /api/settings/{key}", cfg.middlewareRequireRole("senior", cfg.handlerUpdateGlobalSetting))

	mux.HandleFunc("GET /api/sla", cfg.middlewareRequireRole("senior", cfg.handlerGetSLASettings))
	mux.HandleFunc("PUT /api/sla/{priority}", cfg.middlewareRequireRole("senior", cfg.handlerUpdateSLA))

	mux.HandleFunc("GET /api/analytics/overview", cfg.middlewareRequireRole("senior", cfg.handlerAnalyticsOverview))
	mux.HandleFunc("GET /api/analytics/technician/{id}", cfg.middlewareAuth(cfg.handlerAnalyticsTechnician))

	mux.HandleFunc("POST /api/routing-rules", cfg.middlewareRequireRole("senior", cfg.handlerRoutingRulesCreate))
	mux.HandleFunc("GET /api/routing-rules", cfg.middlewareRequireRole("junior", cfg.handlerRoutingRulesGet))
	mux.HandleFunc("DELETE /api/routing-rules/{id}", cfg.middlewareRequireRole("senior", cfg.handlerRoutingRulesDelete))

	mux.HandleFunc("POST /api/vip-routing", cfg.middlewareRequireRole("admin", cfg.handlerVIPRoutingCreate))
	mux.HandleFunc("GET /api/vip-routing", cfg.middlewareRequireRole("admin", cfg.handlerVIPRoutingGetAll))
	mux.HandleFunc("DELETE /api/vip-routing/{id}", cfg.middlewareRequireRole("admin", cfg.handlerVIPRoutingDelete))

	mux.HandleFunc("GET /api/role-limits", cfg.middlewareRequireRole("junior", cfg.handlerRoleLimitsGet))
	mux.HandleFunc("PUT /api/role-limits/{role}", cfg.middlewareRequireRole("admin", cfg.handlerRoleLimitsUpdate))

	mux.HandleFunc("GET /api/handovers/pending", cfg.middlewareAuth(cfg.handlerHandoversPending))
	mux.HandleFunc("GET /api/handovers/all", cfg.middlewareRequireRole("senior", cfg.handlerHandoversGetAllPending))
	mux.HandleFunc("POST /api/handovers/{id}/respond", cfg.middlewareAuth(cfg.handlerHandoversRespond))
	mux.HandleFunc("PUT /api/handovers/{id}/admin_resolve", cfg.middlewareRequireRole("senior", cfg.handlerHandoversAdminResolve))

	return otelhttp.NewHandler(cfg.middlewareCors(middlewareRequestID(cfg.middlewareMetrics(mux, middlewareLogger(cfg.Logger, cfg.trustedProxies, middlewareSecurityHeaders(mux))))), "remedylog-api")
}
