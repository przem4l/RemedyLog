package main

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Input limits. Text limits count runes (characters), the same unit as
// Postgres VARCHAR(n) and the frontend counters.
const (
	maxTicketTitleRunes       = 255
	maxTicketDescriptionRunes = 10000
	maxCommentRunes           = 5000
	maxHandoverReasonRunes    = 1000
	maxSearchQueryRunes       = 200 // errSearchQueryTooLong names this value
	maxSettingValueRunes      = 255
	maxEmailBytes             = 254
	maxSLADeadlineHours       = 8760 // one year
	maxRoleLimit              = 1000
)

// errInvalidText marks a text value that cannot be stored: a NUL byte
// (Postgres rejects 0x00 in text), another control character where the field
// is single-line, or invalid UTF-8.
var errInvalidText = errors.New("contains invalid characters")

// checkText validates a text field. multiline allows tab, LF, and CR; every
// other control character, and NUL in any field, is refused.
func checkText(s string, multiline bool) error {
	if !utf8.ValidString(s) {
		return errInvalidText
	}
	for _, r := range s {
		if r == 0 {
			return errInvalidText
		}
		if multiline && (r == '\t' || r == '\n' || r == '\r') {
			continue
		}
		if unicode.IsControl(r) {
			return errInvalidText
		}
	}
	return nil
}

// textField validates one text field and returns the value to store.
type textField struct {
	label     string // used in messages, e.g. "Title"
	maxRunes  int
	multiline bool
	trim      bool   // store the trimmed value
	missing   string // message when required and blank; default "<label> is required"
}

// fieldError is a validation failure with a client-facing message.
type fieldError struct{ msg string }

func (e *fieldError) Error() string { return e.msg }

func fieldErrorf(format string, args ...any) error {
	return &fieldError{msg: fmt.Sprintf(format, args...)}
}

// validate returns the value to store, or a *fieldError. A value that is
// empty after trimming is reported as missing only when required is true;
// otherwise it comes back as "".
func (f textField) validate(s string, required bool) (string, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		if required {
			if f.missing != "" {
				return "", &fieldError{msg: f.missing}
			}
			return "", fieldErrorf("%s is required", f.label)
		}
		return "", nil
	}
	if err := checkText(s, f.multiline); err != nil {
		return "", fieldErrorf("%s %s", f.label, err)
	}
	out := s
	if f.trim {
		out = trimmed
	}
	if n := utf8.RuneCountInString(out); n > f.maxRunes {
		return "", fieldErrorf("%s is too long (max %d characters)", f.label, f.maxRunes)
	}
	return out, nil
}

var (
	ticketTitleField       = textField{label: "Title", maxRunes: maxTicketTitleRunes, trim: true, missing: "Title and description are required"}
	ticketDescriptionField = textField{label: "Description", maxRunes: maxTicketDescriptionRunes, multiline: true, missing: "Title and description are required"}
	commentField           = textField{label: "Comment content", maxRunes: maxCommentRunes, multiline: true, missing: "Comment content cannot be empty"}
	handoverReasonField    = textField{label: "Reason", maxRunes: maxHandoverReasonRunes, multiline: true, trim: true}
)

var errInvalidEmail = errors.New("invalid email format")

// normalizeEmail validates an email for a new account and returns it trimmed
// and lowercased. The trimmed input must be a bare address (no display name,
// no angle brackets) of at most maxEmailBytes, with a dot in the domain.
func normalizeEmail(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxEmailBytes || checkText(s, false) != nil {
		return "", errInvalidEmail
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Name != "" || addr.Address != s {
		return "", errInvalidEmail
	}
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || !strings.Contains(s[at+1:], ".") {
		return "", errInvalidEmail
	}
	return strings.ToLower(s), nil
}

// lookupEmail prepares an email typed at login, first-login password change,
// or forgot-password for the case-insensitive lookup. ok is false when the
// value cannot belong to any account (NUL, control characters, too long);
// callers then answer exactly as for an unknown email without querying.
func lookupEmail(raw string) (email string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxEmailBytes || checkText(s, false) != nil {
		return "", false
	}
	return s, true
}
