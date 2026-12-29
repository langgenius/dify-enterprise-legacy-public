package password

import (
	"errors"
	"regexp"
)

// InitPassword generates a password and returns password, hash, salt.
func InitPassword(password string) (string, string, string, error) {
	return InitPasswordSimple(password)
}

// ValidatePassword
// The password must contain letters and numbers, and the length must be greater than 8
func ValidatePassword(password string) error {
	if password == "" {
		return nil
	}

	if len(password) < 8 {
		return errors.New("password length must be greater than 8")
	}

	hasLetter := regexp.MustCompile(`[a-zA-Z]`).MatchString(password)
	hasDigit := regexp.MustCompile(`\d`).MatchString(password)

	if !hasLetter || !hasDigit {
		return errors.New("password must contain both letters and numbers")
	}

	return nil
}
