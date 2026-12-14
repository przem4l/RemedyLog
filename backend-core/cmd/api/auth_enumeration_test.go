package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

// TestPasswordHashCost: the dummy hash used for unknown emails costs the same
// as a real one, and every bcrypt.GenerateFromPassword call in the package
// uses passwordHashCost, so the timing of known and unknown emails cannot
// drift apart.
func TestPasswordHashCost(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(dummyPasswordHash))
	if err != nil {
		t.Fatal(err)
	}
	if cost != passwordHashCost || passwordHashCost != bcrypt.DefaultCost {
		t.Fatalf("dummy hash cost = %d, passwordHashCost = %d, bcrypt.DefaultCost = %d; want all equal", cost, passwordHashCost, bcrypt.DefaultCost)
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	calls := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name) // #nosec G304 -- package source files in tests
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "GenerateFromPassword" {
				return true
			}
			calls++
			if len(call.Args) != 2 {
				t.Errorf("%s: GenerateFromPassword with %d args", fset.Position(call.Pos()), len(call.Args))
				return true
			}
			if id, ok := call.Args[1].(*ast.Ident); !ok || id.Name != "passwordHashCost" {
				t.Errorf("%s: GenerateFromPassword cost is not passwordHashCost", fset.Position(call.Pos()))
			}
			return true
		})
	}
	if calls == 0 {
		t.Fatal("found no GenerateFromPassword calls; the scan is broken")
	}
}

// TestResetTokenLifecyclePG: a reset token is mailed, stored only as its
// SHA-256, never returned in JSON, works once, and an expired token is
// refused without changing the password.
func TestResetTokenLifecyclePG(t *testing.T) {
	env := newPGEnv(t)
	mailer := &recordingMailer{}
	env.cfg.Mailer = mailer
	env.cfg.runBackground = func(fn func()) { fn() }
	user := env.passwordUser("Oldpass1!")

	code, body := env.postJSON("/api/users/forgot-password", map[string]string{"email": user.Email})
	if code != http.StatusOK {
		t.Fatalf("forgot: status = %d; %s", code, body)
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 || fields["message"] != forgotPasswordMessage {
		t.Fatalf("forgot body = %s, want only the message", body)
	}
	if len(mailer.tokens) != 1 || mailer.tokens[0] == "" {
		t.Fatalf("mailed tokens = %v, want one", mailer.tokens)
	}
	raw := mailer.tokens[0]
	if strings.Contains(string(body), raw) {
		t.Fatal("forgot response contains the reset token")
	}
	var stored string
	if err := env.db.QueryRow(`SELECT token_hash FROM password_reset_tokens WHERE user_id = $1`, user.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == raw || stored != auth.HashOpaqueToken(raw) {
		t.Fatalf("stored %q, want SHA-256 hex of the mailed token", stored)
	}

	reset := map[string]string{"token": raw, "new_password": "Newpass1!"}
	code, body = env.postJSON("/api/users/reset-password", reset)
	if code != http.StatusOK {
		t.Fatalf("first use: status = %d; %s", code, body)
	}
	if strings.Contains(string(body), raw) || strings.Contains(string(body), "reset_token") {
		t.Fatalf("reset response leaks the reset token: %s", body)
	}
	code, body = env.postJSON("/api/users/reset-password", map[string]string{"token": raw, "new_password": "Otherpass1!"})
	if code != http.StatusBadRequest {
		t.Fatalf("second use: status = %d, want 400; %s", code, body)
	}
	if bcrypt.CompareHashAndPassword([]byte(env.mustUser(user.ID).HashedPassword), []byte("Newpass1!")) != nil {
		t.Fatal("second use changed the password")
	}

	const expiredRaw = "expired-reset-token-for-lifecycle-test"
	if _, err := env.q.CreatePasswordResetToken(context.Background(), database.CreatePasswordResetTokenParams{
		TokenHash: auth.HashOpaqueToken(expiredRaw), UserID: user.ID, ExpiresAt: time.Now().UTC().Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	code, body = env.postJSON("/api/users/reset-password", map[string]string{"token": expiredRaw, "new_password": "Otherpass1!"})
	if code != http.StatusBadRequest {
		t.Fatalf("expired token: status = %d, want 400; %s", code, body)
	}
	var usedAt sql.NullTime
	if err := env.db.QueryRow(`SELECT used_at FROM password_reset_tokens WHERE token_hash = $1`, auth.HashOpaqueToken(expiredRaw)).Scan(&usedAt); err != nil {
		t.Fatal(err)
	}
	if usedAt.Valid {
		t.Fatal("expired token marked used")
	}
	if bcrypt.CompareHashAndPassword([]byte(env.mustUser(user.ID).HashedPassword), []byte("Newpass1!")) != nil {
		t.Fatal("expired token changed the password")
	}
}
