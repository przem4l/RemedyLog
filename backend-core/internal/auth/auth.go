package auth

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

type PasswordRule struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	MinLength int    `json:"min_length,omitempty"`
	Pattern   string `json:"pattern,omitempty"`
}

type PasswordPolicy struct {
	MinLength int            `json:"min_length"`
	Rules     []PasswordRule `json:"rules"`
}

const passwordMinLength = 8

var passwordRulePatterns map[string]*regexp.Regexp

func init() {
	policy := DefaultPasswordPolicy()
	passwordRulePatterns = make(map[string]*regexp.Regexp, len(policy.Rules))
	for _, rule := range policy.Rules {
		if rule.Pattern == "" {
			continue
		}
		passwordRulePatterns[rule.ID] = regexp.MustCompile(rule.Pattern)
	}
}

func DefaultPasswordPolicy() PasswordPolicy {
	return PasswordPolicy{
		MinLength: passwordMinLength,
		Rules: []PasswordRule{
			{ID: "min_length", Label: "At least 8 characters", MinLength: passwordMinLength},
			{ID: "uppercase", Label: "One uppercase letter", Pattern: `[A-Z]`},
			{ID: "number", Label: "One number", Pattern: `[0-9]`},
			{ID: "special", Label: "One special character", Pattern: `[\x21-\x2F\x3A-\x40\x5B-\x60\x7B-\x7E]`},
		},
	}
}

func PasswordRulePasses(password string, rule PasswordRule) bool {
	if rule.MinLength > 0 {
		return len(password) >= rule.MinLength
	}
	re := passwordRulePatterns[rule.ID]
	if re == nil && rule.Pattern != "" {
		re = regexp.MustCompile(rule.Pattern)
	}
	if re == nil {
		return true
	}
	return re.MatchString(password)
}

var ErrNoAuthHeaderIncluded = errors.New("no authorization header included")

// GetBearerToken extracts the JWT token string from the HTTP Authorization header.
func GetBearerToken(headers http.Header) (string, error) {
	authHeader := headers.Get("Authorization")
	if authHeader == "" {
		return "", ErrNoAuthHeaderIncluded
	}

	splitAuth := strings.Split(authHeader, " ")
	if len(splitAuth) < 2 || splitAuth[0] != "Bearer" {
		return "", errors.New("malformed authorization header")
	}

	return splitAuth[1], nil
}

// PasswordMaxBytes is bcrypt's input limit; GenerateFromPassword fails on
// longer passwords. It is checked here and not published in the policy the
// frontend renders.
const PasswordMaxBytes = 72

func ValidatePassword(password string) error {
	if len(password) > PasswordMaxBytes {
		return errors.New("password must be at most 72 bytes")
	}
	policy := DefaultPasswordPolicy()
	byID := make(map[string]bool, len(policy.Rules))
	for _, rule := range policy.Rules {
		byID[rule.ID] = PasswordRulePasses(password, rule)
	}
	if !byID["min_length"] {
		return errors.New("password must be at least 8 characters long")
	}
	if !byID["uppercase"] || !byID["number"] || !byID["special"] {
		return errors.New("password must contain at least one uppercase letter, one number, and one special character")
	}
	return nil
}
