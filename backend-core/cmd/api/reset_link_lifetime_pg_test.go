package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
)

// failCreateResetToken is a Querier whose CreatePasswordResetToken fails
// without touching the database.
type failCreateResetToken struct {
	database.Querier
}

func (failCreateResetToken) CreatePasswordResetToken(context.Context, database.CreatePasswordResetTokenParams) (database.PasswordResetToken, error) {
	return database.PasswordResetToken{}, errInjected
}

// forgotLink requests a reset link for email and returns the raw token from
// the mailed URL ("" when no mail was sent). Background jobs run inline.
func (e *pgEnv) forgotLink(email string) string {
	e.t.Helper()
	mailer := &stubMailer{}
	e.cfg.Mailer = mailer
	e.cfg.runBackground = func(fn func()) { fn() }
	defer func() { e.cfg.Mailer, e.cfg.runBackground = nil, nil }()
	if code, body := e.postJSON("/api/users/forgot-password", map[string]string{"email": email}); code != http.StatusOK {
		e.t.Fatalf("forgot: status = %d; %s", code, body)
	}
	i := strings.Index(mailer.url, "token=")
	if mailer.calls == 0 || i < 0 {
		return ""
	}
	return mailer.url[i+len("token="):]
}

// TestPasswordChangeEndsPendingResetLinksPG: a reset link mailed before the
// password changed another way (first-login change, or a reset through a
// different link) no longer works.
func TestPasswordChangeEndsPendingResetLinksPG(t *testing.T) {
	env := newPGEnv(t)

	t.Run("initial change", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		link := env.forgotLink(user.Email)
		if link == "" {
			t.Fatal("no reset link mailed")
		}
		if code, body := env.postJSON("/api/users/change-password", map[string]string{
			"email": user.Email, "old_password": "Oldpass1!", "new_password": "Changed1!",
		}); code != http.StatusOK {
			t.Fatalf("change: status = %d; %s", code, body)
		}
		if code, body := env.postJSON("/api/users/reset-password", map[string]string{"token": link, "new_password": "Attacker1!"}); code != http.StatusBadRequest {
			t.Errorf("reset link mailed before the change: status = %d, want 400; %s", code, body)
		}
	})

	t.Run("reset through another link", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		link := env.forgotLink(user.Email)
		if link == "" {
			t.Fatal("no reset link mailed")
		}
		const other = "second-pending-reset-link"
		if _, err := env.q.CreatePasswordResetToken(context.Background(), database.CreatePasswordResetTokenParams{
			TokenHash: auth.HashOpaqueToken(other), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		if code, body := env.postJSON("/api/users/reset-password", map[string]string{"token": other, "new_password": "Resetpass1!"}); code != http.StatusOK {
			t.Fatalf("reset: status = %d; %s", code, body)
		}
		if code, body := env.postJSON("/api/users/reset-password", map[string]string{"token": link, "new_password": "Attacker1!"}); code != http.StatusBadRequest {
			t.Errorf("first link after a reset through the second: status = %d, want 400; %s", code, body)
		}
	})
}

// TestForgotPasswordReplaceIsAtomicPG: when the new reset token cannot be
// stored, the previous unused link is kept; the delete and the insert commit
// together or not at all.
func TestForgotPasswordReplaceIsAtomicPG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	link := env.forgotLink(user.Email)
	if link == "" {
		t.Fatal("no reset link mailed")
	}

	restore := env.injectFailure(func(q database.Querier) database.Querier { return failCreateResetToken{q} })
	second := env.forgotLink(user.Email)
	restore()
	if second != "" {
		t.Fatalf("a link was mailed although its token was not stored")
	}

	if code, body := env.postJSON("/api/users/reset-password", map[string]string{"token": link, "new_password": "Resetpass1!"}); code != http.StatusOK {
		t.Errorf("previous link after a failed replacement: status = %d, want 200; %s", code, body)
	}
}
