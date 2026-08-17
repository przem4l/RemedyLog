package build

import "testing"

func TestBuildDefaults(t *testing.T) {
	t.Parallel()

	if GitSHA != "unknown" {
		t.Errorf("GitSHA default = %q, want unknown", GitSHA)
	}
	if BuildTime != "unknown" {
		t.Errorf("BuildTime default = %q, want unknown", BuildTime)
	}
}
