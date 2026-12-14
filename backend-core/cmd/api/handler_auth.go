package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/requestid"
	"golang.org/x/crypto/bcrypt"
)

// passwordHashCost is the bcrypt cost of every stored password hash.
// dummyPasswordHash must have the same cost (see TestPasswordHashCost).
const passwordHashCost = bcrypt.DefaultCost

// dummyPasswordHash is used by login and initial password change when the
// email is unknown, so bcrypt still runs (timing).
// #nosec G101 -- not a credential; fixed sentinel for CompareHashAndPassword
const dummyPasswordHash = "$2b$10$T6KHxaBkJHE9eC3TF/7qa.qNfZxmRzSbgnwBTK6QMhM30qvjSsHwe"

func (cfg *apiConfig) handlerLogin(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	// Per account, before the lookup: known and unknown emails get the
	// same 429 at the same count.
	if !cfg.allowAccount(limitCredentialsAccount, params.Email) {
		cfg.respondTooManyRequests(w, r)
		return
	}

	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, params.Email)
	if !ok {
		return
	}

	hash := dummyPasswordHash
	if userFound {
		hash = user.HashedPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(params.Password)); err != nil || !userFound {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid email or password"))
		return
	}

	// bcrypt checked the password against a row read without a lock. The
	// session is created under the user row lock (users before refresh_tokens,
	// as in refresh, reuse handling, and replacePasswordTx), and only if that
	// row still has the hash bcrypt verified and the same token_version. A
	// password change or refresh-token reuse that committed in between gets
	// the same 401 as a wrong password instead of a session that outlives it.
	var accessToken, refreshToken string
	err := cfg.withTx(ctx, func(q database.Querier) error {
		locked, err := lockUnchangedUser(ctx, q, user)
		if err != nil {
			return err
		}
		if locked.RequiresPasswordChange {
			return errPasswordChangeRequired
		}
		user = locked
		accessToken, refreshToken, err = cfg.issueTokensWith(ctx, q, locked)
		return err
	})
	switch {
	case err == nil:
	case errors.Is(err, errCredentialsChanged):
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", err)
		return
	case errors.Is(err, errPasswordChangeRequired):
		cfg.respondWithError(w, r, http.StatusForbidden, http.StatusText(http.StatusForbidden), err)
		return
	default:
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't create session: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
		User         User   `json:"user"`
	}{
		Token:        accessToken,
		RefreshToken: refreshToken,
		User:         databaseUserToUser(user),
	})

}

// errCredentialsChanged ends a login or first-login change whose user row
// changed (password, token_version) or vanished after the unlocked read the
// password was checked against. It is answered like a wrong password.
var errCredentialsChanged = errors.New("credentials changed since the password check")

// errPasswordChangeRequired ends a login transaction for an account that
// must change its initial password first (403).
var errPasswordChangeRequired = errors.New("PASSWORD_CHANGE_REQUIRED")

// lockUnchangedPassword locks the row of checked (read without a lock and
// verified with bcrypt) and returns it if it still exists with the same
// password hash; otherwise errCredentialsChanged.
func lockUnchangedPassword(ctx context.Context, q database.Querier, checked database.User) (database.User, error) {
	locked, err := q.LockUserForUpdate(ctx, checked.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return database.User{}, errCredentialsChanged
	}
	if err != nil {
		return database.User{}, fmt.Errorf("couldn't lock user: %w", err)
	}
	if locked.HashedPassword != checked.HashedPassword {
		return database.User{}, errCredentialsChanged
	}
	return locked, nil
}

// lockUnchangedUser is lockUnchangedPassword that also requires the same
// token_version, so a refresh-token reuse that ended every session in the
// meantime is not undone by a login that started before it.
func lockUnchangedUser(ctx context.Context, q database.Querier, checked database.User) (database.User, error) {
	locked, err := lockUnchangedPassword(ctx, q, checked)
	if err != nil {
		return database.User{}, err
	}
	if locked.TokenVersion != checked.TokenVersion {
		return database.User{}, errCredentialsChanged
	}
	return locked, nil
}

