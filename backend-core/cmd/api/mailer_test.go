package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"go.uber.org/mock/gomock"
)

func TestAppOrigin(t *testing.T) {
	cases := []struct {
		cors, public, want string
	}{
		{"https://remedylog.example.com", "", "https://remedylog.example.com"},
		{"*", "http://localhost:8081", "http://localhost:8081"},
		{"*", "", "http://localhost:8081"},
		{"", "http://localhost:8081/", "http://localhost:8081"},
	}
	for _, tc := range cases {
		got := appOrigin(tc.cors, tc.public)
		if got != tc.want {
			t.Errorf("appOrigin(%q, %q) = %q, want %q", tc.cors, tc.public, got, tc.want)
		}
	}
}

func TestResetPasswordURL(t *testing.T) {
	got := resetPasswordURL("http://localhost:8081", "a b")
	want := "http://localhost:8081/reset-password?token=a+b"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestPasswordResetMessage(t *testing.T) {
	msg := string(passwordResetMessage("noreply@remedylog.local", "user@example.com", "http://localhost:8081/reset-password?token=abc"))
	if !strings.Contains(msg, "http://localhost:8081/reset-password?token=abc") {
		t.Fatalf("missing reset link: %s", msg)
	}
	if !strings.Contains(msg, "Subject: Reset your RemedyLog password") {
		t.Fatalf("missing subject: %s", msg)
	}
}

func TestTicketNoticeMessage(t *testing.T) {
	msg := string(ticketNoticeMessage("noreply@remedylog.local", "tech@example.com", "Ticket assigned to you", "A ticket was assigned to you.\nhttp://localhost:8081/tickets/abc"))
	if !strings.Contains(msg, "Subject: Ticket assigned to you") {
		t.Fatalf("missing subject: %s", msg)
	}
	if !strings.Contains(msg, "/tickets/abc") {
		t.Fatalf("missing ticket link: %s", msg)
	}
}

func TestSMTPConfigFromEnv(t *testing.T) {
	base := map[string]string{"SMTP_HOST": "smtp.example.com", "SMTP_FROM": "noreply@remedylog.local"}
	with := func(kv ...string) map[string]string {
		env := map[string]string{}
		for k, v := range base {
			env[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			env[kv[i]] = kv[i+1]
		}
		return env
	}
	const pass = "hunter2-smtp"
	cases := []struct {
		name    string
		env     map[string]string
		enabled bool
		wantErr string
		mode    smtpTLSMode
		port    string
	}{
		{name: "no host disables mail", env: map[string]string{"SMTP_FROM": "x@y"}},
		{name: "compose mailpit", env: map[string]string{"SMTP_HOST": "mailpit", "SMTP_PORT": "1025", "SMTP_FROM": "noreply@remedylog.local"}, enabled: true, port: "1025"},
		{name: "port defaults to 1025", env: with(), enabled: true, port: "1025"},
		{name: "port 65535", env: with("SMTP_PORT", "65535"), enabled: true, port: "65535"},
		{name: "port 1", env: with("SMTP_PORT", " 1 "), enabled: true, port: "1"},
		{name: "port 0", env: with("SMTP_PORT", "0"), wantErr: "SMTP_PORT must be"},
		{name: "port above range", env: with("SMTP_PORT", "65536"), wantErr: "SMTP_PORT must be"},
		{name: "port negative", env: with("SMTP_PORT", "-25"), wantErr: "SMTP_PORT must be"},
		{name: "port with sign", env: with("SMTP_PORT", "+25"), wantErr: "SMTP_PORT must be"},
		{name: "port not a number", env: with("SMTP_PORT", "smtp"), wantErr: "SMTP_PORT must be"},
		{name: "from required", env: with("SMTP_FROM", " "), wantErr: "SMTP_FROM is required"},
		{name: "from with CRLF", env: with("SMTP_FROM", "a@b\r\nBcc: c@d"), wantErr: "SMTP_FROM is invalid"},
		{name: "starttls", env: with("SMTP_TLS", "starttls", "SMTP_PORT", "587"), enabled: true, mode: smtpTLSStartTLS, port: "587"},
		{name: "tls case-insensitive", env: with("SMTP_TLS", " TLS ", "SMTP_PORT", "465"), enabled: true, mode: smtpTLSImplicit, port: "465"},
		{name: "none", env: with("SMTP_TLS", "none"), enabled: true, mode: smtpTLSNone, port: "1025"},
		{name: "unknown tls value", env: with("SMTP_TLS", "ssl"), wantErr: "SMTP_TLS must be"},
		{name: "username without password", env: with("SMTP_USERNAME", "u"), wantErr: "set together"},
		{name: "password without username", env: with("SMTP_PASSWORD", pass), wantErr: "set together"},
		{name: "credentials with starttls", env: with("SMTP_TLS", "starttls", "SMTP_USERNAME", "u", "SMTP_PASSWORD", pass), enabled: true, mode: smtpTLSStartTLS, port: "1025"},
		{name: "credentials in plain text to remote host", env: with("SMTP_TLS", "none", "SMTP_USERNAME", "u", "SMTP_PASSWORD", pass), wantErr: "plain text"},
		{name: "credentials in plain text to localhost", env: map[string]string{"SMTP_HOST": "localhost", "SMTP_FROM": "x@y", "SMTP_TLS": "none", "SMTP_USERNAME": "u", "SMTP_PASSWORD": pass}, enabled: true, mode: smtpTLSNone, port: "1025"},
		{name: "credentials in plain text to 127.0.0.1", env: map[string]string{"SMTP_HOST": "127.0.0.1", "SMTP_FROM": "x@y", "SMTP_TLS": "none", "SMTP_USERNAME": "u", "SMTP_PASSWORD": pass}, enabled: true, mode: smtpTLSNone, port: "1025"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, enabled, err := smtpConfigFromEnv(func(k string) string { return tc.env[k] })
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if strings.Contains(err.Error(), pass) {
					t.Fatalf("error leaks the password: %v", err)
				}
				if enabled {
					t.Fatal("enabled with a config error")
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if enabled != tc.enabled {
				t.Fatalf("enabled = %v, want %v", enabled, tc.enabled)
			}
			if !enabled {
				return
			}
			if cfg.tlsMode != tc.mode || cfg.port != tc.port {
				t.Fatalf("mode=%q port=%q, want %q %q", cfg.tlsMode, cfg.port, tc.mode, tc.port)
			}
		})
	}
}

func TestSMTPConfigNeverPrintsPassword(t *testing.T) {
	const pass = "hunter2-smtp"
	env := map[string]string{"SMTP_HOST": "smtp.example.com", "SMTP_FROM": "x@y", "SMTP_TLS": "starttls", "SMTP_USERNAME": "u", "SMTP_PASSWORD": pass}
	cfg, _, err := smtpConfigFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("smtp", "cfg", cfg)
	mailer := newSMTPMailerFromConfig(cfg)
	for _, out := range []string{buf.String(), fmt.Sprint(cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%v", mailer.cfg)} {
		if strings.Contains(out, pass) {
			t.Fatalf("password printed: %s", out)
		}
	}
}

// TestRunRefusesInvalidSMTPConfig proves run() validates SMTP_* through
// smtpConfigFromEnv and stops before the database is opened.
func TestRunRefusesInvalidSMTPConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	restoreRunGlobals(t)
	t.Setenv("ENV", "development")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("PORT", "0")
	// Nothing listens here: if the SMTP check were skipped, run() would fail
	// later on the database with a different error.
	t.Setenv("DB_URL", "postgres://smtp:smtp@127.0.0.1:1/smtp?sslmode=disable&connect_timeout=1")
	t.Setenv("ML_URL", "http://127.0.0.1:1")
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("CORS_ORIGIN", "")
	t.Setenv("TRUSTED_PROXY_CIDRS", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "127.0.0.1:1")
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "noreply@example.com")
	t.Setenv("SMTP_USERNAME", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("SMTP_TLS", "bogus")
	err := run()
	if err == nil || !strings.Contains(err.Error(), "smtp:") || !strings.Contains(err.Error(), "SMTP_TLS") {
		t.Fatalf("run() = %v, want an smtp: SMTP_TLS error", err)
	}
}

func testAPILogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestNotifyUserTicket(t *testing.T) {
	actorID := uuid.New()
	recipientID := uuid.New()
	recipient := database.User{ID: recipientID, Email: "tech@ghost.local"}

	t.Run("skips self", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, Logger: testAPILogger()}

		cfg.notifyUserTicket(context.Background(), actorID, actorID, "Ticket assigned to you", "body")

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("nil mailer does not crash", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: db, Logger: testAPILogger()}

		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		cfg.notifyUserTicket(context.Background(), recipientID, actorID, "Ticket assigned to you", "body")
	})

	t.Run("smtp error is best effort", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), recipientID).Return(recipient, nil).Times(1)
		mailer := &stubMailer{err: errors.New("smtp down")}
		cfg := &apiConfig{DB: db, Mailer: mailer, Logger: testAPILogger()}

		cfg.notifyUserTicket(context.Background(), recipientID, actorID, "Ticket assigned to you", "body")

		if mailer.calls != 1 {
			t.Errorf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != recipient.Email {
			t.Errorf("mail to = %q", mailer.to)
		}
	})

	t.Run("sends to recipient", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), recipientID).Return(recipient, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, CorsOrigin: "http://localhost:8081"}

		cfg.notifyUserTicket(context.Background(), recipientID, actorID, "Ticket assigned to you", "body")

		if mailer.calls != 1 {
			t.Fatalf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != recipient.Email {
			t.Errorf("mail to = %q", mailer.to)
		}
		if !strings.Contains(mailer.url, "Ticket assigned to you") {
			t.Errorf("notice = %q", mailer.url)
		}
	})
}

