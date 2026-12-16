package main

import "testing"

func TestValidateS3Bucket(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		env     string
		bucket  string
		wantErr string
	}{
		{name: "production empty rejected", env: "production", bucket: "", wantErr: "S3_BUCKET must be set in production"},
		{name: "production blank rejected", env: "production", bucket: " \t ", wantErr: "S3_BUCKET must be set in production"},
		{name: "production bucket ok", env: "production", bucket: "attachments", wantErr: ""},
		{name: "development empty ok", env: "development", bucket: "", wantErr: ""},
		{name: "unknown env empty ok", env: "staging", bucket: "", wantErr: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateS3Bucket(tc.env, tc.bucket)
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
