package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// jwtIssuer is the iss claim of every access token.
const jwtIssuer = "remedylog"

// accessClaims are the claims of an access token. TokenVersion ("tv") is the
// user's token_version when the token was signed; a token without the claim
// (signed before the claim existed) counts as version 0.
type accessClaims struct {
	jwt.RegisteredClaims
	TokenVersion int32 `json:"tv"`
}

// MakeJWT signs an HS256 access token for userID that carries tokenVersion
// and expires after expiresIn.
func MakeJWT(userID uuid.UUID, tokenVersion int32, tokenSecret string, expiresIn time.Duration) (string, error) {
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    jwtIssuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(expiresIn)),
			Subject:   userID.String(),
		},
		TokenVersion: tokenVersion,
	})
	return token.SignedString([]byte(tokenSecret))
}

// ValidateJWT checks an access token and returns its user ID and token
// version. Only HS256 is accepted (no "none", no other HMAC size with the
// same secret); exp is required and must be in the future; iss must be
// "remedylog"; sub must be a UUID.
func ValidateJWT(tokenString, tokenSecret string) (uuid.UUID, int32, error) {
	claims := accessClaims{}
	_, err := jwt.ParseWithClaims(
		tokenString,
		&claims,
		func(*jwt.Token) (any, error) { return []byte(tokenSecret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuer(jwtIssuer),
	)
	if err != nil {
		return uuid.Nil, 0, err
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, 0, fmt.Errorf("invalid user ID")
	}
	return id, claims.TokenVersion, nil
}

// MakeRefreshToken generates a random 256-bit (32-byte) hex-encoded string used as a refresh token.
func MakeRefreshToken() (string, error) {
	token := make([]byte, 32)
	_, err := rand.Read(token)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(token), nil
}

// HashOpaqueToken returns a SHA-256 hex digest so reset tokens are not stored in the clear.
func HashOpaqueToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
