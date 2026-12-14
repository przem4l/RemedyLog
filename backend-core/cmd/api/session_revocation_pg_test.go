package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
)

// jwtWithoutVersion signs an access token the way the API did before
// migration 024: registered claims only, no "tv".
func jwtWithoutVersion(sub string) (string, error) {
	now := time.Now().UTC()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer:    "remedylog",
		Subject:   sub,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}).SignedString([]byte(pgEnvJWTSecret))
}

// getBearer sends a GET with a raw bearer token and returns the status.
func (e *pgEnv) getBearer(path, bearer string) int {
	e.t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.srv.URL+path, nil)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

type sessionTokens struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token"`
}

func (e *pgEnv) login(email, password string) sessionTokens {
	e.t.Helper()
	code, body := e.postJSON("/api/login", map[string]string{"email": email, "password": password})
	if code != http.StatusOK {
		e.t.Fatalf("login: status = %d; %s", code, body)
	}
	var out sessionTokens
	if err := json.Unmarshal(body, &out); err != nil || out.Token == "" || out.RefreshToken == "" {
		e.t.Fatalf("login body %s: %v", body, err)
	}
	return out
}

// TestPasswordChangeRevokesAccessTokensPG: an access token issued before a
// password reset or a first-login password change stops working at once;
// the token returned by the reset or change works.
func TestPasswordChangeRevokesAccessTokensPG(t *testing.T) {
	env := newPGEnv(t)
	ctx := context.Background()

	check := func(t *testing.T, old sessionTokens, fresh []byte) {
		t.Helper()
		var next sessionTokens
		if err := json.Unmarshal(fresh, &next); err != nil || next.Token == "" {
			t.Fatalf("new session body %s: %v", fresh, err)
		}
		if code := env.getBearer("/api/users", old.Token); code != http.StatusUnauthorized {
			t.Errorf("old access token after the password change: status = %d, want 401", code)
		}
		if code, _ := env.postBearer("/api/refresh", old.RefreshToken); code != http.StatusUnauthorized {
			t.Errorf("old refresh token after the password change: status = %d, want 401", code)
		}
		if code := env.getBearer("/api/users", next.Token); code != http.StatusOK {
			t.Errorf("new access token: status = %d, want 200", code)
		}
	}

	t.Run("reset", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		old := env.login(user.Email, "Oldpass1!")
		if code := env.getBearer("/api/users", old.Token); code != http.StatusOK {
			t.Fatalf("control: access token before the reset: status = %d, want 200", code)
		}
		const raw = "raw-reset-token-for-revocation-test"
		if _, err := env.q.CreatePasswordResetToken(ctx, database.CreatePasswordResetTokenParams{
			TokenHash: auth.HashOpaqueToken(raw), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		code, body := env.postJSON("/api/users/reset-password", map[string]string{"token": raw, "new_password": "Newpass1!"})
		if code != http.StatusOK {
			t.Fatalf("reset: status = %d; %s", code, body)
		}
		check(t, old, body)
	})

	t.Run("initial change", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		old := env.login(user.Email, "Oldpass1!")
		code, body := env.postJSON("/api/users/change-password", map[string]string{
			"email": user.Email, "old_password": "Oldpass1!", "new_password": "Newpass1!",
		})
		if code != http.StatusOK {
			t.Fatalf("change: status = %d; %s", code, body)
		}
		check(t, old, body)
	})

	t.Run("refresh after the change signs the current version", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		code, body := env.postJSON("/api/users/change-password", map[string]string{
			"email": user.Email, "old_password": "Oldpass1!", "new_password": "Newpass1!",
		})
		if code != http.StatusOK {
			t.Fatalf("change: status = %d; %s", code, body)
		}
		var s sessionTokens
		if err := json.Unmarshal(body, &s); err != nil {
			t.Fatal(err)
		}
		code, body = env.postBearer("/api/refresh", s.RefreshToken)
		if code != http.StatusOK {
			t.Fatalf("refresh: status = %d; %s", code, body)
		}
		var refreshed sessionTokens
		if err := json.Unmarshal(body, &refreshed); err != nil {
			t.Fatal(err)
		}
		if code := env.getBearer("/api/users", refreshed.Token); code != http.StatusOK {
			t.Errorf("access token from refresh: status = %d, want 200", code)
		}
	})
}

