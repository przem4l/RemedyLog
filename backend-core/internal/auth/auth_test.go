package auth

import (
	"net/http"
	"testing"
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
