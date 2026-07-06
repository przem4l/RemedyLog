package auth

import (
	"net/http"
	"testing"
)

func TestGetAPIKey(t *testing.T) {
	tests := []struct {
		name          string
		headers       http.Header
		expectedKey   string
		expectedError error
	}{
		{
			name:          "Valid authorization header",
			headers:       http.Header{"Authorization": []string{"ApiKey my-secret-key-123"}},
			expectedKey:   "my-secret-key-123",
			expectedError: nil,
		},
		{
			name:          "No authorization header",
			headers:       http.Header{},
			expectedKey:   "",
			expectedError: ErrNoAuthHeaderIncluded,
		},
		{
			name:          "Invalid prefix",
			headers:       http.Header{"Authorization": []string{"Bearer my-token"}},
			expectedKey:   "",
			expectedError: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			key, err := GetAPIKey(tc.headers)

			if key != tc.expectedKey {
				t.Fatalf("expected key: %v, got: %v", tc.expectedKey, key)
			}

			if tc.expectedError != nil && err != tc.expectedError {
				t.Fatalf("expected error: %v, got: %v", tc.expectedError, err)
			}

			if tc.name == "Invalid prefix" && err == nil {
				t.Fatalf("expected an error for invalid prefix, but got nil")
			}
		})
	}
}