// TestLogoutKeepsAccessTokenUntilExpiryPG documents logout: POST /api/revoke
// revokes only the presented refresh token. The access token keeps working
// until it expires (at most one hour); the SPA drops it from memory. The
// logged-out refresh token is revoked, not deleted, so presenting it again
// is reuse: every refresh token of the user is revoked and token_version is
// bumped, ending every access token (docs/architecture.md §4.7).
func TestLogoutKeepsAccessTokenUntilExpiryPG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	a := env.login(user.Email, "Oldpass1!")
	b := env.login(user.Email, "Oldpass1!")

	if code, body := env.postBearer("/api/revoke", a.RefreshToken); code != http.StatusNoContent {
		t.Fatalf("revoke: status = %d; %s", code, body)
	}
	if code := env.getBearer("/api/users", a.Token); code != http.StatusOK {
		t.Errorf("access token after logout: status = %d, want 200 (lives until exp)", code)
	}
	code, body := env.postBearer("/api/refresh", b.RefreshToken)
	if code != http.StatusOK {
		t.Fatalf("other session's refresh after logout: status = %d, want 200; %s", code, body)
	}
	var bNext sessionTokens
	if err := json.Unmarshal(body, &bNext); err != nil || bNext.Token == "" {
		t.Fatalf("refresh body %s: %v", body, err)
	}

	if code, body := env.postBearer("/api/refresh", a.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("logged-out refresh token presented again: status = %d, want 401; %s", code, body)
	}
	if n := env.liveRefreshTokens(user.ID); n != 0 {
		t.Errorf("live refresh tokens after the logged-out token was reused = %d, want 0", n)
	}
	if code := env.getBearer("/api/users", a.Token); code != http.StatusUnauthorized {
		t.Errorf("logged-out session's access token after reuse: status = %d, want 401", code)
	}
	if code := env.getBearer("/api/users", bNext.Token); code != http.StatusUnauthorized {
		t.Errorf("other session's newest access token after reuse: status = %d, want 401", code)
	}
}

// TestDemotedUserLosesRoleAtOncePG: the role is read from the database on
// every request, so an access token issued while the user was senior gets
// 403 on a senior route right after a demotion.
func TestDemotedUserLosesRoleAtOncePG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	env.setRole(user.ID, "senior")
	s := env.login(user.Email, "Oldpass1!")
	if code := env.getBearer("/api/settings", s.Token); code != http.StatusOK {
		t.Fatalf("control: senior route as senior: status = %d, want 200", code)
	}
	env.setRole(user.ID, "junior")
	if code := env.getBearer("/api/settings", s.Token); code != http.StatusForbidden {
		t.Fatalf("senior route with the same token after demotion: status = %d, want 403", code)
	}
}

// TestTokenVersionMigrationPG applies migrations through 023, then 024 up,
// down, and up again on a throwaway database. Existing users get version 0,
// so access tokens signed before the deploy (no "tv" claim) keep working.
func TestTokenVersionMigrationPG(t *testing.T) {
	db := openTxTestDBThrough(t, "023_refresh_tokens_hash.sql")
	const id = "00000000-0000-0000-0000-0000000000aa"
	if _, err := db.Exec(`INSERT INTO users (id, created_at, updated_at, email, hashed_password, role, requires_password_change)
		VALUES ($1, NOW(), NOW(), 'legacy@example.test', 'x', 'junior', FALSE)`, id); err != nil {
		t.Fatal(err)
	}
	up := migrationSection(t, "024_users_token_version.sql", true)
	down := migrationSection(t, "024_users_token_version.sql", false)
	hasColumn := func() bool {
		t.Helper()
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'users' AND column_name = 'token_version'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}

	if _, err := db.Exec(up); err != nil {
		t.Fatalf("024 up: %v", err)
	}
	var v int
	if err := db.QueryRow(`SELECT token_version FROM users WHERE id = $1`, id).Scan(&v); err != nil || v != 0 {
		t.Fatalf("existing user token_version = %d, %v; want 0", v, err)
	}

	env := newPGEnvOn(t, db)
	legacy, err := jwtWithoutVersion(id)
	if err != nil {
		t.Fatal(err)
	}
	if code := env.getBearer("/api/users", legacy); code != http.StatusOK {
		t.Fatalf("token without tv after 024: status = %d, want 200", code)
	}

	if _, err := db.Exec(down); err != nil {
		t.Fatalf("024 down: %v", err)
	}
	if hasColumn() {
		t.Fatal("token_version still exists after down")
	}
	if _, err := db.Exec(up); err != nil {
		t.Fatalf("024 up again: %v", err)
	}
	if !hasColumn() {
		t.Fatal("token_version missing after the second up")
	}
}

