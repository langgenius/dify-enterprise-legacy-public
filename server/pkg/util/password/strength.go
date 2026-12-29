package password

import (
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/nbutton23/zxcvbn-go"
)

const (
	// MinPasswordScore is the minimum required password strength score (0-4)
	// 0 = too guessable, 1 = very guessable, 2 = somewhat guessable, 3 = safely unguessable, 4 = very unguessable
	MinPasswordScore = 2
)

// UserContext contains user-specific information for password strength checking
type UserContext struct {
	Email string
	Name  string
}

// CheckStrength evaluates password strength using zxcvbn algorithm with user context
func CheckStrength(password string, userCtx *UserContext) bool {
	return GetStrengthScore(password, userCtx) >= MinPasswordScore
}

// GetStrengthScore returns password strength score (0-4) using zxcvbn algorithm.
// 0 = too guessable, 1 = very guessable, 2 = somewhat guessable,
// 3 = safely unguessable, 4 = very unguessable
func GetStrengthScore(password string, userCtx *UserContext) int {
	var userInputs []string

	if userCtx != nil {
		// Extract user-related information as zxcvbn inputs
		if userCtx.Email != "" {
			userInputs = append(userInputs, userCtx.Email)
			// Also add the local part of the email (before @)
			if idx := strings.Index(userCtx.Email, "@"); idx > 0 {
				userInputs = append(userInputs, userCtx.Email[:idx])
			}
		}
		if userCtx.Name != "" {
			userInputs = append(userInputs, userCtx.Name)
			// Split name into individual words
			parts := strings.Fields(userCtx.Name)
			userInputs = append(userInputs, parts...)
		}
	}

	result := zxcvbn.PasswordStrength(password, userInputs)
	return result.Score
}

// ValidateWithStrength performs both policy validation and strength check with user context
func ValidateWithStrength(p Policy, password string, userCtx *UserContext) error {
	if err := Validate(p, password); err != nil {
		return err
	}
	if !CheckStrength(password, userCtx) {
		return errors.ErrorPasswordWeakStrength
	}
	return nil
}
