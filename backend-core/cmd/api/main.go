package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	"gopkg.in/natefinch/lumberjack.v2"
)

// dbPinger is satisfied by *sql.DB; narrow interface keeps readiness tests mockable (Boot.dev DI).
type dbPinger interface {
	PingContext(ctx context.Context) error
}

type apiConfig struct {
	DB          database.Querier
	MLClient    mlclient.MLClient
	sqlDB       dbPinger
	runTx       txRunner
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
	ActiveTicketsGauge         prometheus.Gauge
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

	sensitiveKeys := []string{"password", "key", "api_key", "apikey", "secret", "pin", "creditcardno", "old_password", "new_password", "user", "token", "refresh_token", "access_token", "authorization", "reset_token"}

	opts := &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if slices.Contains(sensitiveKeys, a.Key) {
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
		},
	}

	env := os.Getenv("ENV")
	if env == "" {
		env = "development"
	}

	var handler slog.Handler
	if env == "production" {
		rotatingWriter := &lumberjack.Logger{
			Filename:   "logs/remedylog.json",
			MaxSize:    10,
			MaxBackups: 3,
			MaxAge:     28,
		}
		stderrOpts := *opts
		stderrOpts.Level = slog.LevelDebug
		fileOpts := *opts
		fileOpts.Level = slog.LevelInfo
		handler = slog.NewMultiHandler(
			slog.NewJSONHandler(os.Stderr, &stderrOpts),
			slog.NewJSONHandler(rotatingWriter, &fileOpts),
		)
	} else {
		devOpts := *opts
		devOpts.Level = slog.LevelDebug
		handler = tint.NewTextHandler(os.Stderr, &tint.Options{
			Level:       devOpts.Level,
			ReplaceAttr: opts.ReplaceAttr,
			NoColor:     !isatty.IsTerminal(os.Stderr.Fd()) && !isatty.IsCygwinTerminal(os.Stderr.Fd()),
		})
	}
	logger := slog.New(handler)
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
	publicURL := strings.TrimSpace(os.Getenv("PUBLIC_URL"))

	proxies, err := parseTrustedProxies(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return err
	}

	var mailer mailSender
	smtpHost := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	if smtpHost != "" {
		built, err := newSMTPMailer(smtpHost, os.Getenv("SMTP_PORT"), os.Getenv("SMTP_FROM"))
		if err != nil {
			return fmt.Errorf("smtp: %w", err)
		}
		mailer = built
	} else {
		logger.Warn("SMTP_HOST is not set; password reset mail will not be sent")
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
	activeGauge, httpTotal, httpDuration := initMetrics()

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
		Logger:                     logger,
		JWTSecret:                  jwtSecret,
		Env:                        env,
		CorsOrigin:                 corsOrigin,
		PublicURL:                  publicURL,
		Mailer:                     mailer,
		Blobs:                      blobs,
		authLimiter:                newAuthRateLimiter(time.Now),
		trustedProxies:             proxies,
		ActiveTicketsGauge:         activeGauge,
		HTTPRequestsTotal:          httpTotal,
		HTTPRequestDurationSeconds: httpDuration,
	}

	activeTicketsCount, err := dbQueries.GetGlobalActiveTicketsCount(context.Background())
	if err == nil {
		cfg.ActiveTicketsGauge.Set(float64(activeTicketsCount))
	} else {
		logger.Error("Failed to fetch initial active tickets count", "error", err)
	}

	if seedEnabled(os.Getenv("SEED_DEMO")) {
		seedCtx, seedCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer seedCancel()
		if err := seedDemo(seedCtx, db, env, logger); err != nil {
			return fmt.Errorf("demo seed: %w", err)
		}
		activeTicketsCount, err = dbQueries.GetGlobalActiveTicketsCount(context.Background())
		if err == nil {
			cfg.ActiveTicketsGauge.Set(float64(activeTicketsCount))
		}
	}

	bootCtx, bootCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer bootCancel()
	if err := bootstrapAdmin(bootCtx, dbQueries, os.Getenv("BOOTSTRAP_ADMIN_EMAIL"), os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"), logger); err != nil {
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

	go cfg.runTrashPurgeLoop(ctx)

	select {
	case err := <-serverErr:
		if err != nil && err != http.ErrServerClosed {
			return fmt.Errorf("server error: %w", err)
		}
	case <-ctx.Done():
		logger.Info("Shutting down gracefully...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := cfg.shutdown(shutdownCtx, server); err != nil {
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

	return otelhttp.NewHandler(cfg.middlewareCors(middlewareRequestID(cfg.middlewareMetrics(middlewareLogger(cfg.Logger, cfg.trustedProxies, middlewareSecurityHeaders(mux))))), "remedylog-api")
}
