package services

import (
	"fmt"
	"strings"
	"unicode"
)

const MinPasswordLength = 12

var weakPasswordValues = map[string]struct{}{
	"admin":                  {},
	"admin123":               {},
	"password":               {},
	"password123":            {},
	"ops123":                 {},
	"change-me":              {},
	"change-me-in-local-dev": {},
	"123456":                 {},
	"12345678":               {},
	"qwerty123":              {},
}

func ValidatePasswordPolicy(password string) error {
	if len(password) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}

	normalized := strings.ToLower(strings.TrimSpace(password))
	if _, ok := weakPasswordValues[normalized]; ok {
		return fmt.Errorf("password is too weak")
	}

	var hasLower, hasUpper, hasDigit, hasSymbol bool
	for _, ch := range password {
		switch {
		case unicode.IsLower(ch):
			hasLower = true
		case unicode.IsUpper(ch):
			hasUpper = true
		case unicode.IsDigit(ch):
			hasDigit = true
		case unicode.IsPunct(ch) || unicode.IsSymbol(ch) || unicode.IsSpace(ch):
			hasSymbol = true
		}
	}

	if !hasLower || !hasUpper || !hasDigit || !hasSymbol {
		return fmt.Errorf("password must include uppercase, lowercase, number and symbol")
	}

	return nil
}

func IsWeakSecret(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return true
	}
	if _, ok := weakPasswordValues[normalized]; ok {
		return true
	}
	return len(value) < 32
}
