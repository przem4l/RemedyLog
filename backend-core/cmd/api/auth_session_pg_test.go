package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

// errInjected is returned by the failing Querier wrappers below.
var errInjected = errors.New("injected refresh token insert failure")

// failCreateRefresh is a Querier whose CreateRefreshToken fails without
// touching the database; every other query goes to the wrapped Querier.
type failCreateRefresh struct {
	database.Querier
}

func (failCreateRefresh) CreateRefreshToken(context.Context, database.CreateRefreshTokenParams) (database.RefreshToken, error) {
	return database.RefreshToken{}, errInjected
}

// postBearer sends a POST with a raw bearer token (refresh/revoke) and
// returns the status and body.
func (e *pgEnv) postBearer(path, bearer string) (int, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+path, nil)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func (e *pgEnv) liveRefreshTokens(userID any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NULL`, userID).Scan(&n); err != nil {
		e.t.Fatalf("count refresh tokens: %v", err)
	}
	return n
}

// TestRefreshRollbackKeepsTokenPG: when the new refresh token cannot be
// stored, the claim of the presented token is rolled back, so the client's
// retry with the same token succeeds instead of being treated as reuse.
func TestRefreshRollbackKeepsTokenPG(t *testing.T) {
	env := newPGEnv(t)
	ctx := context.Background()
	user := env.user("junior")
	_, raw, err := env.cfg.issueTokens(ctx, user)
	if err != nil {
		t.Fatalf("issue tokens: %v", err)
	}

	// Fail the insert on every path: inside the transaction and on cfg.DB.
	restore := env.injectFailure(func(q database.Querier) database.Querier { return failCreateRefresh{q} })

	if code, body := env.postBearer("/api/refresh", raw); code != http.StatusInternalServerError {
		t.Fatalf("refresh with failing insert: status = %d, want 500; %s", code, body)
	}
	if n := env.liveRefreshTokens(user.ID); n != 1 {
		t.Fatalf("live refresh tokens after failed refresh = %d, want 1 (claim rolled back)", n)
	}

	restore()

	code, body := env.postBearer("/api/refresh", raw)
	if code != http.StatusOK {
		t.Fatalf("retry with the same token: status = %d, want 200; %s", code, body)
	}
	var out struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.RefreshToken == "" {
		t.Fatalf("retry body %s: %v", body, err)
	}

	// Reuse still revokes everything: present the now-rotated token again.
	if code, body := env.postBearer("/api/refresh", raw); code != http.StatusUnauthorized {
		t.Fatalf("reuse: status = %d, want 401; %s", code, body)
	}
	if n := env.liveRefreshTokens(user.ID); n != 0 {
		t.Fatalf("live refresh tokens after reuse = %d, want 0", n)
	}
	if code, _ := env.postBearer("/api/refresh", out.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("rotated token after reuse: status = %d, want 401", code)
	}
}

// failDeleteRefresh is a Querier whose DeleteRefreshTokensForUser fails
// without touching the database.
type failDeleteRefresh struct {
	database.Querier
}

func (failDeleteRefresh) DeleteRefreshTokensForUser(context.Context, uuid.UUID) error {
	return errInjected
}

// injectFailure wraps cfg.DB and every transaction Querier with wrap, and
// returns a function that restores both.
func (e *pgEnv) injectFailure(wrap func(database.Querier) database.Querier) func() {
	realDB, realTx := e.cfg.DB, e.cfg.runTx
	e.cfg.DB = wrap(realDB)
	e.cfg.runTx = func(ctx context.Context, fn func(database.Querier) error) error {
		return realTx(ctx, func(q database.Querier) error { return fn(wrap(q)) })
	}
	return func() { e.cfg.DB, e.cfg.runTx = realDB, realTx }
}

func (e *pgEnv) passwordUser(password string) database.User {
	e.t.Helper()
	u := e.user("junior")
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE users SET hashed_password = $2 WHERE id = $1`, u.ID, string(h)); err != nil {
		e.t.Fatalf("set password: %v", err)
	}
	return e.mustUser(u.ID)
}

