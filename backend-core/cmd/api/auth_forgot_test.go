package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"github.com/przem4l/remedylog/internal/requestid"
	"go.uber.org/mock/gomock"
)

// bgTracker is a runBackground hook: it counts scheduled jobs and lets the
// test wait for them, so no gomock call happens after the test ends.
type bgTracker struct {
	wg        sync.WaitGroup
	mu        sync.Mutex
	scheduled int
}

func (b *bgTracker) run(fn func()) {
	b.mu.Lock()
	b.scheduled++
	b.mu.Unlock()
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		fn()
	}()
}

func (b *bgTracker) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.scheduled
}

type forgotResult struct {
	code        int
	contentType string
	body        []byte
}

// TestForgotPasswordResponsePath: known and unknown emails get the same
// response, and for a known email the response does not wait for the token
// write or the mail. The background work keeps the request ID but not the
// request's cancellation.
func TestForgotPasswordResponsePath(t *testing.T) {
	known := database.User{ID: uuid.New(), Email: "known@example.com"}
	const unknownEmail = "nobody@example.com"
	const reqID = "req-forgot-1"

	send := func(cfg *apiConfig, ctx context.Context, email string) <-chan forgotResult {
		done := make(chan forgotResult, 1)
		go func() {
			b, _ := json.Marshal(map[string]string{"email": email})
			req := httptest.NewRequest(http.MethodPost, "/api/users/forgot-password", bytes.NewReader(b)).WithContext(ctx)
			rec := httptest.NewRecorder()
			cfg.handlerForgotPassword(rec, req)
			done <- forgotResult{rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()}
		}()
		return done
	}
	wait := func(t *testing.T, done <-chan forgotResult, what string) forgotResult {
		t.Helper()
		select {
		case res := <-done:
			return res
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: handler did not return while the background work was blocked", what)
			return forgotResult{}
		}
	}

	ctrl := gomock.NewController(t)
	db := dbmock.NewMockQuerier(ctrl)
	mailer := &stubMailer{}
	bg := &bgTracker{}
	cfg := &apiConfig{
		DB:            db,
		runTx:         passthroughTx(db),
		Logger:        slog.New(slog.NewJSONHandler(io.Discard, nil)),
		JWTSecret:     "secret",
		CorsOrigin:    "http://localhost:8081",
		Mailer:        mailer,
		runBackground: bg.run,
	}

	// Unknown email: lookup only, nothing scheduled, no writes (the mock
	// has no other expectations).
	db.EXPECT().GetUserByEmail(gomock.Any(), unknownEmail).Return(database.User{}, sql.ErrNoRows)
	unknown := wait(t, send(cfg, context.Background(), unknownEmail), "unknown email")
	if n := bg.count(); n != 0 {
		t.Fatalf("background jobs for an unknown email = %d, want 0", n)
	}

	// Known email: the token write blocks until the test releases it.
	release := make(chan struct{})
	var storedHash string
	var bgCtxErr error
	var bgReqID string
	db.EXPECT().GetUserByEmail(gomock.Any(), known.Email).Return(known, nil)
	gomock.InOrder(
		db.EXPECT().LockUserForUpdate(gomock.Any(), known.ID).Return(known, nil),
		db.EXPECT().DeleteUnusedPasswordResetTokensForUser(gomock.Any(), known.ID).DoAndReturn(func(context.Context, uuid.UUID) error {
			<-release
			return nil
		}),
		db.EXPECT().CreatePasswordResetToken(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, p database.CreatePasswordResetTokenParams) (database.PasswordResetToken, error) {
			storedHash = p.TokenHash
			bgCtxErr = ctx.Err()
			bgReqID = requestid.FromContext(ctx)
			return database.PasswordResetToken{}, nil
		}),
	)
	reqCtx, cancelReq := context.WithCancel(requestid.WithContext(context.Background(), reqID))
	knownRes := wait(t, send(cfg, reqCtx, known.Email), "known email")
	cancelReq() // net/http cancels the request context once the handler returns

	if knownRes.code != http.StatusOK || unknown.code != knownRes.code {
		t.Errorf("status known = %d, unknown = %d, want both 200", knownRes.code, unknown.code)
	}
	if !bytes.Equal(knownRes.body, unknown.body) || knownRes.contentType != unknown.contentType {
		t.Errorf("responses differ: known %q %s, unknown %q %s", knownRes.contentType, knownRes.body, unknown.contentType, unknown.body)
	}
	if mailer.calls != 0 {
		t.Fatalf("mail sent before the token write finished")
	}

	close(release)
	bg.wg.Wait()

	if n := bg.count(); n != 1 {
		t.Errorf("background jobs for a known email = %d, want 1", n)
	}
	if bgCtxErr != nil {
		t.Errorf("background context error = %v, want nil after the request ended", bgCtxErr)
	}
	if bgReqID != reqID {
		t.Errorf("background request ID = %q, want %q", bgReqID, reqID)
	}
	if mailer.calls != 1 || mailer.to != known.Email {
		t.Fatalf("mail calls = %d to %q, want 1 to %q", mailer.calls, mailer.to, known.Email)
	}
	i := strings.Index(mailer.url, "token=")
	if i < 0 || auth.HashOpaqueToken(mailer.url[i+len("token="):]) != storedHash {
		t.Errorf("mailed link %q does not carry the raw token of stored hash %q", mailer.url, storedHash)
	}
}
