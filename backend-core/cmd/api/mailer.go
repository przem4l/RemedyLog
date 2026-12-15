package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

type mailSender interface {
	SendPasswordReset(ctx context.Context, to, resetURL string) error
	SendTicketNotice(ctx context.Context, to, subject, body string) error
}

// smtpTLSMode is the SMTP_TLS setting.
type smtpTLSMode string

const (
	// smtpTLSOpportunistic (SMTP_TLS unset) upgrades with STARTTLS when the
	// server offers it and sends in plain text otherwise. Compose with
	// Mailpit relies on this.
	smtpTLSOpportunistic smtpTLSMode = ""
	// smtpTLSStartTLS requires STARTTLS; the send fails without it.
	smtpTLSStartTLS smtpTLSMode = "starttls"
	// smtpTLSImplicit dials TLS from the first byte (usually port 465).
	smtpTLSImplicit smtpTLSMode = "tls"
	// smtpTLSNone never uses TLS, even when the server offers STARTTLS.
	smtpTLSNone smtpTLSMode = "none"
)

// smtpDefaultTimeout bounds one send when the caller's context has no
// deadline.
const smtpDefaultTimeout = 30 * time.Second

// smtpConfig is the validated SMTP_* environment. It holds the password:
// String and LogValue redact it, so do not add other ways to print it.
type smtpConfig struct {
	host     string
	port     string
	from     string
	username string
	password string
	tlsMode  smtpTLSMode
}

func (c smtpConfig) String() string {
	auth := "none"
	if c.username != "" {
		auth = "plain"
	}
	mode := string(c.tlsMode)
	if mode == "" {
		mode = "opportunistic"
	}
	return fmt.Sprintf("smtp://%s (tls=%s auth=%s)", net.JoinHostPort(c.host, c.port), mode, auth)
}

func (c smtpConfig) LogValue() slog.Value {
	return slog.StringValue(c.String())
}

// smtpConfigFromEnv reads SMTP_HOST, SMTP_PORT, SMTP_FROM, SMTP_USERNAME,
// SMTP_PASSWORD and SMTP_TLS. SMTP_PORT is a port number (1-65535) and
// defaults to 1025. It returns enabled=false and no error when SMTP_HOST is
// empty. Errors never contain the password.
func smtpConfigFromEnv(getenv func(string) string) (smtpConfig, bool, error) {
	cfg := smtpConfig{
		host:     strings.TrimSpace(getenv("SMTP_HOST")),
		port:     strings.TrimSpace(getenv("SMTP_PORT")),
		from:     strings.TrimSpace(getenv("SMTP_FROM")),
		username: strings.TrimSpace(getenv("SMTP_USERNAME")),
		password: getenv("SMTP_PASSWORD"),
	}
	if cfg.host == "" {
		return smtpConfig{}, false, nil
	}
	if strings.ContainsAny(cfg.host, "\r\n") {
		return smtpConfig{}, false, errors.New("SMTP_HOST is invalid")
	}
	if cfg.port == "" {
		cfg.port = "1025"
	}
	port, err := strconv.ParseUint(cfg.port, 10, 16)
	if err != nil || port == 0 {
		return smtpConfig{}, false, errors.New("SMTP_PORT must be an integer from 1 to 65535")
	}
	cfg.port = strconv.FormatUint(port, 10)
	if cfg.from == "" {
		return smtpConfig{}, false, errors.New("SMTP_FROM is required")
	}
	if strings.ContainsAny(cfg.from, "\r\n") {
		return smtpConfig{}, false, errors.New("SMTP_FROM is invalid")
	}
	if (cfg.username == "") != (cfg.password == "") {
		return smtpConfig{}, false, errors.New("SMTP_USERNAME and SMTP_PASSWORD must be set together")
	}
	switch mode := smtpTLSMode(strings.ToLower(strings.TrimSpace(getenv("SMTP_TLS")))); mode {
	case smtpTLSOpportunistic, smtpTLSStartTLS, smtpTLSImplicit, smtpTLSNone:
		cfg.tlsMode = mode
	default:
		return smtpConfig{}, false, errors.New("SMTP_TLS must be starttls, tls, none or empty")
	}
	if cfg.tlsMode == smtpTLSNone && cfg.username != "" && !smtpIsLocalhost(cfg.host) {
		return smtpConfig{}, false, errors.New("SMTP_TLS=none with SMTP_USERNAME would send the password in plain text; use starttls or tls")
	}
	return cfg, true, nil
}

// smtpIsLocalhost matches the hosts net/smtp PlainAuth accepts without TLS.
func smtpIsLocalhost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