func TestNotifyAssignedSkipsUnassignedAndSelf(t *testing.T) {
	actorID := uuid.New()
	assigneeID := uuid.New()
	ticket := database.Ticket{
		ID:         uuid.New(),
		Title:      "VPN is down",
		AssignedTo: uuid.NullUUID{UUID: assigneeID, Valid: true},
	}

	t.Run("unassigned is no-op", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		cfg.notifyAssigned(context.Background(), database.Ticket{ID: ticket.ID, Title: ticket.Title}, actorID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("skips when actor is assignee", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		cfg.notifyAssigned(context.Background(), ticket, assigneeID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})
}

func TestNotifyCommentSkipsSelf(t *testing.T) {
	ownerID := uuid.New()
	techID := uuid.New()
	ticketID := uuid.New()
	ticket := database.Ticket{
		ID:         ticketID,
		UserID:     ownerID,
		Title:      "Printer jam",
		AssignedTo: uuid.NullUUID{UUID: techID, Valid: true},
	}
	owner := database.User{ID: ownerID, Email: "client@ghost.local"}
	tech := database.User{ID: techID, Email: "junior@ghost.local"}

	t.Run("owner comments notifies assignee", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), techID).Return(tech, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, CorsOrigin: "http://localhost:8081"}

		cfg.notifyComment(context.Background(), ticket, ownerID)

		if mailer.calls != 1 {
			t.Fatalf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != tech.Email {
			t.Errorf("mail to = %q, want assignee", mailer.to)
		}
	})

	t.Run("assignee comments notifies owner", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		db.EXPECT().GetUserById(gomock.Any(), ownerID).Return(owner, nil).Times(1)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer, CorsOrigin: "http://localhost:8081"}

		cfg.notifyComment(context.Background(), ticket, techID)

		if mailer.calls != 1 {
			t.Fatalf("mailer calls = %d, want 1", mailer.calls)
		}
		if mailer.to != owner.Email {
			t.Errorf("mail to = %q, want owner", mailer.to)
		}
	})

	t.Run("owner comments on unassigned ticket is no-op", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}
		unassigned := ticket
		unassigned.AssignedTo = uuid.NullUUID{}

		cfg.notifyComment(context.Background(), unassigned, ownerID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("owner who is also assignee skips self", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}
		selfAssigned := ticket
		selfAssigned.AssignedTo = uuid.NullUUID{UUID: ownerID, Valid: true}

		cfg.notifyComment(context.Background(), selfAssigned, ownerID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})
}

func TestNotifyAssignedIDSkipsSelfAndNilMailer(t *testing.T) {
	actorID := uuid.New()
	assigneeID := uuid.New()
	ticketID := uuid.New()

	t.Run("skips when actor is assignee", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		mailer := &stubMailer{}
		cfg := &apiConfig{DB: db, Mailer: mailer}

		cfg.notifyAssignedID(context.Background(), ticketID, actorID, actorID)

		if mailer.calls != 0 {
			t.Errorf("mailer calls = %d, want 0", mailer.calls)
		}
	})

	t.Run("nil mailer does not crash", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := database.NewMockQuerier(ctrl)
		cfg := &apiConfig{DB: db}

		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		cfg.notifyAssignedID(context.Background(), ticketID, assigneeID, actorID)
	})
}
