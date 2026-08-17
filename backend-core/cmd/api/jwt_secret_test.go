package main

import "testing"

func TestValidateJWTSecret(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		env     string
		secret  string
		wantErr bool
	}{
		{name: "missing", env: "development", secret: "", wantErr: true},
		{name: "short ok in development", env: "development", secret: "jwt", wantErr: false},
		{name: "short rejected in production", env: "production", secret: "jwt", wantErr: true},
		{name: "31 bytes rejected in production", env: "production", secret: "1234567890123456789012345678901", wantErr: true},
		{name: "32 bytes ok in production", env: "production", secret: "12345678901234567890123456789012", wantErr: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateJWTSecret(tc.env, tc.secret)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
