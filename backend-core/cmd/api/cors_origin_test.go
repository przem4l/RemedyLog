package main

import "testing"

func TestValidateCORSOrigin(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		env     string
		origin  string
		wantErr string
	}{
		{name: "production empty rejected", env: "production", origin: "", wantErr: "CORS_ORIGIN must be set explicitly in production"},
		{name: "production wildcard rejected", env: "production", origin: "*", wantErr: "CORS_ORIGIN=* is not allowed in production"},
		{name: "production explicit origin ok", env: "production", origin: "https://app.example.com", wantErr: ""},
		{name: "production allowlist ok", env: "production", origin: "https://app.example.com, https://admin.example.com", wantErr: ""},
		{name: "development empty ok", env: "development", origin: "", wantErr: ""},
		{name: "development wildcard ok", env: "development", origin: "*", wantErr: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateCORSOrigin(tc.env, tc.origin)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
