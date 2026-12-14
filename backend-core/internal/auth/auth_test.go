package auth

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestGetBearerToken(t *testing.T) {
	tests := []struct {
		name        string
		headers     http.Header
		wantToken   string
		expectError bool
	}{
		{
			name:        "valid bearer token",
			headers:     http.Header{"Authorization": []string{"Bearer my-jwt-token"}},
			wantToken:   "my-jwt-token",
			expectError: false,
		},
		{
			name:        "missing header",
			headers:     http.Header{},
			wantToken:   "",
			expectError: true,
		},
		{
			name:        "wrong scheme",
			headers:     http.Header{"Authorization": []string{"ApiKey some-key"}},
			wantToken:   "",
			expectError: true,
		},
		{
			name:        "empty header value",
			headers:     http.Header{"Authorization": []string{""}},
			wantToken:   "",
			expectError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			token, err := GetBearerToken(tc.headers)
			if tc.expectError && err == nil {
				t.Errorf("Expected error, got nil")
			}
			if !tc.expectError && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
			if token != tc.wantToken {
				t.Errorf("Expected token %q, got %q", tc.wantToken, token)
			}
		})
	}
}

func TestJWT(t *testing.T) {
	secret := "secret-key"
	userID := uuid.New()
	duration := time.Hour

	tokenString, err := MakeJWT(userID, 7, secret, duration)
	if err != nil {
		t.Fatalf("MakeJWT failed: %v", err)
	}
	if tokenString == "" {
		t.Fatalf("MakeJWT returned empty string")
	}

	parsedID, version, err := ValidateJWT(tokenString, secret)
	if err != nil {
		t.Errorf("ValidateJWT failed for valid token: %v", err)
	}
	if parsedID != userID {
		t.Errorf("ValidateJWT returned wrong user ID. Expected %v, got %v", userID, parsedID)
	}
	if version != 7 {
		t.Errorf("ValidateJWT token version = %d, want 7", version)
	}

	_, _, err = ValidateJWT(tokenString, "wrong-secret")
	if err == nil {
		t.Errorf("ValidateJWT should fail with wrong secret")
	}

	expiredToken, _ := MakeJWT(userID, 0, secret, -time.Hour)
	_, _, err = ValidateJWT(expiredToken, secret)
	if err == nil {
		t.Errorf("ValidateJWT should fail with expired token")
	}
}

func TestValidateJWTRejectsUnexpectedAlg(t *testing.T) {
	secret := "secret-key"
	userID := uuid.New()

	header, _ := json.Marshal(map[string]string{"alg": "none", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]string{
		"iss": "remedylog",
		"sub": userID.String(),
	})
	enc := base64.RawURLEncoding.EncodeToString
	noneToken := enc(header) + "." + enc(claims) + "."

	_, _, err := ValidateJWT(noneToken, secret)
	if err == nil {
		t.Fatalf("ValidateJWT should reject tokens with alg=none")
	}
	if !strings.Contains(err.Error(), "signing method") && !strings.Contains(strings.ToLower(err.Error()), "alg") {
		t.Logf("rejected with: %v", err)
	}
}

func TestMakeRefreshToken(t *testing.T) {
	token1, err := MakeRefreshToken()
	if err != nil {
		t.Fatalf("MakeRefreshToken failed: %v", err)
	}
	if token1 == "" {
		t.Fatalf("MakeRefreshToken returned empty string")
	}
	if len(token1) != 64 {
		t.Errorf("Expected token length 64, got %d", len(token1))
	}

	token2, err := MakeRefreshToken()
	if err != nil {
		t.Fatalf("MakeRefreshToken failed: %v", err)
	}

	if token1 == token2 {
		t.Errorf("MakeRefreshToken should generate unique tokens")
	}
}

func TestHashOpaqueToken(t *testing.T) {
	hash := HashOpaqueToken("abc")
	if len(hash) != 64 {
		t.Fatalf("expected 64-char hex digest, got %d", len(hash))
	}
	if hash != HashOpaqueToken("abc") {
		t.Errorf("HashOpaqueToken should be deterministic")
	}
	if hash == HashOpaqueToken("abd") {
		t.Errorf("HashOpaqueToken should change when the input changes")
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name        string
		password    string
		expectError bool
	}{
		{
			name:        "valid password",
			password:    "Valid1!Password",
			expectError: false,
		},
		{
			name:        "too short",
			password:    "Val1!",
			expectError: true,
		},
		{
			name:        "no uppercase",
			password:    "valid1!password",
			expectError: true,
		},
		{
			name:        "no number",
			password:    "Valid!Password",
			expectError: true,
		},
		{
			name:        "no special character",
			password:    "Valid1Password",
			expectError: true,
		},
		{
			name:        "exactly 72 bytes",
			password:    "Valid1!" + strings.Repeat("x", 65),
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePassword(tt.password)
			if (err != nil) != tt.expectError {
				t.Errorf("ValidatePassword() error = %v, expectError %v", err, tt.expectError)
			}
			allPass := true
			for _, rule := range DefaultPasswordPolicy().Rules {
				if !PasswordRulePasses(tt.password, rule) {
					allPass = false
					break
				}
			}
			if allPass == tt.expectError {
				t.Errorf("policy checks pass=%v, expectError %v", allPass, tt.expectError)
			}
		})
	}
}

// TestValidatePasswordMaxBytes pins the bcrypt input limit. It is a
// server-only rule: the published policy does not list it, so these
// passwords pass every policy rule and are still refused.
func TestValidatePasswordMaxBytes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		password string
		wantErr  bool
	}{
		{name: "72 bytes", password: "Valid1!" + strings.Repeat("x", 65), wantErr: false},
		{name: "73 bytes", password: "Valid1!" + strings.Repeat("x", 66), wantErr: true},
		{name: "two-byte runes, 73 bytes", password: "Valid1!" + strings.Repeat("ż", 33), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePassword(tc.password)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidatePassword() error = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr && err.Error() != "password must be at most 72 bytes" {
				t.Fatalf("message = %q", err.Error())
			}
		})
	}
}