func (cfg *apiConfig) handlerChangeInitialPassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email       string `json:"email"`
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	// Per account, before the lookup: known and unknown emails get the
	// same 429 at the same count.
	if !cfg.allowAccount(limitCredentialsAccount, params.Email) {
		cfg.respondTooManyRequests(w, r)
		return
	}

	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, params.Email)
	if !ok {
		return
	}

	hash := dummyPasswordHash
	if userFound {
		hash = user.HashedPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(params.OldPassword)); err != nil || !userFound {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", errors.New("invalid email or password"))
		return
	}

	if err := auth.ValidatePassword(params.NewPassword); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.NewPassword), passwordHashCost)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't hash new password: %w", err))
		return
	}

	// The old password was checked against an unlocked read. Under the lock
	// the hash must still be the one bcrypt verified; a reset that committed
	// in between wins and this change is refused like a wrong password.
	updatedUser, accessToken, refreshToken, err := cfg.replacePasswordTx(ctx, string(hashedPassword), func(q database.Querier) (uuid.UUID, error) {
		locked, err := lockUnchangedPassword(ctx, q, user)
		if err != nil {
			return uuid.Nil, err
		}
		return locked.ID, nil
	})
	if errors.Is(err, errCredentialsChanged) {
		cfg.respondWithError(w, r, http.StatusUnauthorized, "Incorrect email or password", err)
		return
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't change password: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
		User         User   `json:"user"`
	}{
		Token:        accessToken,
		RefreshToken: refreshToken,
		User:         databaseUserToUser(updatedUser),
	})

}

// errRefreshUnknown, errRefreshNotClaimable, and errRefreshUserMissing end
// the refresh transaction (rolling it back) for outcomes that are 401, not
// 500. An unknown token is answered at once; a known one that cannot be
// claimed (revoked or expired) goes to respondUnclaimableRefresh.
var (
	errRefreshUnknown      = errors.New("refresh token unknown")
	errRefreshNotClaimable = errors.New("refresh token not claimable")
	errRefreshUserMissing  = errors.New("refresh token user not found")
)

func (cfg *apiConfig) handlerRefresh(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't find token", err)
		return
	}

	// Only the hash is stored; the raw token exists in the header and the
	// response body.
	tokenHash := auth.HashOpaqueToken(refreshToken)

	// Claim and the new refresh token commit together: if anything after the
	// claim fails, the claim rolls back and the same token still works on
	// retry instead of looking like reuse.
	//
	// The user row is locked before the claim, the same order as
	// replacePasswordTx (password update, then delete all refresh tokens)
	// and reuse handling (user lock, then revoke all). A refresh that runs
	// alongside a password change is therefore either fully before it (its
	// new refresh token exists when the delete runs and is deleted) or fully
	// after it (the claim finds no token: plain 401, not reuse). The new
	// access token carries the token_version read under that lock.
	var accessToken, newRefreshToken string
	err = cfg.withTx(ctx, func(q database.Querier) error {
		stored, err := q.GetRefreshToken(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return errRefreshUnknown
		}
		if err != nil {
			return fmt.Errorf("couldn't get refresh token: %w", err)
		}
		user, err := q.LockUserForUpdate(ctx, stored.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			return errRefreshUserMissing
		}
		if err != nil {
			return fmt.Errorf("couldn't lock user for refresh token: %w", err)
		}
		if _, err := q.ClaimRefreshToken(ctx, tokenHash); errors.Is(err, sql.ErrNoRows) {
			return errRefreshNotClaimable
		} else if err != nil {
			return fmt.Errorf("couldn't claim refresh token: %w", err)
		}
		accessToken, newRefreshToken, err = cfg.issueTokensWith(ctx, q, user)
		return err
	})
	switch {
	case err == nil:
	case errors.Is(err, errRefreshNotClaimable):
		cfg.respondUnclaimableRefresh(w, r, ctx, tokenHash)
		return
	case errors.Is(err, errRefreshUnknown), errors.Is(err, errRefreshUserMissing):
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), err)
		return
	default:
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't refresh session: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	}{
		Token:        accessToken,
		RefreshToken: newRefreshToken,
	})

}

// errRefreshReuse ends the reuse transaction after revoke-all and the
// token_version bump; only the 401 is left to send.
var errRefreshReuse = errors.New("refresh token reuse detected")

