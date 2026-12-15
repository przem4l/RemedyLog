package main

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/joho/godotenv"
)

// errNoDotenv reports that none of the env files passed to loadDotenv exist.
var errNoDotenv = fmt.Errorf("no env file found: %w", fs.ErrNotExist)

// loadDotenv loads every listed env file that exists, in order, and skips
// missing ones. godotenv.Load never overrides a variable that is already
// set, so the process environment wins over all files and an earlier path
// wins over a later one for the same key. It returns errNoDotenv when no
// file exists, or the first error from a file that exists but cannot be
// read or parsed.
func loadDotenv(paths ...string) error {
	found := false
	for _, path := range paths {
		err := godotenv.Load(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		found = true
		if err != nil {
			return err
		}
	}
	if !found {
		return errNoDotenv
	}
	return nil
}