// TestPasswordChangeOldRefreshIsUnknownPG: a refresh token issued before a
// password reset or first-login change gets a plain 401 afterwards and does
// not count as reuse, so it cannot end the session the change created. A
// token rotated after the change and replayed is still reuse.
func TestPasswordChangeOldRefreshIsUnknownPG(t *testing.T) {
	env := newPGEnv(t)
	ctx := context.Background()

	flows := []struct {
		name   string
		change func(t *testing.T, user database.User) []byte
	}{
		{"reset", func(t *testing.T, user database.User) []byte {
			raw := "raw-reset-token-" + user.ID.String()
			if _, err := env.q.CreatePasswordResetToken(ctx, database.CreatePasswordResetTokenParams{
				TokenHash: auth.HashOpaqueToken(raw), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
			code, body := env.postJSON("/api/users/reset-password", map[string]string{"token": raw, "new_password": "Newpass1!"})
			if code != http.StatusOK {
				t.Fatalf("reset: status = %d; %s", code, body)
			}
			return body
		}},
		{"initial change", func(t *testing.T, user database.User) []byte {
			code, body := env.postJSON("/api/users/change-password", map[string]string{
				"email": user.Email, "old_password": "Oldpass1!", "new_password": "Newpass1!",
			})
			if code != http.StatusOK {
				t.Fatalf("change: status = %d; %s", code, body)
			}
			return body
		}},
	}

	for _, flow := range flows {
		t.Run(flow.name, func(t *testing.T) {
			user := env.passwordUser("Oldpass1!")
			old := env.login(user.Email, "Oldpass1!")
			var fresh sessionTokens
			if err := json.Unmarshal(flow.change(t, user), &fresh); err != nil || fresh.RefreshToken == "" {
				t.Fatalf("new session: %v", err)
			}

			if code, body := env.postBearer("/api/refresh", old.RefreshToken); code != http.StatusUnauthorized {
				t.Fatalf("pre-change refresh token: status = %d, want 401; %s", code, body)
			}
			if code := env.getBearer("/api/users", fresh.Token); code != http.StatusOK {
				t.Errorf("new access token after the old refresh token was presented: status = %d, want 200", code)
			}
			code, body := env.postBearer("/api/refresh", fresh.RefreshToken)
			if code != http.StatusOK {
				t.Fatalf("new session refresh after the old refresh token was presented: status = %d, want 200; %s", code, body)
			}
			var rotated sessionTokens
			if err := json.Unmarshal(body, &rotated); err != nil || rotated.RefreshToken == "" {
				t.Fatalf("refresh body %s: %v", body, err)
			}

			// Replaying the token just rotated out is reuse: revoke all, 401.
			if code, _ := env.postBearer("/api/refresh", fresh.RefreshToken); code != http.StatusUnauthorized {
				t.Fatalf("replay of a rotated token: status = %d, want 401", code)
			}
			if n := env.liveRefreshTokens(user.ID); n != 0 {
				t.Errorf("live refresh tokens after reuse = %d, want 0", n)
			}
			if code, _ := env.postBearer("/api/refresh", rotated.RefreshToken); code != http.StatusUnauthorized {
				t.Errorf("latest refresh token after reuse: status = %d, want 401", code)
			}
		})
	}
}

// TestRefreshReuseEndsAccessTokensPG: reuse detection bumps token_version,
// so the access token from the legitimate rotation stops working too.
func TestRefreshReuseEndsAccessTokensPG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	first := env.login(user.Email, "Oldpass1!")
	other := env.login(user.Email, "Oldpass1!")

	code, body := env.postBearer("/api/refresh", first.RefreshToken)
	if code != http.StatusOK {
		t.Fatalf("rotation: status = %d; %s", code, body)
	}
	var rotated sessionTokens
	if err := json.Unmarshal(body, &rotated); err != nil || rotated.Token == "" {
		t.Fatalf("rotation body %s: %v", body, err)
	}
	if code := env.getBearer("/api/users", rotated.Token); code != http.StatusOK {
		t.Fatalf("control: rotated access token: status = %d, want 200", code)
	}

	if code, _ := env.postBearer("/api/refresh", first.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("reuse: status = %d, want 401", code)
	}
	if code := env.getBearer("/api/users", rotated.Token); code != http.StatusUnauthorized {
		t.Errorf("rotated access token after reuse: status = %d, want 401", code)
	}
	if code := env.getBearer("/api/users", other.Token); code != http.StatusUnauthorized {
		t.Errorf("other session's access token after reuse: status = %d, want 401", code)
	}
	if n := env.liveRefreshTokens(user.ID); n != 0 {
		t.Errorf("live refresh tokens after reuse = %d, want 0", n)
	}
}

// TestRefreshReuseBumpFailureIs500PG: when token_version cannot be bumped
// during reuse handling, the answer is 500 and the revoke-all rolls back
// with it; a 401 would claim a revocation that did not happen.
func TestRefreshReuseBumpFailureIs500PG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	first := env.login(user.Email, "Oldpass1!")
	code, body := env.postBearer("/api/refresh", first.RefreshToken)
	if code != http.StatusOK {
		t.Fatalf("rotation: status = %d; %s", code, body)
	}
	var rotated sessionTokens
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatal(err)
	}

	// The database refuses any token_version change (this test has its own
	// container).
	if _, err := env.db.Exec(`
		CREATE FUNCTION refuse_token_version() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'token_version change refused'; END $$;
		CREATE TRIGGER refuse_token_version BEFORE UPDATE OF token_version ON users
		FOR EACH ROW EXECUTE FUNCTION refuse_token_version();`); err != nil {
		t.Fatal(err)
	}

	if code, body := env.postBearer("/api/refresh", first.RefreshToken); code != http.StatusInternalServerError {
		t.Fatalf("reuse with failing bump: status = %d, want 500; %s", code, body)
	}
	if n := env.liveRefreshTokens(user.ID); n != 1 {
		t.Errorf("live refresh tokens after the failed reuse handling = %d, want 1 (revoke rolled back)", n)
	}
	if code := env.getBearer("/api/users", rotated.Token); code != http.StatusOK {
		t.Errorf("rotated access token after the failed reuse handling: status = %d, want 200", code)
	}
}

// failGetUserByID is a Querier whose GetUserById fails with err.
type failGetUserByID struct {
	database.Querier
	err error
}

func (f failGetUserByID) GetUserById(context.Context, uuid.UUID) (database.User, error) {
	return database.User{}, f.err
}

// TestMiddlewareAuthUserLookupErrorPG: a database error while loading the
// caller is 500, so the SPA keeps its session; only a missing user is 401.
func TestMiddlewareAuthUserLookupErrorPG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	s := env.login(user.Email, "Oldpass1!")

	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"missing user", sql.ErrNoRows, http.StatusUnauthorized},
		{"database error", errInjected, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restore := env.injectFailure(func(q database.Querier) database.Querier { return failGetUserByID{q, tc.err} })
			defer restore()
			if code := env.getBearer("/api/users", s.Token); code != tc.want {
				t.Errorf("status = %d, want %d", code, tc.want)
			}
		})
	}
}
