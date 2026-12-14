package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TestValidateJWTRejectsWeakTokens: tokens that the parser must refuse even
// when the signature is made with the right secret.
func TestValidateJWTRejectsWeakTokens(t *testing.T) {
	const secret = "jwt-hardening-test-secret"
	sub := uuid.New().String()
	now := time.Now().UTC()
	sign := func(method jwt.SigningMethod, claims jwt.MapClaims) string {
		t.Helper()
		key := any([]byte(secret))
		if method == jwt.SigningMethodNone {
			key = jwt.UnsafeAllowNoneSignatureType
		}
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return s
	}
	valid := func() jwt.MapClaims {
		return jwt.MapClaims{"iss": "remedylog", "sub": sub, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	}
	without := func(key string) jwt.MapClaims {
		c := valid()
		delete(c, key)
		return c
	}
	with := func(key string, v any) jwt.MapClaims {
		c := valid()
		c[key] = v
		return c
	}

	// A token signed before the "tv" claim existed counts as version 0.
	id, version, err := ValidateJWT(sign(jwt.SigningMethodHS256, valid()), secret)
	if err != nil {
		t.Fatalf("control: valid HS256 token rejected: %v", err)
	}
	if id.String() != sub || version != 0 {
		t.Fatalf("control: got (%s, %d), want (%s, 0)", id, version, sub)
	}

	cases := []struct {
		name  string
		token string
	}{
		{"no exp claim", sign(jwt.SigningMethodHS256, without("exp"))},
		{"alg none", sign(jwt.SigningMethodNone, valid())},
		{"HS512 with the same secret", sign(jwt.SigningMethodHS512, valid())},
		{"HS384 with the same secret", sign(jwt.SigningMethodHS384, valid())},
		{"wrong issuer", sign(jwt.SigningMethodHS256, with("iss", "someone-else"))},
		{"no issuer", sign(jwt.SigningMethodHS256, without("iss"))},
		{"expired", sign(jwt.SigningMethodHS256, with("exp", now.Add(-time.Minute).Unix()))},
		{"subject not a UUID", sign(jwt.SigningMethodHS256, with("sub", "admin"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := ValidateJWT(tc.token, secret); err == nil {
				t.Fatal("ValidateJWT accepted the token, want an error")
			}
		})
	}
}
