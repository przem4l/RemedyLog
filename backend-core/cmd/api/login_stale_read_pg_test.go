package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

// afterUserLookup is a Querier that runs hook once, right after
// GetUserByEmail has read the user. Login and the first-login change compare
// the password against that read, so the hook commits a competing change in
// the window between the read (and bcrypt) and the session write, every run.
type afterUserLookup struct {
	database.Querier
	once *sync.Once
	hook func()
}

func (a afterUserLookup) GetUserByEmail(ctx context.Context, email string) (database.User, error) {
	u, err := a.Querier.GetUserByEmail(ctx, email)
	a.once.Do(a.hook)
	return u, err
}

// postStatus posts body to path and returns the status. It does not use t,
// so it may run on a handler goroutine.
func (e *pgEnv) postStatus(path string, body any) (int, []byte) {
	b, _ := json.Marshal(body)
	res, err := http.Post(e.srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	return res.StatusCode, buf.Bytes()
}

func postBearerStatus(url, bearer string) int {
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		return 0
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// resetHook prepares a reset link for user and returns a hook that resets
// the password to newPassword through the API, recording the status in got.
func (e *pgEnv) resetHook(t *testing.T, user database.User, newPassword string, got *int) func() {
	t.Helper()
	raw := "stale-read-reset-" + user.ID.String()
	if _, err := e.q.CreatePasswordResetToken(context.Background(), database.CreatePasswordResetTokenParams{
		TokenHash: auth.HashOpaqueToken(raw), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return func() {
		*got, _ = e.postStatus("/api/users/reset-password", map[string]string{"token": raw, "new_password": newPassword})
	}
}

// TestLoginAfterConcurrentRevocationPG: a password reset or refresh-token
// reuse that commits after login has read the user (while bcrypt runs) must
// not leave a session created with the old credentials. Login checks the
// user again under its row lock and answers 401 like a wrong password.
func TestLoginAfterConcurrentRevocationPG(t *testing.T) {
	env := newPGEnv(t)

	assertNoSession := func(t *testing.T, user database.User, code int, body []byte) {
		t.Helper()
		if code != http.StatusUnauthorized {
			t.Errorf("login racing the revocation: status = %d, want 401; %s", code, body)
		}
		var s sessionTokens
		if json.Unmarshal(body, &s) == nil && s.RefreshToken != "" {
			if c, _ := env.postBearer("/api/refresh", s.RefreshToken); c == http.StatusOK {
				t.Errorf("refresh token from the stale login still refreshes")
			}
		}
	}

	t.Run("password reset", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		var resetCode int
		hook, once := env.resetHook(t, user, "Resetpass1!", &resetCode), new(sync.Once)
		restore := env.injectFailure(func(q database.Querier) database.Querier {
			return afterUserLookup{Querier: q, once: once, hook: hook}
		})
		code, body := env.postJSON("/api/login", map[string]string{"email": user.Email, "password": "Oldpass1!"})
		restore()
		if resetCode != http.StatusOK {
			t.Fatalf("competing reset: status = %d, want 200", resetCode)
		}
		assertNoSession(t, user, code, body)
		if n := env.liveRefreshTokens(user.ID); n != 1 {
			t.Errorf("live refresh tokens = %d, want 1 (only the reset's session)", n)
		}
	})

	t.Run("refresh token reuse", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		first := env.login(user.Email, "Oldpass1!")
		if code, body := env.postBearer("/api/refresh", first.RefreshToken); code != http.StatusOK {
			t.Fatalf("rotation: status = %d; %s", code, body)
		}
		var reuseCode int
		once := new(sync.Once)
		restore := env.injectFailure(func(q database.Querier) database.Querier {
			return afterUserLookup{Querier: q, once: once, hook: func() {
				reuseCode = postBearerStatus(env.srv.URL+"/api/refresh", first.RefreshToken)
			}}
		})
		code, body := env.postJSON("/api/login", map[string]string{"email": user.Email, "password": "Oldpass1!"})
		restore()
		if reuseCode != http.StatusUnauthorized {
			t.Fatalf("competing reuse: status = %d, want 401", reuseCode)
		}
		assertNoSession(t, user, code, body)
		if n := env.liveRefreshTokens(user.ID); n != 0 {
			t.Errorf("live refresh tokens after reuse = %d, want 0", n)
		}
	})

	t.Run("control: no competing change", func(t *testing.T) {
		user := env.passwordUser("Oldpass1!")
		restore := env.injectFailure(func(q database.Querier) database.Querier {
			return afterUserLookup{Querier: q, once: new(sync.Once), hook: func() {}}
		})
		code, body := env.postJSON("/api/login", map[string]string{"email": user.Email, "password": "Oldpass1!"})
		restore()
		if code != http.StatusOK {
			t.Fatalf("login: status = %d, want 200; %s", code, body)
		}
	})
}

// TestChangeInitialPasswordAfterConcurrentResetPG: a reset that commits
// after the first-login change has checked the old password must win; the
// change, made with a password that is no longer current, is 401 and writes
// nothing.
func TestChangeInitialPasswordAfterConcurrentResetPG(t *testing.T) {
	env := newPGEnv(t)
	user := env.passwordUser("Oldpass1!")
	var resetCode int
	hook, once := env.resetHook(t, user, "Resetpass1!", &resetCode), new(sync.Once)
	restore := env.injectFailure(func(q database.Querier) database.Querier {
		return afterUserLookup{Querier: q, once: once, hook: hook}
	})
	code, body := env.postJSON("/api/users/change-password", map[string]string{
		"email": user.Email, "old_password": "Oldpass1!", "new_password": "Changed1!",
	})
	restore()
	if resetCode != http.StatusOK {
		t.Fatalf("competing reset: status = %d, want 200", resetCode)
	}
	if code != http.StatusUnauthorized {
		t.Errorf("change racing the reset: status = %d, want 401; %s", code, body)
	}
	if bcrypt.CompareHashAndPassword([]byte(env.mustUser(user.ID).HashedPassword), []byte("Resetpass1!")) != nil {
		t.Error("the reset's password was overwritten by the change made with the old password")
	}
	if n := env.liveRefreshTokens(user.ID); n != 1 {
		t.Errorf("live refresh tokens = %d, want 1 (only the reset's session)", n)
	}
}