func (e *pgEnv) postJSON(path string, body any) (int, []byte) {
	e.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := http.Post(e.srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		e.t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

// TestPasswordWritesAtomicPG: a failure after the reset token is consumed
// (or after the password is updated) leaves the token unconsumed, the
// password unchanged, and existing sessions alive.
func TestPasswordWritesAtomicPG(t *testing.T) {
	env := newPGEnv(t)
	ctx := context.Background()

	t.Run("reset", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		oldHash := user.HashedPassword
		if _, _, err := env.cfg.issueTokens(ctx, user); err != nil {
			t.Fatal(err)
		}
		const raw = "raw-reset-token-for-atomic-test"
		if _, err := env.q.CreatePasswordResetToken(ctx, database.CreatePasswordResetTokenParams{
			TokenHash: auth.HashOpaqueToken(raw), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		body := map[string]string{"token": raw, "new_password": "Newpass1!"}

		restore := env.injectFailure(func(q database.Querier) database.Querier { return failDeleteRefresh{q} })
		code, out := env.postJSON("/api/users/reset-password", body)
		restore()
		if code != http.StatusInternalServerError {
			t.Fatalf("reset with failing session delete: status = %d, want 500; %s", code, out)
		}
		var usedAt sql.NullTime
		if err := env.db.QueryRow(`SELECT used_at FROM password_reset_tokens WHERE token_hash = $1`, auth.HashOpaqueToken(raw)).Scan(&usedAt); err != nil {
			t.Fatal(err)
		}
		if usedAt.Valid {
			t.Errorf("reset token used_at = %v after a failed reset, want NULL", usedAt.Time)
		}
		if got := env.mustUser(user.ID).HashedPassword; got != oldHash {
			t.Error("password changed by a failed reset")
		}
		if n := env.liveRefreshTokens(user.ID); n != 1 {
			t.Errorf("live sessions after failed reset = %d, want 1", n)
		}

		if code, out := env.postJSON("/api/users/reset-password", body); code != http.StatusOK {
			t.Fatalf("retry reset: status = %d, want 200; %s", code, out)
		}
		if bcrypt.CompareHashAndPassword([]byte(env.mustUser(user.ID).HashedPassword), []byte("Newpass1!")) != nil {
			t.Error("password not updated by the retried reset")
		}
		if n := env.liveRefreshTokens(user.ID); n != 1 {
			t.Errorf("live sessions after reset = %d, want 1 (only the new one)", n)
		}
	})

	t.Run("initial change", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		oldHash := user.HashedPassword
		if _, _, err := env.cfg.issueTokens(ctx, user); err != nil {
			t.Fatal(err)
		}
		body := map[string]string{"email": user.Email, "old_password": "Oldpass1!", "new_password": "Newpass1!"}

		restore := env.injectFailure(func(q database.Querier) database.Querier { return failCreateRefresh{q} })
		code, out := env.postJSON("/api/users/change-password", body)
		restore()
		if code != http.StatusInternalServerError {
			t.Fatalf("change with failing session insert: status = %d, want 500; %s", code, out)
		}
		if got := env.mustUser(user.ID).HashedPassword; got != oldHash {
			t.Error("password changed by a failed initial change")
		}
		if n := env.liveRefreshTokens(user.ID); n != 1 {
			t.Errorf("live sessions after failed change = %d, want 1", n)
		}

		if code, out := env.postJSON("/api/users/change-password", body); code != http.StatusOK {
			t.Fatalf("retry change: status = %d, want 200; %s", code, out)
		}
		if n := env.liveRefreshTokens(user.ID); n != 1 {
			t.Errorf("live sessions after change = %d, want 1 (only the new one)", n)
		}
	})
}

// TestRefreshTokensStoredHashedPG: the refresh_tokens table holds only the
// SHA-256 of a refresh token; refresh and revoke accept the raw token.
func TestRefreshTokensStoredHashedPG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")

	code, body := env.postJSON("/api/login", map[string]string{"email": user.Email, "password": "Oldpass1!"})
	if code != http.StatusOK {
		t.Fatalf("login: status = %d; %s", code, body)
	}
	var login struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &login); err != nil || login.RefreshToken == "" {
		t.Fatalf("login body %s: %v", body, err)
	}

	var stored string
	if err := env.db.QueryRow(`SELECT token_hash FROM refresh_tokens WHERE user_id = $1`, user.ID).Scan(&stored); err != nil {
		t.Fatalf("read stored refresh token: %v", err)
	}
	if stored == login.RefreshToken {
		t.Fatal("refresh token stored in plaintext")
	}
	if stored != auth.HashOpaqueToken(login.RefreshToken) {
		t.Fatalf("stored = %q, want SHA-256 hex of the raw token", stored)
	}

	code, body = env.postBearer("/api/refresh", login.RefreshToken)
	if code != http.StatusOK {
		t.Fatalf("refresh with raw token: status = %d; %s", code, body)
	}
	var rotated struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM refresh_tokens WHERE token_hash = $1 AND revoked_at IS NULL`, auth.HashOpaqueToken(rotated.RefreshToken)).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rotated token stored hashed and live: count = %d, err = %v", n, err)
	}

	if code, body := env.postBearer("/api/revoke", rotated.RefreshToken); code != http.StatusNoContent {
		t.Fatalf("revoke with raw token: status = %d; %s", code, body)
	}
	if live := env.liveRefreshTokens(user.ID); live != 0 {
		t.Fatalf("live refresh tokens after revoke = %d, want 0", live)
	}
	if code, _ := env.postBearer("/api/refresh", stored); code != http.StatusUnauthorized {
		t.Fatalf("refresh with the stored hash as bearer: status = %d, want 401", code)
	}
}

// migrationSection returns the Up or Down part of a goose migration file.
func migrationSection(t *testing.T, name string, up bool) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("../../sql/schema", name)) // #nosec G304 -- fixed schema directory in tests
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	parts := strings.SplitN(string(content), "-- +goose Down", 2)
	if len(parts) != 2 {
		t.Fatalf("%s has no Down section", name)
	}
	if up {
		return parts[0]
	}
	return parts[1]
}

// TestRefreshTokenHashMigrationPG applies migrations through 022, stores a
// raw refresh token the way the old code did, applies 023, and checks that
// the same raw token still refreshes (the SQL hash equals
// auth.HashOpaqueToken). The Down section empties the table.
func TestRefreshTokenHashMigrationPG(t *testing.T) {
	db := openTxTestDBThrough(t, "022_password_reset_tokens.sql")
	// The current user queries read users.token_version (024), which does
	// not touch refresh_tokens; add it so the router works on this schema.
	if _, err := db.Exec(migrationSection(t, "024_users_token_version.sql", true)); err != nil {
		t.Fatalf("apply 024 up: %v", err)
	}
	env := newPGEnvOn(t, db)
	user := env.user("junior")
	const raw = "legacy-raw-refresh-token-ż" // non-ASCII: convert_to must hash UTF-8 bytes like Go
	if _, err := db.Exec(`INSERT INTO refresh_tokens (token, created_at, updated_at, user_id, expires_at)
		VALUES ($1, NOW(), NOW(), $2, NOW() + INTERVAL '1 day')`, raw, user.ID); err != nil {
		t.Fatalf("insert legacy token: %v", err)
	}

	if _, err := db.Exec(migrationSection(t, "023_refresh_tokens_hash.sql", true)); err != nil {
		t.Fatalf("apply 023 up: %v", err)
	}
	var stored string
	if err := db.QueryRow(`SELECT token_hash FROM refresh_tokens WHERE user_id = $1`, user.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != auth.HashOpaqueToken(raw) {
		t.Fatalf("migrated value = %q, want auth.HashOpaqueToken(raw) = %q", stored, auth.HashOpaqueToken(raw))
	}
	if code, body := env.postBearer("/api/refresh", raw); code != http.StatusOK {
		t.Fatalf("legacy raw token after migration: status = %d, want 200; %s", code, body)
	}

	if _, err := db.Exec(migrationSection(t, "023_refresh_tokens_hash.sql", false)); err != nil {
		t.Fatalf("apply 023 down: %v", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(token) FROM refresh_tokens`).Scan(&rows); err != nil {
		t.Fatalf("column token after down: %v", err)
	}
	if rows != 0 {
		t.Fatalf("rows after down = %d, want 0", rows)
	}
}
