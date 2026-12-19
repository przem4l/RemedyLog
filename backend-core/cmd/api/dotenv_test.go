package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// unsetForTest clears key for the duration of the test and restores the
// previous value afterwards, so values loaded from env files do not leak.
func unsetForTest(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "") // registers restore of the previous value
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func writeEnvFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDotenvReadsParentWhenLocalFileIsMissing(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "backend-core")
	if err := os.Mkdir(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	writeEnvFile(t, filepath.Join(root, ".env"), "REMEDYLOG_DOTENV_TEST_PARENT_ONLY=from-parent\n")
	unsetForTest(t, "REMEDYLOG_DOTENV_TEST_PARENT_ONLY")
	t.Chdir(sub)

	if err := loadDotenv(".env", "../.env"); err != nil {
		t.Fatalf("loadDotenv: %v", err)
	}
	if got := os.Getenv("REMEDYLOG_DOTENV_TEST_PARENT_ONLY"); got != "from-parent" {
		t.Fatalf("REMEDYLOG_DOTENV_TEST_PARENT_ONLY = %q, want %q", got, "from-parent")
	}
}

func TestLoadDotenvPrecedence(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "backend-core")
	if err := os.Mkdir(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	writeEnvFile(t, filepath.Join(root, ".env"),
		"REMEDYLOG_DOTENV_TEST_SHARED=from-parent\n"+
			"REMEDYLOG_DOTENV_TEST_PROCESS=from-parent\n"+
			"REMEDYLOG_DOTENV_TEST_EMPTY=from-parent\n"+
			"REMEDYLOG_DOTENV_TEST_PARENT_ONLY=from-parent\n")
	writeEnvFile(t, filepath.Join(sub, ".env"),
		"REMEDYLOG_DOTENV_TEST_SHARED=from-local\n"+
			"REMEDYLOG_DOTENV_TEST_PROCESS=from-local\n"+
			"REMEDYLOG_DOTENV_TEST_EMPTY=from-local\n")
	unsetForTest(t, "REMEDYLOG_DOTENV_TEST_SHARED")
	unsetForTest(t, "REMEDYLOG_DOTENV_TEST_PARENT_ONLY")
	t.Setenv("REMEDYLOG_DOTENV_TEST_PROCESS", "from-process")
	// An empty process value counts as set, which is what docs/development.md's
	// "SMTP_HOST=" (empty) advice relies on.
	t.Setenv("REMEDYLOG_DOTENV_TEST_EMPTY", "")
	t.Chdir(sub)

	if err := loadDotenv(".env", "../.env"); err != nil {
		t.Fatalf("loadDotenv: %v", err)
	}
	if got := os.Getenv("REMEDYLOG_DOTENV_TEST_SHARED"); got != "from-local" {
		t.Errorf("./.env should beat ../.env: got %q", got)
	}
	if got := os.Getenv("REMEDYLOG_DOTENV_TEST_PROCESS"); got != "from-process" {
		t.Errorf("process env should beat env files: got %q", got)
	}
	if got, ok := os.LookupEnv("REMEDYLOG_DOTENV_TEST_EMPTY"); !ok || got != "" {
		t.Errorf("empty process env should beat env files: got %q (set=%v)", got, ok)
	}
	if got := os.Getenv("REMEDYLOG_DOTENV_TEST_PARENT_ONLY"); got != "from-parent" {
		t.Errorf("key only in ../.env should load while ./.env exists: got %q", got)
	}
}

func TestLoadDotenvReportsWhenNoFileExists(t *testing.T) {
	// A fresh child of TempDir, so ../.env is a directory this test owns.
	sub := filepath.Join(t.TempDir(), "empty")
	if err := os.Mkdir(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if err := loadDotenv(".env", "../.env"); !errors.Is(err, errNoDotenv) {
		t.Fatalf("loadDotenv with no env files: got %v, want errNoDotenv", err)
	}
}

func TestLoadDotenvReportsParseError(t *testing.T) {
	dir := t.TempDir()
	writeEnvFile(t, filepath.Join(dir, ".env"), "NOT A VALID LINE\n")
	t.Chdir(dir)
	err := loadDotenv(".env")
	if err == nil || errors.Is(err, errNoDotenv) {
		t.Fatalf("loadDotenv with a malformed file: got %v, want a parse error", err)
	}
}