type smtpMailer struct {
	cfg  smtpConfig
	addr string
	// Test seams, unset in production: rootCAs replaces the system pool,
	// dialAddr replaces addr for the TCP dial only (TLS ServerName and
	// PlainAuth still use cfg.host), timeout replaces smtpDefaultTimeout,
	// afterCancelClose runs in the cancel callback after the close.
	rootCAs          *x509.CertPool
	dialAddr         string
	timeout          time.Duration
	afterCancelClose func()
}

func newSMTPMailerFromConfig(cfg smtpConfig) *smtpMailer {
	return &smtpMailer{cfg: cfg, addr: net.JoinHostPort(cfg.host, cfg.port)}
}

func (m *smtpMailer) SendPasswordReset(ctx context.Context, to, resetURL string) error {
	return m.send(ctx, to, passwordResetMessage(m.cfg.from, to, resetURL))
}

func (m *smtpMailer) SendTicketNotice(ctx context.Context, to, subject, body string) error {
	return m.send(ctx, to, ticketNoticeMessage(m.cfg.from, to, subject, body))
}

func (m *smtpMailer) tlsConfig() *tls.Config {
	return &tls.Config{
		ServerName: m.cfg.host,
		RootCAs:    m.rootCAs,
		MinVersion: tls.VersionTLS12,
	}
}

// send runs one SMTP session bounded by ctx: the dial uses ctx, the
// connection deadline is ctx's deadline (or the default timeout), and the
// connection is closed as soon as ctx is done. send returns only after that
// close has finished, so nothing outlives the call.
func (m *smtpMailer) send(ctx context.Context, to string, msg []byte) error {
	to = strings.TrimSpace(to)
	if to == "" || strings.ContainsAny(to, "\r\n") {
		return errors.New("invalid recipient")
	}
	if _, ok := ctx.Deadline(); !ok {
		timeout := m.timeout
		if timeout <= 0 {
			timeout = smtpDefaultTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	err := m.session(ctx, to, msg)
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		// The conn deadline equals ctx's deadline and can fire just before
		// ctx reports it.
		return context.DeadlineExceeded
	}
	return err
}

func (m *smtpMailer) session(ctx context.Context, to string, msg []byte) error {
	addr := m.addr
	if m.dialAddr != "" {
		addr = m.dialAddr
	}
	dialer := &net.Dialer{}
	var conn net.Conn
	var err error
	if m.cfg.tlsMode == smtpTLSImplicit {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: m.tlsConfig()}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	// When ctx ends, close the TCP connection so a blocked read or write
	// returns. For implicit TLS close the net.Conn under the *tls.Conn:
	// tls.Conn.Close first writes a close_notify alert, which can block.
	// session waits for a started callback, so nothing outlives send.
	callbackDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(callbackDone)
		if tc, ok := conn.(*tls.Conn); ok {
			_ = tc.NetConn().Close()
		} else {
			_ = conn.Close()
		}
		if m.afterCancelClose != nil {
			m.afterCancelClose()
		}
	})
	defer func() {
		if !stop() {
			<-callbackDone
		}
	}()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			_ = conn.Close()
			return fmt.Errorf("smtp deadline: %w", err)
		}
	}

	c, err := smtp.NewClient(conn, m.cfg.host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp greeting: %w", err)
	}
	defer func() { _ = c.Close() }()

	if err := c.Hello("localhost"); err != nil {
		return fmt.Errorf("smtp hello: %w", err)
	}
	switch m.cfg.tlsMode {
	case smtpTLSStartTLS, smtpTLSOpportunistic:
		offered, _ := c.Extension("STARTTLS")
		if !offered && m.cfg.tlsMode == smtpTLSStartTLS {
			return errors.New("smtp: server does not offer STARTTLS and SMTP_TLS=starttls")
		}
		if offered {
			if err := c.StartTLS(m.tlsConfig()); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}
	if m.cfg.username != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("smtp: server does not offer AUTH")
		}
		// PlainAuth refuses to send credentials without TLS unless the
		// host is localhost.
		if err := c.Auth(smtp.PlainAuth("", m.cfg.username, m.cfg.password, m.cfg.host)); err != nil {
			// Keep only the reply code: a server may echo the AUTH PLAIN
			// argument (base64 of the password) in its reply text.
			var reply *textproto.Error
			if errors.As(err, &reply) {
				return fmt.Errorf("smtp auth: %d", reply.Code)
			}
			// A reply line without a 3-digit code comes back whole in a
			// ProtocolError, echoed credentials included.
			var protoErr textproto.ProtocolError
			if errors.As(err, &protoErr) {
				return errors.New("smtp auth: protocol error")
			}
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(m.cfg.from); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if err := c.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

func passwordResetMessage(from, to, resetURL string) []byte {
	body := "Reset your RemedyLog password:\r\n\r\n" +
		resetURL +
		"\r\n\r\nThis link expires in 1 hour. If you did not request this, you can ignore this email.\r\n"
	return []byte(
		"From: " + from + "\r\n" +
			"To: " + to + "\r\n" +
			"Subject: Reset your RemedyLog password\r\n" +
			"MIME-Version: 1.0\r\n" +
			"Content-Type: text/plain; charset=UTF-8\r\n" +
			"\r\n" +
			body,
	)
}

func appOrigin(corsOrigin, publicURL string) string {
	for _, candidate := range []string{corsOrigin, publicURL} {
		origin := strings.TrimRight(strings.TrimSpace(candidate), "/")
		if origin == "" || origin == "*" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			continue
		}
		return origin
	}
	return "http://localhost:8081"
}

