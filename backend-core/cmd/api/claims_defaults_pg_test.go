package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/przem4l/remedylog/internal/auth"
)

// TestClaimsMigrationDefaultsPG pins defaults docs/usage.md states, as they are
// after every migration on a fresh database: no user account, role caps
// junior 3 / mid 5 / senior 10 / admin 999, and business hours Mon-Fri
// 09:00-17:00 in Europe/Warsaw.
func TestClaimsMigrationDefaultsPG(t *testing.T) {
	db := openTxTestDB(t)

	var users int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if users != 0 {
		t.Fatalf("migrations created %d users, want 0", users)
	}

	wantCaps := map[string]int{"junior": 3, "mid": 5, "senior": 10, "admin": 999}
	rows, err := db.Query(`SELECT role_name, max_concurrent_tickets FROM role_settings`)
	if err != nil {
		t.Fatal(err)
	}
	gotCaps := map[string]int{}
	for rows.Next() {
		var role string
		var limit int
		if err := rows.Scan(&role, &limit); err != nil {
			t.Fatal(err)
		}
		gotCaps[role] = limit
	}
	_ = rows.Close()
	if len(gotCaps) != len(wantCaps) {
		t.Fatalf("role caps = %v, want %v", gotCaps, wantCaps)
	}
	for role, want := range wantCaps {
		if gotCaps[role] != want {
			t.Fatalf("role caps = %v, want %v", gotCaps, wantCaps)
		}
	}

	wantHours := map[string]string{
		"business_hours_start": "09:00",
		"business_hours_end":   "17:00",
		"business_days":        "1,2,3,4,5",
		"business_timezone":    "Europe/Warsaw",
	}
	for key, want := range wantHours {
		var got string
		if err := db.QueryRow(`SELECT value FROM global_settings WHERE key = $1`, key).Scan(&got); err != nil {
			t.Fatalf("setting %s: %v", key, err)
		}
		if got != want {
			t.Fatalf("setting %s = %q, want %q", key, got, want)
		}
	}
}

// TestClaimsTokenLifetimesPG pins the lifetimes docs/usage.md states: access
// JWT 1 h, refresh token 60 days, password reset link 1 h.
func TestClaimsTokenLifetimesPG(t *testing.T) {
	e := newPGEnv(t)
	e.cfg.runBackground = func(fn func()) { fn() }
	user := e.passwordUser("Claims-pass1!")

	near := func(t *testing.T, what string, got time.Time, want time.Duration) {
		t.Helper()
		if d := time.Until(got) - want; d < -time.Minute || d > time.Minute {
			t.Fatalf("%s expires in %s, want %s", what, time.Until(got).Round(time.Second), want)
		}
	}

	tokens := e.login(user.Email, "Claims-pass1!")

	claims := &jwt.RegisteredClaims{}
	if _, err := jwt.ParseWithClaims(tokens.Token, claims, func(*jwt.Token) (any, error) {
		return []byte(pgEnvJWTSecret), nil
	}); err != nil {
		t.Fatalf("parse access token: %v", err)
	}
	near(t, "access token", claims.ExpiresAt.Time, time.Hour)

	var refreshExp time.Time
	if err := e.db.QueryRow(`SELECT expires_at FROM refresh_tokens WHERE token_hash = $1`,
		auth.HashOpaqueToken(tokens.RefreshToken)).Scan(&refreshExp); err != nil {
		t.Fatalf("load refresh token: %v", err)
	}
	near(t, "refresh token", refreshExp, 60*24*time.Hour)

	if code, out := e.postJSON("/api/users/forgot-password", map[string]string{"email": user.Email}); code != http.StatusOK {
		t.Fatalf("forgot: status = %d; %s", code, out)
	}
	var resetExp time.Time
	if err := e.db.QueryRow(`SELECT expires_at FROM password_reset_tokens WHERE user_id = $1 AND used_at IS NULL`,
		user.ID).Scan(&resetExp); err != nil {
		t.Fatalf("load reset token: %v", err)
	}
	near(t, "reset link", resetExp, time.Hour)
}

// TestClaimsFirstLoginRequiresPasswordChangePG pins docs/usage.md "The first login
// requires Update password" for the bootstrap admin and for users an admin
// creates: login answers 403 until the password is changed.
func TestClaimsFirstLoginRequiresPasswordChangePG(t *testing.T) {
	e := newPGEnv(t)
	const pass = "Claims-boot1!"
	if err := bootstrapAdmin(context.Background(), e.cfg.runTx, "boot@claims.test", pass, e.cfg.Logger); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if code, out := e.postJSON("/api/login", map[string]string{"email": "boot@claims.test", "password": pass}); code != http.StatusForbidden {
		t.Fatalf("bootstrap admin first login: status = %d, want 403; %s", code, out)
	}

	admin := e.user("admin")
	claimsStep(t, e, "POST", "/api/users", admin,
		map[string]string{"email": "new@claims.test", "password": pass, "role": "junior"}, http.StatusCreated)
	if code, out := e.postJSON("/api/login", map[string]string{"email": "new@claims.test", "password": pass}); code != http.StatusForbidden {
		t.Fatalf("created user first login: status = %d, want 403; %s", code, out)
	}
}
