package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

const invariantPassword = "correct horse battery"

func (e *pgEnv) invariantRotate(refresh string) sessionTokens {
	e.t.Helper()
	code, body := e.postBearer("/api/refresh", refresh)
	if code != http.StatusOK {
		e.t.Fatalf("refresh: status = %d, want 200; %s", code, body)
	}
	var out sessionTokens
	if err := json.Unmarshal(body, &out); err != nil || out.Token == "" || out.RefreshToken == "" {
		e.t.Fatalf("refresh body %s: %v", body, err)
	}
	return out
}

func (e *pgEnv) invariantTokenVersion(userID uuid.UUID) int {
	e.t.Helper()
	return e.invariantCount(`SELECT token_version FROM users WHERE id = $1`, userID)
}

// TestInvariantRefreshReuseSequencePG: login -> R1, rotate R1 -> R2 and
// R2 -> R3, then replay R1. The replay is reuse: 401, every refresh token of
// the user is revoked, token_version is bumped so the access tokens issued
// with R2 and R3 stop working, and R3 is dead too. Another user's session is
// untouched.
func TestInvariantRefreshReuseSequencePG(t *testing.T) {
	e := newPGEnv(t)
	victim := e.passwordUser(invariantPassword)
	bystander := e.passwordUser(invariantPassword)

	s1 := e.login(victim.Email, invariantPassword)
	s2 := e.invariantRotate(s1.RefreshToken)
	s3 := e.invariantRotate(s2.RefreshToken)
	other := e.login(bystander.Email, invariantPassword)

	if code := e.getBearer("/api/tickets", s3.Token); code != http.StatusOK {
		t.Fatalf("latest access token before reuse: status = %d, want 200", code)
	}
	if n := e.liveRefreshTokens(victim.ID); n != 1 {
		t.Fatalf("live refresh tokens before reuse = %d, want 1 (only R3)", n)
	}
	tvBefore := e.invariantTokenVersion(victim.ID)
	otherTV := e.invariantTokenVersion(bystander.ID)

	if code, body := e.postBearer("/api/refresh", s1.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("replayed R1: status = %d, want 401; %s", code, body)
	}

	if n := e.liveRefreshTokens(victim.ID); n != 0 {
		t.Fatalf("live refresh tokens after reuse = %d, want 0", n)
	}
	if tv := e.invariantTokenVersion(victim.ID); tv != tvBefore+1 {
		t.Fatalf("token_version after reuse = %d, want %d", tv, tvBefore+1)
	}
	for name, token := range map[string]string{"A1": s1.Token, "A2": s2.Token, "A3": s3.Token} {
		if code := e.getBearer("/api/tickets", token); code != http.StatusUnauthorized {
			t.Errorf("access token %s after reuse: status = %d, want 401", name, code)
		}
	}
	if code, body := e.postBearer("/api/refresh", s3.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("R3 after reuse: status = %d, want 401; %s", code, body)
	}

	if code := e.getBearer("/api/tickets", other.Token); code != http.StatusOK {
		t.Fatalf("other user's access token: status = %d, want 200", code)
	}
	if tv := e.invariantTokenVersion(bystander.ID); tv != otherTV {
		t.Fatalf("other user's token_version = %d, want %d", tv, otherTV)
	}
	if n := e.liveRefreshTokens(bystander.ID); n != 1 {
		t.Fatalf("other user's live refresh tokens = %d, want 1", n)
	}
	e.invariantRotate(other.RefreshToken)
}

// TestInvariantConcurrentRefreshSameTokenPG: N clients present the same
// refresh token at once. The user row lock serializes them: exactly one
// claims it (200); every other request finds it revoked, which is reuse
// (docs/design.md, "Refresh rotation and reuse"), so it is 401 and ends the
// session, including the tokens the winner just received.
func TestInvariantConcurrentRefreshSameTokenPG(t *testing.T) {
	const n = 8
	e := newPGEnv(t)
	user := e.passwordUser(invariantPassword)
	s := e.login(user.Email, invariantPassword)
	tvBefore := e.invariantTokenVersion(user.ID)

	calls := make([]invariantCall, n)
	for i := range calls {
		calls[i] = invariantCall{method: http.MethodPost, path: "/api/refresh", bearer: s.RefreshToken}
	}
	results := invariantRace(t, e.srv.URL, calls)

	var winner *sessionTokens
	for i, r := range results {
		switch r.code {
		case http.StatusOK:
			if winner != nil {
				t.Fatalf("second refresh succeeded with the same token; codes=%s", invariantCodes(results))
			}
			winner = &sessionTokens{}
			if err := json.Unmarshal(r.body, winner); err != nil || winner.RefreshToken == "" {
				t.Fatalf("winner body %s: %v", r.body, err)
			}
		case http.StatusUnauthorized:
		default:
			t.Fatalf("call %d: status = %d, want 200 or 401; body=%s", i, r.code, r.body)
		}
	}
	if winner == nil {
		t.Fatalf("no refresh succeeded; codes=%s", invariantCodes(results))
	}

	if live := e.liveRefreshTokens(user.ID); live != 0 {
		t.Fatalf("live refresh tokens after concurrent reuse = %d, want 0", live)
	}
	// Every loser runs the reuse path, each one after the winner committed.
	if tv := e.invariantTokenVersion(user.ID); tv != tvBefore+n-1 {
		t.Fatalf("token_version = %d, want %d (one bump per replay)", tv, tvBefore+n-1)
	}
	if code := e.getBearer("/api/tickets", winner.Token); code != http.StatusUnauthorized {
		t.Fatalf("winner's access token after reuse: status = %d, want 401", code)
	}
	if code, body := e.postBearer("/api/refresh", winner.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("winner's refresh token after reuse: status = %d, want 401; %s", code, body)
	}
}