func resetPasswordURL(origin, token string) string {
	return origin + "/reset-password?token=" + url.QueryEscape(token)
}

func ticketNoticeMessage(from, to, subject, body string) []byte {
	subject = headerSafe(subject)
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")
	return []byte(
		"From: " + from + "\r\n" +
			"To: " + to + "\r\n" +
			"Subject: " + subject + "\r\n" +
			"MIME-Version: 1.0\r\n" +
			"Content-Type: text/plain; charset=UTF-8\r\n" +
			"\r\n" +
			body,
	)
}

func headerSafe(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func (cfg *apiConfig) ticketPageURL(id uuid.UUID) string {
	return appOrigin(cfg.CorsOrigin, cfg.PublicURL) + "/tickets/" + id.String()
}

func (cfg *apiConfig) notifyUserTicket(ctx context.Context, recipientID, actorID uuid.UUID, subject, body string) {
	if cfg.Mailer == nil || recipientID == actorID {
		return
	}
	user, err := cfg.DB.GetUserById(ctx, recipientID)
	if err != nil {
		if cfg.Logger != nil {
			cfg.Logger.Error("couldn't load ticket mail recipient", "error", err)
		}
		return
	}
	if err := cfg.Mailer.SendTicketNotice(ctx, user.Email, subject, body); err != nil && cfg.Logger != nil {
		cfg.Logger.Error("couldn't send ticket mail", "error", err)
	}
}

func (cfg *apiConfig) notifyAssigned(ctx context.Context, ticket database.Ticket, actorID uuid.UUID) {
	if !ticket.AssignedTo.Valid {
		return
	}
	link := cfg.ticketPageURL(ticket.ID)
	title := headerSafe(ticket.Title)
	body := "A ticket was assigned to you.\r\n\r\n" + title + "\r\n\r\n" + link + "\r\n"
	cfg.notifyUserTicket(ctx, ticket.AssignedTo.UUID, actorID, "Ticket assigned to you", body)
}

func (cfg *apiConfig) notifyAssignedID(ctx context.Context, ticketID, assigneeID, actorID uuid.UUID) {
	if cfg.Mailer == nil || assigneeID == actorID {
		return
	}
	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		ticket = database.Ticket{ID: ticketID, Title: "Ticket"}
	}
	ticket.AssignedTo = uuid.NullUUID{UUID: assigneeID, Valid: true}
	cfg.notifyAssigned(ctx, ticket, actorID)
}

func (cfg *apiConfig) notifyComment(ctx context.Context, ticket database.Ticket, authorID uuid.UUID) {
	var recipientID uuid.UUID
	if authorID == ticket.UserID {
		if !ticket.AssignedTo.Valid {
			return
		}
		recipientID = ticket.AssignedTo.UUID
	} else {
		recipientID = ticket.UserID
	}
	link := cfg.ticketPageURL(ticket.ID)
	title := headerSafe(ticket.Title)
	body := "There is a new comment on a ticket.\r\n\r\n" + title + "\r\n\r\n" + link + "\r\n"
	cfg.notifyUserTicket(ctx, recipientID, authorID, "New comment on a ticket", body)
}

func (cfg *apiConfig) sendPasswordResetMail(ctx context.Context, to, rawToken string) {
	if cfg.Mailer == nil {
		if cfg.Logger != nil {
			cfg.Logger.Warn("password reset mail skipped: smtp not configured")
		}
		return
	}
	resetURL := resetPasswordURL(appOrigin(cfg.CorsOrigin, cfg.PublicURL), rawToken)
	if err := cfg.Mailer.SendPasswordReset(ctx, to, resetURL); err != nil {
		if cfg.Logger != nil {
			cfg.Logger.Error("couldn't send password reset mail", "error", err)
		}
	}
}
