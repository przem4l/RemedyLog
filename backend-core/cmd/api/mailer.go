package main

import (
	"context"
	"errors"
	"net"
	"net/smtp"
	"net/url"
	"strings"
)

type mailSender interface {
	SendPasswordReset(ctx context.Context, to, resetURL string) error
}

type smtpMailer struct {
	addr string
	from string
}

func newSMTPMailer(host, port, from string) (*smtpMailer, error) {
	host = strings.TrimSpace(host)
	port = strings.TrimSpace(port)
	from = strings.TrimSpace(from)
	if host == "" {
		return nil, errors.New("SMTP_HOST is required")
	}
	if port == "" {
		port = "1025"
	}
	if from == "" {
		return nil, errors.New("SMTP_FROM is required")
	}
	if strings.ContainsAny(from, "\r\n") {
		return nil, errors.New("SMTP_FROM is invalid")
	}
	return &smtpMailer{addr: net.JoinHostPort(host, port), from: from}, nil
}

func (m *smtpMailer) SendPasswordReset(ctx context.Context, to, resetURL string) error {
	to = strings.TrimSpace(to)
	if to == "" || strings.ContainsAny(to, "\r\n") {
		return errors.New("invalid recipient")
	}
	msg := passwordResetMessage(m.from, to, resetURL)
	errCh := make(chan error, 1)
	go func() {
		errCh <- smtp.SendMail(m.addr, nil, m.from, []string{to}, msg)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	}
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