// respondUnclaimableRefresh answers a refresh token that could not be
// claimed, by its hash. Unknown or expired tokens are 401. A revoked token is
// reuse: in one transaction every refresh token of the user is revoked and
// token_version is bumped (ending every access token), then 401. Database
// errors are 500, so the client keeps its session and can retry, and a 401
// never claims a revocation that did not happen.
//
// The token is read again after the user lock, the lock order of the
// refresh path and replacePasswordTx. A password change that commits in
// between has deleted the token, which then gets a plain 401 instead of
// ending the session the change created.
func (cfg *apiConfig) respondUnclaimableRefresh(w http.ResponseWriter, r *http.Request, ctx context.Context, tokenHash string) {
	var userID uuid.UUID
	err := cfg.withTx(ctx, func(q database.Querier) error {
		existing, err := q.GetRefreshToken(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return errRefreshNotClaimable
		}
		if err != nil {
			return fmt.Errorf("couldn't get refresh token: %w", err)
		}
		if !existing.RevokedAt.Valid {
			return errRefreshNotClaimable
		}
		userID = existing.UserID
		if _, err := q.LockUserForUpdate(ctx, userID); errors.Is(err, sql.ErrNoRows) {
			return errRefreshUserMissing
		} else if err != nil {
			return fmt.Errorf("couldn't lock user: %w", err)
		}
		if _, err := q.GetRefreshToken(ctx, tokenHash); errors.Is(err, sql.ErrNoRows) {
			return errRefreshNotClaimable
		} else if err != nil {
			return fmt.Errorf("couldn't get refresh token: %w", err)
		}
		if err := q.RevokeAllRefreshTokensForUser(ctx, userID); err != nil {
			return fmt.Errorf("couldn't revoke refresh tokens: %w", err)
		}
		if err := q.BumpUserTokenVersion(ctx, userID); err != nil {
			return fmt.Errorf("couldn't bump token version: %w", err)
		}
		return nil
	})
	switch {
	case err == nil:
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), fmt.Errorf("user %s: %w", userID, errRefreshReuse))
	case errors.Is(err, errRefreshNotClaimable), errors.Is(err, errRefreshUserMissing):
		cfg.respondWithError(w, r, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), err)
	default:
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't end sessions after refresh token reuse: %w", err))
	}
}

func (cfg *apiConfig) handlerRevoke(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	refreshToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't find token", err)
		return
	}

	err = cfg.DB.RevokeRefreshToken(ctx, auth.HashOpaqueToken(refreshToken))
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't revoke session: %w", err))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

const forgotPasswordMessage = "If that email is registered, you can reset the password."

