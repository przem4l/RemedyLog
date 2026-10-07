package main

import (
	"context"
	"errors"
	"net"
	"net/smtp"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

type mailSender interface {
	SendPasswordReset(ctx context.Context, to, resetURL string) error
	SendTicketNotice(ctx context.Context, to, subject, body string) error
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
	return m.send(ctx, to, passwordResetMessage(m.from, to, resetURL))
}

func (m *smtpMailer) SendTicketNotice(ctx context.Context, to, subject, body string) error {
	return m.send(ctx, to, ticketNoticeMessage(m.from, to, subject, body))
}

func (m *smtpMailer) send(ctx context.Context, to string, msg []byte) error {
	to = strings.TrimSpace(to)
	if to == "" || strings.ContainsAny(to, "\r\n") {
		return errors.New("invalid recipient")
	}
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