func (cfg *apiConfig) handlerForgotPassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Email string `json:"email"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	if strings.TrimSpace(params.Email) == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Email is required", nil)
		return
	}

	// Over the per-email limit the response is unchanged; only the token
	// and the mail are skipped. The bucket is taken for unknown emails too.
	withinLimit := cfg.allowAccount(limitRecoveryAccount, params.Email)

	// Any other value, even one no account can have (NUL, over-long), gets
	// the same 200 as an unknown email.
	user, userFound, ok := cfg.loadUserForPasswordCheck(w, r, ctx, params.Email)
	if !ok {
		return
	}

	// Known and unknown emails take the same path to the response; the
	// token write and the mail for a known user run off that path, so neither
	// timing nor errors reveal whether the account exists.
	if userFound && withinLimit {
		cfg.goBackground(cfg.forgotPasswordJob(r.Context(), user))
	}
	cfg.respondForgotPassword(w)
}

// forgotPasswordWorkTimeout bounds the background token write plus mail.
const forgotPasswordWorkTimeout = 30 * time.Second

// forgotPasswordJob replaces the user's unused reset tokens and mails the
// link. Its context keeps the request's values (request ID, trace span) but
// not its cancellation. Errors are logged, never returned to the client.
func (cfg *apiConfig) forgotPasswordJob(reqCtx context.Context, user database.User) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), forgotPasswordWorkTimeout)
		defer cancel()
		logFailure := func(msg string, err error) {
			if cfg.Logger != nil {
				cfg.Logger.ErrorContext(ctx, msg, "error", err, "user_id", user.ID, "request_id", requestid.FromContext(ctx))
			}
		}

		rawToken, err := auth.MakeRefreshToken()
		if err != nil {
			logFailure("couldn't create reset token", err)
			return
		}
		// The delete and the insert commit together: if the new token cannot
		// be stored, the previous unused link keeps working. The user row is
		// locked first, the order of reset (which deletes unused links too),
		// so the two cannot deadlock on reset token rows.
		if err := cfg.withTx(ctx, func(q database.Querier) error {
			if _, err := q.LockUserForUpdate(ctx, user.ID); err != nil {
				return fmt.Errorf("couldn't lock user: %w", err)
			}
			if err := q.DeleteUnusedPasswordResetTokensForUser(ctx, user.ID); err != nil {
				return fmt.Errorf("couldn't delete unused reset tokens: %w", err)
			}
			if _, err := q.CreatePasswordResetToken(ctx, database.CreatePasswordResetTokenParams{
				TokenHash: auth.HashOpaqueToken(rawToken),
				UserID:    user.ID,
				ExpiresAt: time.Now().UTC().Add(time.Hour),
			}); err != nil {
				return fmt.Errorf("couldn't save reset token: %w", err)
			}
			return nil
		}); err != nil {
			logFailure("couldn't replace reset token", err)
			return
		}
		cfg.sendPasswordResetMail(ctx, user.Email, rawToken)
	}
}

func (cfg *apiConfig) handlerResetPassword(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type parameters struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}

	params := parameters{}
	if err := cfg.decodeJSONBody(w, r, &params); err != nil {
		return
	}

	token := strings.TrimSpace(params.Token)
	if token == "" {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Reset token is required", nil)
		return
	}

	if err := auth.ValidatePassword(params.NewPassword); err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	// Hash before the transaction to keep it short.
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.NewPassword), passwordHashCost)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't hash new password: %w", err))
		return
	}

	// The token's owner is read first so the user row is locked before the
	// token is consumed: users first, as in forgotPasswordJob, login, and
	// refresh. The consume re-checks unused and unexpired under that lock.
	tokenHash := auth.HashOpaqueToken(token)
	updatedUser, accessToken, refreshToken, err := cfg.replacePasswordTx(ctx, string(hashedPassword), func(q database.Querier) (uuid.UUID, error) {
		owner, err := q.GetPasswordResetTokenUser(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, errResetTokenInvalid
		}
		if err != nil {
			return uuid.Nil, fmt.Errorf("couldn't read reset token: %w", err)
		}
		if _, err := q.LockUserForUpdate(ctx, owner); errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, errResetTokenInvalid
		} else if err != nil {
			return uuid.Nil, fmt.Errorf("couldn't lock user: %w", err)
		}
		consumed, err := q.ConsumePasswordResetToken(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, errResetTokenInvalid
		}
		if err != nil {
			return uuid.Nil, fmt.Errorf("couldn't consume reset token: %w", err)
		}
		return consumed.UserID, nil
	})
	if errors.Is(err, errResetTokenInvalid) {
		cfg.respondWithError(w, r, http.StatusBadRequest, "This reset link is invalid or has expired.", err)
		return
	}
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't reset password: %w", err))
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
		User         User   `json:"user"`
	}{
		Token:        accessToken,
		RefreshToken: refreshToken,
		User:         databaseUserToUser(updatedUser),
	})
}

// errResetTokenInvalid ends the reset transaction for an unknown, used, or
// expired reset token (400, nothing written).
var errResetTokenInvalid = errors.New("invalid or expired password reset token")

// replacePasswordTx runs one transaction: resolve the user (for reset, by
// consuming the token; for the first-login change, by locking the row and
// checking the hash is unchanged), set the new password hash and bump
// token_version (which ends every access token issued before), delete the
// user's unused reset links and every refresh token of the user, and create a new session whose access token carries the new
// version. The old refresh tokens are deleted, not revoked: a pre-change
// token presented later is unknown (401), not reuse, so it cannot end the
// new session through revoke-all. Any failure rolls back all of it, so a consumed token never pairs
// with the old password and a new password never leaves old sessions alive.
func (cfg *apiConfig) replacePasswordTx(ctx context.Context, hashedPassword string, resolveUser func(database.Querier) (uuid.UUID, error)) (database.User, string, string, error) {
	var (
		updated                   database.User
		accessToken, refreshToken string
	)
	err := cfg.withTx(ctx, func(q database.Querier) error {
		userID, err := resolveUser(q)
		if err != nil {
			return err
		}
		updated, err = q.UpdateUserPassword(ctx, database.UpdateUserPasswordParams{
			HashedPassword: hashedPassword,
			ID:             userID,
		})
		if err != nil {
			return fmt.Errorf("couldn't update password: %w", err)
		}
		// A reset link mailed before this change must not work after it.
		// The link a reset presents is already consumed (used, kept).
		if err := q.DeleteUnusedPasswordResetTokensForUser(ctx, userID); err != nil {
			return fmt.Errorf("couldn't delete pending reset links: %w", err)
		}
		if err := q.DeleteRefreshTokensForUser(ctx, userID); err != nil {
			return fmt.Errorf("couldn't delete sessions: %w", err)
		}
		accessToken, refreshToken, err = cfg.issueTokensWith(ctx, q, updated)
		return err
	})
	if err != nil {
		return database.User{}, "", "", err
	}
	return updated, accessToken, refreshToken, nil
}

func (cfg *apiConfig) handlerPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	cfg.respondWithJSON(w, http.StatusOK, auth.DefaultPasswordPolicy())
}

func (cfg *apiConfig) respondForgotPassword(w http.ResponseWriter) {
	cfg.respondWithJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
	}{
		Message: forgotPasswordMessage,
	})
}

// issueTokens signs an access token and stores a new refresh token through
// cfg.DB. Use issueTokensWith inside a transaction.
func (cfg *apiConfig) issueTokens(ctx context.Context, user database.User) (string, string, error) {
	return cfg.issueTokensWith(ctx, cfg.DB, user)
}

// accessTokenTTL is the lifetime of an access token. Logout revokes only the
// refresh token, so this is also how long an access token outlives a logout.
const accessTokenTTL = time.Hour

// issueTokensWith signs an access token carrying user.TokenVersion and
// stores a new refresh token through q. Signing happens before the insert, so
// a signing failure inside a transaction rolls back with everything else.
func (cfg *apiConfig) issueTokensWith(ctx context.Context, q database.Querier, user database.User) (string, string, error) {
	userID := user.ID
	accessToken, err := auth.MakeJWT(userID, user.TokenVersion, cfg.JWTSecret, accessTokenTTL)
	if err != nil {
		return "", "", fmt.Errorf("couldn't create access token: %w", err)
	}

	refreshToken, err := auth.MakeRefreshToken()
	if err != nil {
		return "", "", fmt.Errorf("couldn't create refresh token: %w", err)
	}

	_, err = q.CreateRefreshToken(ctx, database.CreateRefreshTokenParams{
		TokenHash: auth.HashOpaqueToken(refreshToken),
		UserID:    userID,
		ExpiresAt: time.Now().UTC().Add(60 * 24 * time.Hour),
	})
	if err != nil {
		return "", "", fmt.Errorf("couldn't save refresh token: %w", err)
	}

	return accessToken, refreshToken, nil
}

// loadUserForPasswordCheck looks up the account for a typed email, trimmed
// and matched case-insensitively. A value no account can have (see
// lookupEmail) is reported as not found without a query, so callers answer
// it exactly like an unknown email.
func (cfg *apiConfig) loadUserForPasswordCheck(w http.ResponseWriter, r *http.Request, ctx context.Context, rawEmail string) (database.User, bool, bool) {
	email, ok := lookupEmail(rawEmail)
	if !ok {
		return database.User{}, false, true
	}
	user, err := cfg.DB.GetUserByEmail(ctx, email)
	if err == nil {
		return user, true, true
	}
	if errors.Is(err, sql.ErrNoRows) {
		return database.User{}, false, true
	}
	cfg.respondWithError(w, r, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), fmt.Errorf("couldn't look up user: %w", err))
	return database.User{}, false, false
}

// goBackground runs fn off the request path through cfg.runBackground, or in
// a new goroutine when none is set. fn must use its own context. The job is
// tracked until it returns; see waitBackground.
func (cfg *apiConfig) goBackground(fn func()) {
	cfg.background.Add(1)
	tracked := func() {
		defer cfg.background.Done()
		fn()
	}
	if cfg.runBackground != nil {
		cfg.runBackground(tracked)
		return
	}
	go tracked()
}

// waitBackground blocks until every job started by goBackground has returned,
// or until ctx is done, whichever comes first. It returns ctx.Err() in the
// second case.
func (cfg *apiConfig) waitBackground(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		cfg.background.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
